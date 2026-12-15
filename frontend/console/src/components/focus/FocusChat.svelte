<script lang="ts">
  // A focus chat (docs/plans/focus-chat W3): one plain chat session on the
  // focus board — no stages, gates or checks. The head carries the title
  // (click to rename), the folder, the engine, the permission menu (read
  // only = plan, asks before edits = manual; never auto) and "Make a task"
  // (step 4: one turn drafts the task, the New task sheet opens filled in,
  // the person starts it, and the task's card stays on the chat). The feed is the turn feed the side session panel uses:
  // history from GET /v1/focus/chats/{id}/history (the phone's way too),
  // the running turn through the chat stream, tool lines relative to the
  // chat's folder, permission cards answered once / for this chat / deny.
  // Typing while a turn runs queues the message for after it; Stop cancels.
  import { onDestroy, onMount, tick } from 'svelte'
  import { t } from '../../i18n'
  import { APIRequestError, attachChatStream, cancelChat, cancelChatResultAt, listFocusPipelines, streamChat } from '../../lib/api'
  import { planSendNow, sendNowOutcome } from '../../lib/sendNow'
  import { focusChatsAPI, streamFocusEvents, type FocusChat } from '../../lib/api/focusChats'
  import type { ChatApproval } from '../../lib/chatApproval'
  import { withdrawPendingApprovals } from '../../lib/chatApproval'
  import type { ChatMessage } from '../../lib/chatMessages'
  import { applySideEvent, historyMessages } from '../../lib/sideSession'
  import { formatToolInvocationPreview } from '../../lib/toolCalls'
  import { toolBaseDirs } from '../../lib/cliToolLabels'
  import { stageLabel, stripFocusBlocks } from '../../lib/focus'
  import { chatTaskCards, folderName, foldDraftHistory, foldTaskDrafts, plainApprovals, refusedBusy, takeQueued, type ChatTaskCard, type FocusTaskFromChat } from '../../lib/focusChat'
  import type { FocusListItem } from '../../lib/types'
  import FocusNewTask from './FocusNewTask.svelte'
  import ChatApprovalCard from '../ChatApprovalCard.svelte'
  import ChatUnattendedApprovals from '../ChatUnattendedApprovals.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'

  interface Props {
    sessionId: string
    onNavigate: (path: string) => void
  }

  let { sessionId, onNavigate }: Props = $props()

  const api = focusChatsAPI(null)
  let chat = $state<FocusChat | null>(null)
  let messages = $state<ChatMessage[]>([])
  let loaded = $state(false)
  let missing = $state(false)
  let running = $state(false)
  let draft = $state('')
  let queue = $state<string[]>([])
  let busyNote = $state(false)
  let sendNowKept = $state(false)
  // settling is true while a finished turn reloads the history: a send that
  // started then would have its new messages replaced by that older read,
  // so the queue waits for turnEnded to send it.
  let settling = false
  let error = $state('')
  let renaming = $state(false)
  let titleDraft = $state('')
  let drafting = $state(false)
  let taskSheet = $state<FocusTaskFromChat | null>(null)
  let pipelines = $state<FocusListItem[]>([])
  let logEl: HTMLElement | undefined = $state()
  let controller: AbortController | null = null
  let events: AbortController | null = null
  let destroyed = false

  let lastAssistantId = $derived(messages.findLast((m) => m.role === 'assistant')?.id ?? '')
  let baseDirs = $derived(toolBaseDirs(null, chat?.cwd))
  const draftLabels = () => ({ asked: $t.focusChat.screen.draftAsked, drafted: $t.focusChat.screen.drafted })
  let shown = $derived(foldTaskDrafts(messages, draftLabels()))
  let cards = $derived(chat ? chatTaskCards(chat, pipelines) : [])

  async function scrollToEnd() {
    await tick()
    if (logEl) logEl.scrollTop = logEl.scrollHeight
  }

  function fail(err: unknown): string {
    return err instanceof Error ? err.message : String(err)
  }

  // seen tells the desk this chat's replies were read, while the tab shows.
  function markSeen() {
    if (destroyed || typeof document === 'undefined' || document.visibilityState !== 'visible') return
    if (!chat?.unread) return
    void api.seen(sessionId).then((next) => { chat = next }).catch(() => {})
  }

  // reloadTasks reads the pipeline list once the chat has tasks: their
  // cards come from it (C6), never from the transcript.
  async function reloadTasks() {
    if (!chat || chat.tasks.length === 0) return
    try {
      pipelines = await listFocusPipelines()
    } catch {
      // Cards keep their last state.
    }
  }

  async function reloadChat() {
    try {
      chat = await api.get(sessionId)
      void reloadTasks()
      markSeen()
    } catch (err) {
      if (err instanceof APIRequestError && err.status === 404) missing = true
    }
  }

  async function reloadHistory() {
    try {
      messages = plainApprovals(historyMessages(foldDraftHistory(await api.history(sessionId), draftLabels())))
      void scrollToEnd()
    } catch (err) {
      if (err instanceof APIRequestError && err.status === 404) missing = true
      else error = $t.focusChat.screen.loadFailed(fail(err))
    }
  }

  // follow attaches to a turn running in the chat: the first turn the
  // server sent, or one sent from a phone.
  async function follow() {
    if (running || destroyed) return
    const ac = new AbortController()
    controller = ac
    const replyId = `chat-reply-${Date.now()}`
    let attached = false
    try {
      attached = await attachChatStream(sessionId, (event) => {
        running = true
        messages = plainApprovals(applySideEvent(messages, event, replyId))
        void scrollToEnd()
      }, ac.signal)
    } catch {
      // Aborted, or the turn ended as we attached; the reload settles it.
    } finally {
      if (controller === ac) controller = null
      if (attached || running) await turnEnded()
    }
  }

  async function turnEnded() {
    running = false
    settling = true
    messages = withdrawPendingApprovals(messages)
    try {
      await Promise.all([reloadHistory(), reloadChat()])
    } finally {
      settling = false
    }
    void sendQueued()
  }

  async function sendQueued() {
    if (running || queue.length === 0 || destroyed) return
    const { message, rest } = takeQueued(queue)
    queue = rest
    if (message) await send(message)
  }

  async function send(text: string) {
    if (!text.trim()) return
    if (running) {
      queue = [...queue, text]
      return
    }
    error = ''
    busyNote = false
    sendNowKept = false
    if (chat?.archived) {
      // Sending brings an archived chat back (W7).
      chat = await api.patch(sessionId, { archived: false }).catch(() => chat)
    }
    running = true
    messages = [...messages, { id: `chat-user-${Date.now()}`, role: 'user', text }]
    void scrollToEnd()
    const replyId = `chat-reply-${Date.now()}`
    const ac = new AbortController()
    controller = ac
    let refused = false
    try {
      await streamChat({ message: text, session_id: sessionId, interactive_permissions: true }, (event) => {
        messages = plainApprovals(applySideEvent(messages, event, replyId))
        void scrollToEnd()
      }, ac.signal)
    } catch (err) {
      if (refusedBusy(err)) {
        // Another turn holds the chat: say so, keep the words for after it.
        refused = true
        busyNote = true
        messages = messages.filter((m) => m.text !== text || m.role !== 'user' || !m.id.startsWith('chat-user-'))
        queue = [...queue, text]
      } else if (!(err instanceof DOMException && err.name === 'AbortError')) {
        error = $t.focusChat.screen.sendFailed(fail(err))
      }
    } finally {
      if (controller === ac) controller = null
      if (refused) {
        running = false
        void follow()
      } else {
        await turnEnded()
      }
    }
  }

  function submit() {
    const text = draft.trim()
    if (!text) return
    draft = ''
    void send(text)
  }

  // sendNow sends what is typed (after anything already queued) without
  // waiting for the reply being written: the words join the queue, the turn
  // is cancelled, and the queue goes out as the turn lets go of the chat.
  // If the server does not confirm that, the words stay queued.
  async function sendNow() {
    const text = draft.trim()
    if (!text) return
    if (!running) {
      submit()
      return
    }
    draft = ''
    sendNowKept = false
    const { message } = planSendNow(queue, text)
    queue = [message]
    const result = await cancelChatResultAt(null, sessionId)
    if (sendNowOutcome(result) === 'keep') {
      sendNowKept = true
      return
    }
    // The turn's own stream sends the queue as it ends; this covers a turn
    // that had already ended with nobody left to send it. While the ended
    // turn still reloads the history, turnEnded sends the queue after it.
    if (!running && !settling) void sendQueued()
  }

  function onComposerKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault()
      if (e.metaKey || e.ctrlKey) void sendNow()
      else submit()
    }
  }

  async function stop() {
    try {
      await cancelChat(sessionId)
    } catch (err) {
      error = fail(err)
    }
  }

  function updateApproval(next: ChatApproval) {
    messages = messages.map((m) => (m.approval?.requestId === next.requestId ? { ...m, approval: next } : m))
  }

  async function setEdit(edit: boolean) {
    if (!chat || chat.edit === edit) return
    try {
      chat = await api.patch(sessionId, { edit })
    } catch (err) {
      error = fail(err)
    }
  }

  function startRename() {
    titleDraft = chat?.title ?? ''
    renaming = true
  }

  async function saveTitle() {
    const title = titleDraft.trim()
    renaming = false
    if (!title || title === chat?.title) return
    try {
      chat = await api.patch(sessionId, { title })
    } catch (err) {
      error = fail(err)
    }
  }

  // makeTask asks the chat to write the task it settled (one turn, read
  // only), then opens the New task sheet filled in with it.
  async function makeTask() {
    if (!chat || drafting) return
    if (running) {
      error = $t.focusChat.screen.draftBusy
      return
    }
    error = ''
    drafting = true
    try {
      const d = await api.draftTask(sessionId)
      taskSheet = { sessionId, title: chat.title, cwd: chat.cwd, goal: d.goal, background: d.background, fallback: d.fallback }
    } catch (err) {
      error = refusedBusy(err) ? $t.focusChat.screen.draftBusy : $t.focusChat.screen.draftFailed(fail(err))
    } finally {
      drafting = false
      await Promise.all([reloadHistory(), reloadChat()])
    }
  }

  // A started task opens: its screen sends the first turn. Back on the
  // chat, the task's card is there.
  function taskCreated(id: string) {
    taskSheet = null
    onNavigate(`/console/focus/${encodeURIComponent(id)}`)
  }

  function cardStatus(card: ChatTaskCard): string {
    const s = $t.focusChat.task.status
    if (card.status === 'merged') return card.pr ? s.merged(card.pr) : s.mergedNoPR
    return s[card.status]
  }

  async function setArchived(archived: boolean) {
    try {
      chat = await api.patch(sessionId, { archived })
    } catch (err) {
      error = fail(err)
    }
  }

  // The focus event stream names this chat when a turn starts or a message
  // lands that this screen did not send (the phone, the server's first turn).
  async function followEvents() {
    let wait = 1000
    while (events && !events.signal.aborted) {
      const ac = events
      try {
        await streamFocusEvents((event) => {
          wait = 1000
          if (event.type === 'pipeline' && chat?.tasks.some((task) => task.pipeline_session_id === event.session_id)) {
            void reloadTasks()
            return
          }
          if (event.type !== 'chat' || event.session_id !== sessionId || running) return
          void Promise.all([reloadHistory(), reloadChat()]).then(() => follow())
        }, ac.signal)
      } catch {
        // Dropped or refused; read again after a pause.
      }
      if (ac.signal.aborted) return
      await new Promise((resolve) => setTimeout(resolve, wait))
      wait = Math.min(wait * 2, 30_000)
    }
  }

  function onVisibility() {
    markSeen()
  }

  onMount(async () => {
    await Promise.all([reloadChat(), reloadHistory()])
    loaded = true
    events = new AbortController()
    void followEvents()
    void follow()
    document.addEventListener('visibilitychange', onVisibility)
  })

  onDestroy(() => {
    destroyed = true
    // Only this screen stops listening; the chat's turn runs on.
    controller?.abort()
    events?.abort()
    events = null
    if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', onVisibility)
  })
</script>

<div class="focus-chat" data-testid="focus-chat-screen" data-session={sessionId}>
  <header class="chat-head">
    <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console/focus')} data-testid="focus-chat-back">{$t.focusChat.screen.back}</button>
    {#if renaming}
      <form class="rename" onsubmit={(e) => { e.preventDefault(); void saveTitle() }}>
        <!-- svelte-ignore a11y_autofocus -->
        <input type="text" bind:value={titleDraft} aria-label={$t.focusChat.screen.renameLabel} autofocus data-testid="focus-chat-title-input" onkeydown={(e) => { if (e.key === 'Escape') renaming = false }} />
        <button type="submit" class="btn btn-secondary btn-sm">{$t.focusChat.screen.save}</button>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => { renaming = false }}>{$t.focusChat.screen.cancel}</button>
      </form>
    {:else}
      <button type="button" class="title" title={$t.focusChat.screen.rename} onclick={startRename} data-testid="focus-chat-title" data-content>{chat?.title ?? ''}</button>
    {/if}
  </header>

  {#if chat}
    <div class="chat-facts">
      {#if chat.cwd}<span class="badge badge-default mono" title={chat.cwd} data-content>{folderName(chat.cwd)}</span>{/if}
      {#if chat.tier}<span class="badge badge-default mono" data-testid="focus-chat-tier">{chat.tier}</span>{/if}
      <label class="perm">
        <span class="sr-only">{$t.focusChat.screen.permission}</span>
        <select
          value={chat.edit ? 'edit' : 'read'}
          onchange={(e) => void setEdit((e.currentTarget as HTMLSelectElement).value === 'edit')}
          data-testid="focus-chat-permission-menu"
          title={chat.edit ? $t.focusChat.screen.askToEditHint : $t.focusChat.screen.readOnlyHint}
        >
          <option value="read">{$t.focusChat.readOnly}</option>
          <option value="edit" disabled={!chat.cwd}>{$t.focusChat.askToEdit}</option>
          <option value="auto" disabled title={$t.focusChat.screen.autoHint}>{$t.focusChat.screen.auto}</option>
        </select>
      </label>
      <span class="spacer"></span>
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => void setArchived(!chat?.archived)} data-testid="focus-chat-archive">{chat.archived ? $t.focusChat.screen.unarchive : $t.focusChat.screen.archive}</button>
      <button type="button" class="btn btn-secondary btn-sm" disabled={drafting || !!taskSheet} title={$t.focusChat.screen.makeTaskHint} onclick={() => void makeTask()} data-testid="focus-chat-make-task">{drafting ? $t.focusChat.screen.drafting : $t.focusChat.screen.makeTask}</button>
    </div>
    {#if chat.archived}
      <p class="note" data-testid="focus-chat-archived">{$t.focusChat.screen.archived}</p>
    {/if}
  {/if}

  {#if taskSheet}
    <div class="task-sheet">
      <FocusNewTask fromChat={taskSheet} onCreated={taskCreated} onCancel={() => { taskSheet = null }} />
    </div>
  {/if}

  {#if missing}
    <p class="note error" data-testid="focus-chat-missing">{$t.focusChat.screen.notFound}</p>
  {:else}
    <div class="chat-log" bind:this={logEl} data-testid="focus-chat-log">
      {#each shown as message (message.id)}
        {#if message.role === 'approval' && message.approval}
          <ChatApprovalCard approval={message.approval} onChange={updateApproval} noModeChange />
        {:else if message.role === 'tool'}
          <div class="chat-tool" class:error={message.toolIsError} title={message.toolArgs} data-testid="focus-chat-tool">⚙ {formatToolInvocationPreview(message.toolName, message.toolArgs, baseDirs)}</div>
        {:else if message.role === 'error'}
          <div class="chat-error" role="alert">{message.text}</div>
        {:else}
          <div class={`chat-msg chat-${message.role}`} data-testid={`focus-chat-${message.role}`}>
            {#if message.role === 'assistant'}
              <MarkdownContent text={stripFocusBlocks(message.text, { streaming: running && message.id === lastAssistantId })} />
            {:else}
              {message.text}
            {/if}
          </div>
        {/if}
      {/each}
      {#if running}
        <div class="chat-running" data-testid="focus-chat-running">{$t.focusChat.screen.running}</div>
      {/if}
      {#if cards.length > 0}
        <section class="chat-tasks" aria-label={$t.focusChat.screen.tasksHeading}>
          <h4>{$t.focusChat.screen.tasksHeading}</h4>
          {#each cards as card (card.sessionId)}
            <div class="task-card" data-testid="focus-chat-task" data-session={card.sessionId} data-status={card.status}>
              <span class="task-title" data-content>{card.title || card.sessionId}</span>
              {#if card.stage && card.status !== 'merged' && card.status !== 'finished'}
                <span class="badge badge-default">{stageLabel({ template: card.template, stages: [{ id: card.stage, label: card.stageLabel }] }, card.stage, $t.focus)}</span>
              {/if}
              <span class="badge" class:badge-success={card.status === 'merged' || card.status === 'finished'} class:badge-warning={card.status === 'waiting' || card.status === 'blocked'} class:badge-default={card.status === 'running' || card.status === 'stopped' || card.status === 'gone'} data-testid="focus-chat-task-status">{cardStatus(card)}</span>
              {#if card.status !== 'gone'}
                <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate(`/console/focus/${encodeURIComponent(card.sessionId)}`)} data-testid="focus-chat-task-open">{$t.focusChat.task.open}</button>
              {/if}
            </div>
          {/each}
        </section>
      {/if}
    </div>

    <!-- The first turn is sent by the server, so a tool call its mode asks
         about waits in the ops queue, not on a card in the feed. -->
    <ChatUnattendedApprovals {sessionId} title={$t.focusChat.screen.needsInput} />
    {#if busyNote}
      <p class="note" data-testid="focus-chat-busy">{$t.focusChat.screen.busy}</p>
    {/if}
    {#if queue.length > 0}
      <p class="note" data-testid="focus-chat-queued">{$t.focusChat.screen.queued(queue.length)}</p>
    {/if}
    {#if sendNowKept}
      <p class="note" role="status" data-testid="focus-chat-send-now-kept">{$t.focusChat.screen.sendNowKept}</p>
    {/if}
    {#if error}
      <p class="note error" role="alert">{error}</p>
    {/if}

    <form class="chat-compose" onsubmit={(e) => { e.preventDefault(); submit() }}>
      <textarea
        rows="2"
        placeholder={running ? $t.focusChat.screen.placeholderQueued : $t.focusChat.screen.placeholder}
        bind:value={draft}
        onkeydown={onComposerKeydown}
        disabled={!loaded}
        data-testid="focus-chat-input"
      ></textarea>
      <div class="compose-actions">
        {#if running}
          <button type="button" class="btn btn-ghost btn-sm" onclick={() => void stop()} data-testid="focus-chat-stop">{$t.focusChat.screen.stop}</button>
          <button type="button" class="btn btn-secondary btn-sm" disabled={!draft.trim()} title={$t.focusChat.screen.sendNowTitle} onclick={() => void sendNow()} data-testid="focus-chat-send-now">{$t.focusChat.screen.sendNow}</button>
        {/if}
        <button type="submit" class="btn btn-primary btn-sm" disabled={!draft.trim()} data-testid="focus-chat-send">{running ? $t.focusChat.screen.queue : $t.focusChat.screen.send}</button>
      </div>
    </form>
  {/if}
</div>

<style>
  .focus-chat {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    max-width: 880px;
    height: 100%;
    min-height: 0;
    margin: 0 auto;
    padding: var(--space-5) var(--space-6) var(--space-6);
  }

  .chat-head {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .title {
    flex: 1;
    min-width: 0;
    padding: 0;
    background: none;
    border: none;
    color: var(--text-primary);
    font-size: var(--text-lg);
    font-weight: 600;
    text-align: left;
    cursor: text;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .rename {
    flex: 1;
    display: flex;
    gap: var(--space-2);
  }

  .rename input {
    flex: 1;
    min-width: 0;
    padding: var(--space-1) var(--space-2);
    background: var(--surface-inset);
    border: 1px solid var(--primary);
    border-radius: var(--radius-md);
    color: var(--text-primary);
  }

  .chat-facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .spacer {
    flex: 1;
  }

  .perm select {
    padding: 2px var(--space-2);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    color: var(--text-primary);
    font-size: var(--text-xs);
  }

  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }

  .chat-log {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-3);
    min-height: 200px;
    overflow-y: auto;
  }

  .chat-msg {
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    overflow-wrap: anywhere;
  }

  .chat-user {
    align-self: flex-end;
    max-width: 85%;
    background: var(--surface-active);
    white-space: pre-wrap;
  }

  .chat-assistant {
    background: var(--surface-inset);
  }

  .chat-tool {
    color: var(--text-tertiary);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chat-tool.error,
  .chat-error,
  .note.error {
    color: var(--error);
  }

  .chat-running {
    color: var(--text-tertiary);
    font-size: var(--text-xs);
  }

  .task-sheet {
    max-height: 70vh;
    overflow-y: auto;
  }

  .task-card {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-wrap: wrap;
  }

  .task-title {
    flex: 1 1 12rem;
    min-width: 0;
  }

  .chat-tasks {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
  }

  .chat-tasks h4 {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .note {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .chat-compose {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .chat-compose textarea {
    width: 100%;
    padding: var(--space-2) var(--space-3);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font-family: inherit;
    font-size: var(--text-base);
    resize: vertical;
  }

  .chat-compose textarea:focus {
    outline: none;
    border-color: var(--primary);
  }

  .compose-actions {
    display: flex;
    justify-content: flex-start;
    gap: var(--space-2);
  }
</style>
