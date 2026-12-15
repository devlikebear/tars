<script lang="ts">
  // One focus chat on one desktop, in the app (docs/plans/focus-chat W5):
  // the reply feed, permission cards answered once / for this chat / deny
  // (C8), a composer that stays open while a reply is written (what is sent
  // then waits for it), "seen" while the screen shows (C9: no notification,
  // only the dot), and a ⋯ menu — Make a task, read only / asks before
  // changes, rename, archive. No delete on the phone. A message the desk did
  // not take stays on the phone until the person sends it again.
  import { onDestroy, onMount, tick } from 'svelte'
  import { t } from '../i18n'
  import ChatApprovalCard from '../components/ChatApprovalCard.svelte'
  import MarkdownContent from '../components/MarkdownContent.svelte'
  import type { FocusTaskDraft } from '../lib/api/focusChats'
  import { focusChatsAPI } from '../lib/api/focusChats'
  import { stripFocusBlocks } from '../lib/focus'
  import { chatTaskCards, folderName, type ChatTaskCard } from '../lib/focusChat'
  import { formatToolInvocationPreview } from '../lib/toolCalls'
  import { toolBaseDirs } from '../lib/cliToolLabels'
  import { touches, touchesChat, type DesktopEvents } from '../lib/mobile/desktopEvents'
  import { targetOf, type PairedDesktop } from '../lib/mobile/desktops'
  import { PhoneChatStore } from '../lib/mobile/phoneChatStore.svelte'
  import { remoteChatAPI } from '../lib/mobile/remoteChat'
  import type { SecureStore } from '../lib/mobile/secureStore'
  import type { TaskAPI } from '../lib/mobile/taskApi'
  import type { FocusListItem } from '../lib/types'
  import PhoneTaskSheet from './PhoneTaskSheet.svelte'

  interface Props {
    desktop: PairedDesktop
    sessionId: string
    api: TaskAPI
    storage: SecureStore
    events?: DesktopEvents
    onOpenTask: (sessionID: string) => void
    onNotice: (text: string) => void
    onClose: () => void
  }

  let { desktop, sessionId, api, storage, events, onOpenTask, onNotice, onClose }: Props = $props()

  // MobileApp remounts this screen ({#key}) for another chat or desktop.
  // svelte-ignore state_referenced_locally
  const chat = new PhoneChatStore({
    chats: focusChatsAPI,
    turns: remoteChatAPI,
    storage,
    labels: () => ({ asked: $t.phone.chats.draftAsked, drafted: $t.phone.chats.drafted }),
  })

  let draft = $state('')
  let menuOpen = $state(false)
  let renaming = $state(false)
  let titleDraft = $state('')
  let note = $state('')
  let taskDraft = $state<FocusTaskDraft | null>(null)
  let pipelines = $state<FocusListItem[]>([])
  let logEl: HTMLElement | undefined = $state()
  // The part of the page the person sees. iOS does not shrink the page for
  // the keyboard: it pans it, which pushed the header out of sight. The
  // screen follows the visible part instead, so the header stays on top,
  // only the messages scroll and the input sits just above the keyboard.
  let view = $state<{ top: number; height: number; keyboard: boolean } | null>(null)
  const stops: Array<() => void> = []

  const lastAssistantId = $derived(chat.messages.findLast((m) => m.role === 'assistant')?.id ?? '')
  const baseDirs = $derived(toolBaseDirs(null, chat.chat?.cwd))
  const cards = $derived(chat.chat ? chatTaskCards(chat.chat, pipelines) : [])

  async function scrollToEnd() {
    await tick()
    if (logEl) logEl.scrollTop = logEl.scrollHeight
  }

  async function readTasks() {
    if (!chat.chat || chat.chat.tasks.length === 0) return
    try {
      pipelines = await api.pipelines(targetOf(desktop))
    } catch {
      // Cards keep their last state.
    }
  }

  function markSeen() {
    if (document.visibilityState === 'visible') void chat.seen()
  }

  $effect(() => {
    // Read again whenever the chat (its tasks, its unread dot) changes.
    if (chat.chat) {
      void readTasks()
      markSeen()
    }
  })

  $effect(() => {
    if (chat.messages.length) void scrollToEnd()
  })

  function submit(event?: SubmitEvent) {
    event?.preventDefault()
    const text = draft.trim()
    if (!text) return
    draft = ''
    note = ''
    void chat.send(text)
  }

  function sendNow() {
    const text = draft.trim()
    if (!text) return
    draft = ''
    note = ''
    void chat.sendNow(text)
  }

  async function makeTask() {
    menuOpen = false
    note = ''
    const result = await chat.draftTask()
    if ('draft' in result) taskDraft = result.draft
    else note = result.error === 'busy' ? $t.phone.chats.draftBusy : $t.phone.chats.failures[result.error]
  }

  async function setEdit(edit: boolean) {
    menuOpen = false
    await chat.patch({ edit })
  }

  async function setArchived(archived: boolean) {
    menuOpen = false
    await chat.patch({ archived })
  }

  function startRename() {
    menuOpen = false
    titleDraft = chat.chat?.title ?? ''
    renaming = true
  }

  async function saveTitle(event: SubmitEvent) {
    event.preventDefault()
    const title = titleDraft.trim()
    renaming = false
    if (title && title !== chat.chat?.title) await chat.patch({ title })
  }

  function started(id: string, waitsForApproval: boolean) {
    taskDraft = null
    if (waitsForApproval) onNotice($t.mobileApp.newTask.waitsForApproval)
    void chat.reloadChat().then(readTasks)
  }

  function cardStatus(card: ChatTaskCard): string {
    const s = $t.phone.chats.status
    if (card.status === 'merged') return card.pr ? s.merged(card.pr) : s.mergedNoNumber
    return s[card.status]
  }

  let fullHeight = 0

  function followViewport() {
    const vv = window.visualViewport
    if (!vv) return
    // The tallest the visible part has been is the screen without the
    // keyboard; the page's own height shrinks with it in WKWebView.
    fullHeight = Math.max(fullHeight, vv.height)
    view = { top: vv.offsetTop, height: vv.height, keyboard: vv.height < fullHeight - 120 }
    void scrollToEnd()
  }

  onMount(() => {
    void chat.open(desktop, sessionId)
    const vv = window.visualViewport
    if (vv) {
      followViewport()
      vv.addEventListener('resize', followViewport)
      vv.addEventListener('scroll', followViewport)
      stops.push(() => {
        vv.removeEventListener('resize', followViewport)
        vv.removeEventListener('scroll', followViewport)
      })
    }
    const onVisible = () => markSeen()
    document.addEventListener('visibilitychange', onVisible)
    stops.push(() => document.removeEventListener('visibilitychange', onVisible))
    if (events) {
      stops.push(events.listen((change) => {
        if (touchesChat(change, desktop.id, sessionId) && !chat.running) {
          void chat.reloadChat().then(() => chat.follow())
          return
        }
        if (chat.chat?.tasks.some((task) => touches(change, desktop.id, task.pipeline_session_id))) void readTasks()
      }))
    }
  })

  onDestroy(() => {
    stops.forEach((stop) => stop())
    // Leaving the screen stops following; the reply goes on at the desk.
    chat.close()
  })
</script>

<div
  class="mobile-chat"
  class:keyboard={view?.keyboard}
  style={view ? `top: ${view.top}px; height: ${view.height}px` : undefined}
  data-testid="phone-chat"
  data-session={sessionId}
  data-desktop={desktop.name}
>
  <header class="head">
    <button type="button" class="btn btn-ghost btn-sm" onclick={onClose} data-testid="phone-chat-back">{$t.phone.chats.back}</button>
    {#if renaming}
      <form class="rename" onsubmit={saveTitle}>
        <!-- svelte-ignore a11y_autofocus -->
        <input type="text" bind:value={titleDraft} aria-label={$t.phone.chats.rename} autofocus data-testid="phone-chat-title-input" />
        <button type="submit" class="btn btn-secondary btn-sm">{$t.phone.chats.renameSave}</button>
      </form>
    {:else}
      <div class="title">
        <strong data-content data-testid="phone-chat-title">{chat.chat?.title ?? ''}</strong>
        <small>{$t.phone.chats.on(desktop.name)}{#if chat.chat}{#if chat.chat.cwd} · {folderName(chat.chat.cwd)}{/if} · {chat.chat.edit ? $t.phone.chats.askToEdit : $t.phone.chats.readOnly}{/if}</small>
      </div>
      <button type="button" class="btn btn-ghost btn-sm menu" aria-label={$t.phone.chats.menu} aria-expanded={menuOpen} onclick={() => (menuOpen = !menuOpen)} disabled={!chat.chat} data-testid="phone-chat-menu">⋯</button>
    {/if}
  </header>

  {#if menuOpen && chat.chat}
    <div class="menu-list" role="menu" data-testid="phone-chat-menu-list">
      <button type="button" role="menuitem" onclick={() => void makeTask()} disabled={chat.drafting || chat.running} data-testid="phone-chat-make-task">{$t.phone.chats.makeTask}</button>
      {#if chat.chat.edit}
        <button type="button" role="menuitem" onclick={() => void setEdit(false)} data-testid="phone-chat-read-only">{$t.phone.chats.readOnly}</button>
      {:else}
        <button type="button" role="menuitem" disabled={!chat.chat?.cwd} onclick={() => void setEdit(true)} data-testid="phone-chat-ask-to-edit">{$t.phone.chats.askToEdit}</button>
      {/if}
      <button type="button" role="menuitem" onclick={startRename} data-testid="phone-chat-rename">{$t.phone.chats.rename}</button>
      <button type="button" role="menuitem" onclick={() => void setArchived(!chat.chat?.archived)} data-testid="phone-chat-archive">{chat.chat.archived ? $t.phone.chats.unarchive : $t.phone.chats.archive}</button>
    </div>
  {/if}

  {#if chat.chat?.archived}
    <p class="note" data-testid="phone-chat-archived">{$t.phone.chats.archived}</p>
  {/if}

  {#if chat.missing}
    <p class="note error" data-testid="phone-chat-missing">{$t.phone.chats.missing}</p>
  {:else if chat.loading && !chat.chat}
    <p class="note">{$t.phone.chats.loading}</p>
  {:else}
    <div class="log" bind:this={logEl} data-testid="phone-chat-log">
      {#each chat.messages as message (message.id)}
        {#if message.role === 'approval' && message.approval}
          <ChatApprovalCard approval={message.approval} onChange={(next) => chat.updateApproval(next)} noModeChange answerWith={(approval, decision) => chat.answerPermission(approval, decision)} />
        {:else if message.role === 'tool'}
          <div class="tool" class:error={message.toolIsError} data-testid="phone-chat-tool">⚙ {formatToolInvocationPreview(message.toolName, message.toolArgs, baseDirs)}</div>
        {:else if message.role === 'error'}
          <div class="msg-error" role="alert">{message.text}</div>
        {:else}
          <div class={`msg msg-${message.role}`} data-testid={`phone-chat-${message.role}`}>
            {#if message.role === 'assistant'}
              <MarkdownContent text={stripFocusBlocks(message.text, { streaming: chat.running && message.id === lastAssistantId })} />
            {:else}
              {message.text}
            {/if}
          </div>
        {/if}
      {/each}
      {#if chat.running || chat.drafting}
        <div class="running" data-testid="phone-chat-running">{chat.drafting ? $t.phone.chats.drafting : $t.phone.chats.running}</div>
      {/if}
      {#if cards.length > 0}
        <section class="tasks" aria-label={$t.phone.chats.tasks}>
          <h3>{$t.phone.chats.tasks}</h3>
          {#each cards as card (card.sessionId)}
            <div class="task" data-testid="phone-chat-task" data-session={card.sessionId} data-status={card.status}>
              <span class="task-title" data-content>{card.title || card.sessionId}</span>
              <span class="task-status">{cardStatus(card)}</span>
              {#if card.status !== 'gone'}
                <button type="button" class="btn btn-ghost btn-sm" onclick={() => onOpenTask(card.sessionId)} data-testid="phone-chat-task-open">{$t.phone.chats.open}</button>
              {/if}
            </div>
          {/each}
        </section>
      {/if}
    </div>

    {#if chat.busy}<p class="note" data-testid="phone-chat-busy">{$t.phone.chats.busy}</p>{/if}
    {#if chat.queue.length > 0}<p class="note" data-testid="phone-chat-queued">{$t.phone.chats.queued(chat.queue.length)}</p>{/if}
    {#if note}<p class="note" role="status" data-testid="phone-chat-note">{note}</p>{/if}
    {#if chat.failure && !chat.unsent}<p class="note error" role="alert" data-testid="phone-chat-failure">{$t.phone.chats.failures[chat.failure]}</p>{/if}
    {#if chat.unsent}
      <div class="unsent" data-testid="phone-chat-unsent">
        <p>{$t.phone.chats.unsent}</p>
        <blockquote data-content>{chat.unsent}</blockquote>
        <div class="row">
          <button type="button" class="btn btn-ghost btn-sm" onclick={() => void chat.dropUnsent()} data-testid="phone-chat-unsent-drop">{$t.phone.chats.dropUnsent}</button>
          <button type="button" class="btn btn-secondary btn-sm" onclick={() => void chat.resend()} disabled={chat.running} data-testid="phone-chat-resend">{$t.phone.chats.resend}</button>
        </div>
      </div>
    {/if}

    <form class="compose" onsubmit={submit}>
      <textarea
        rows="2"
        placeholder={chat.running ? $t.phone.chats.placeholderQueued : $t.phone.chats.placeholder}
        bind:value={draft}
        disabled={!chat.chat}
        data-testid="phone-chat-input"
      ></textarea>
      <div class="row">
        {#if chat.running}
          <button type="button" class="btn btn-ghost btn-sm" onclick={() => void chat.cancel()} data-testid="phone-chat-stop">{$t.phone.chats.stop}</button>
          <button type="button" class="btn btn-secondary btn-sm" disabled={!draft.trim()} title={$t.phone.chats.sendNowTitle} onclick={sendNow} data-testid="phone-chat-send-now">{$t.phone.chats.sendNow}</button>
        {/if}
        <button type="submit" class="btn btn-primary btn-sm" disabled={!draft.trim()} data-testid="phone-chat-send">{$t.phone.chats.send}</button>
      </div>
    </form>
  {/if}
</div>

{#if taskDraft && chat.chat}
  <PhoneTaskSheet {api} {desktop} chatID={sessionId} chatTitle={chat.chat.title} cwd={chat.chat.cwd} draft={taskDraft} onStarted={started} onCancel={() => (taskDraft = null)} />
{/if}

<style>
  .mobile-chat {
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    height: 100dvh;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: calc(env(safe-area-inset-top) + var(--space-3)) var(--space-4) calc(env(safe-area-inset-bottom) + var(--space-4));
    max-width: 640px;
    margin: 0 auto;
  }
  .mobile-chat.keyboard {
    padding-bottom: var(--space-1);
  }
  .head {
    flex: none;
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }
  .title {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .title strong {
    overflow-wrap: anywhere;
  }
  .title small {
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }
  .menu {
    min-width: 44px;
    min-height: 44px;
    font-size: var(--text-lg);
  }
  .rename {
    flex: 1;
    display: flex;
    gap: var(--space-2);
  }
  .rename input {
    flex: 1;
    font-size: 16px;
  }
  .menu-list {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface);
    overflow: hidden;
  }
  .menu-list button {
    min-height: 44px;
    padding: 0 var(--space-3);
    border: 0;
    border-bottom: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    text-align: left;
  }
  .menu-list button:last-child {
    border-bottom: 0;
  }
  .log {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .msg {
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }
  .msg-user {
    align-self: flex-end;
    max-width: 90%;
    background: var(--surface-active);
    white-space: pre-wrap;
  }
  .msg-assistant {
    background: var(--surface-inset);
  }
  .tool,
  .running {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-tertiary);
    overflow-wrap: anywhere;
  }
  .tool.error,
  .msg-error,
  .error {
    color: var(--error);
  }
  .note {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }
  .tasks {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding-top: var(--space-2);
    border-top: 1px solid var(--border-subtle);
  }
  .tasks h3 {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  .task {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
    font-size: var(--text-sm);
  }
  .task-title {
    flex: 1 1 10rem;
    min-width: 0;
  }
  .task-status {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }
  .unsent {
    padding: var(--space-3);
    border: 1px solid var(--warning);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }
  .unsent p {
    margin: 0;
    color: var(--warning);
  }
  .unsent blockquote {
    margin: var(--space-2) 0;
    white-space: pre-wrap;
  }
  .row {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }
  .compose {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    padding: var(--space-2) 0;
    background: var(--surface-base);
  }
  .compose textarea {
    width: 100%;
    box-sizing: border-box;
    resize: vertical;
    font-size: 16px;
  }
  .compose .btn {
    min-height: 40px;
  }
</style>
