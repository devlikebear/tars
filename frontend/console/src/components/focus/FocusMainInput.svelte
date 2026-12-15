<script lang="ts">
  // The focus board's input line (Focus v3 phase 4, focus.main_enabled).
  // lib/focusMain decides what a line asks for; this component only acts on
  // it: a status question is answered from the board's facts, a bare
  // "yes"/"stop" points at the tasks' own buttons, a request for work offers
  // a draft the person opens and starts, and a plain question goes to the
  // server's one board chat (a focus chat with no folder, the same for every
  // browser) — the ordinary chat turn, its claim and the
  // same "after this answer" queue the chat screen keeps. Nothing here
  // starts, approves, stops or cancels a task: the one thing it cancels is
  // its own answer in the board chat.
  import { onDestroy, onMount, tick, untrack, type Snippet } from 'svelte'
  import { t } from '../../i18n'
  import { askBoardChat, attachChatStream, cancelChat, streamChat } from '../../lib/api'
  import { focusChatsAPI } from '../../lib/api/focusChats'
  import type { ChatMessage } from '../../lib/chatMessages'
  import { applySideEvent } from '../../lib/sideSession'
  import { refusedBusy, takeQueued } from '../../lib/focusChat'
  import { stageLabel, stripFocusBlocks } from '../../lib/focus'
  import type { BoardActivity, BoardRow } from '../../lib/focusBoard'
  import {
    boardFolder, boardStatus, controlTargets, newBoardRequestID, routeBoardInput,
    BOARD_CHAT_KEY, BOARD_LAST_KEY, readBoardLast, writeBoardLast,
    type BoardDraft, type BoardFolder, type BoardIntent, type BoardLast,
  } from '../../lib/focusMain'
  import { boardThread, cardTitle, readBoardLog, writeBoardLog, type BoardExchange } from '../../lib/focusBoardLayout'
  import type { ChatEvent, FocusListItem, SessionMessage } from '../../lib/types'
  import MarkdownContent from '../MarkdownContent.svelte'

  interface Props {
    items: FocusListItem[]
    activity: BoardActivity | null
    folders: BoardFolder[]
    // The board chat the server keeps, when it stands (GET /v1/focus/board).
    chatId?: string
    onOpenTask: (sessionId: string) => void
    onOpenChat: (sessionId: string) => void
    onOpenDraft: (draft: BoardDraft) => void
    // single: the one exchange under the input (the board without the two
    // columns). thread: the board conversation — this tab's rule answers
    // and the board chat's transcript, merged by time (focusBoardLayout).
    layout?: 'single' | 'thread'
    // What the two-column board puts between the input and the
    // conversation: the task cards and the folded line.
    between?: Snippet
    // A New task / New chat form is open under the input (thread layout):
    // the cards and the conversation make room for it.
    collapsed?: boolean
    // Bumped by the board when a focus event names the board chat.
    chatChanged?: number
  }

  let { items, activity, folders, chatId: serverChatId = '', onOpenTask, onOpenChat, onOpenDraft, layout = 'single', between, collapsed = false, chatChanged = 0 }: Props = $props()

  const chatsApi = focusChatsAPI(null)
  const session = typeof sessionStorage === 'undefined' ? null : sessionStorage

  let text = $state('')
  // The board chat: the server's answer, from the board's state or the
  // last question.
  let boardChatId = $state(untrack(() => serverChatId))
  // The last line and what it led to; kept for this tab across a reload.
  let last = $state<BoardLast | null>(readBoardLast(session))
  let messages = $state<ChatMessage[]>([])
  let running = $state(false)
  let queue = $state<string[]>([])
  let busyNote = $state(false)
  let note = $state('')
  let error = $state('')
  let controller: AbortController | null = null
  let destroyed = false
  // Thread layout: the tab's rule answers, the board chat's transcript, and
  // the question being answered now (base = how much of the transcript was
  // there before it, so it is not shown twice).
  const thread = untrack(() => layout === 'thread')
  let log = $state<BoardExchange[]>(thread ? readBoardLog(session) : [])
  let history = $state<SessionMessage[]>([])
  let live = $state<{ line: string; base: number } | null>(null)
  let showAll = $state(false)
  let threadEl = $state<HTMLElement | null>(null)
  // The transcript as the board first read it: a line sent before it
  // arrives waits for it, so the live question is cut at the right place.
  let historyReady: Promise<void> = Promise.resolve()
  const shownHistory = $derived(live ? history.slice(0, live.base) : history)
  const conversation = $derived(boardThread(log, shownHistory, showAll ? 1000 : live ? 5 : 6))

  const answer = $derived(messages.findLast((m) => m.role === 'assistant' && m.text.trim())?.text || last?.answer || '')
  const waitingApproval = $derived(messages.some((m) => m.role === 'approval' && m.approval?.state === 'pending'))

  function remember(next: BoardLast | null) {
    last = next
    writeBoardLast(session, next)
    if (thread && next && next.intent !== 'question') {
      log = [...log, { at: new Date().toISOString(), line: next.line, intent: next.intent, tasks: next.tasks, draft: next.draft }].slice(-10)
      writeBoardLog(session, log)
    }
  }

  async function loadHistory() {
    const id = chatId()
    if (!thread || !id || destroyed) return
    try {
      history = await chatsApi.history(id)
    } catch {
      // Kept as it was; the chat screen has the transcript.
    }
  }

  // tid names a control: the newest exchange's keep their own test ids,
  // an earlier exchange's get "-earlier" (they still work).
  function tid(name: string, newest: boolean): string {
    return newest ? name : `${name}-earlier`
  }

  async function showNewest() {
    if (!thread) return
    await tick()
    threadEl?.querySelector('[data-testid="focus-main-reply"]')?.scrollIntoView?.({ block: 'nearest' })
  }

  function chatId(): string {
    return boardChatId
  }

  function boardTurnRunning(): boolean {
    const id = chatId()
    return !!id && !!activity?.running?.some((r) => r.session_id === id)
  }

  // The board conversation follows the board chat wherever its turns come
  // from: a turn another tab started is followed here as it runs, and the
  // transcript is read again when one ends unseen (thread layout).
  $effect(() => {
    if (!thread || chatChanged === 0) return
    untrack(() => {
      if (running || destroyed) return
      if (boardTurnRunning()) void follow()
      else void loadHistory()
    })
  })

  let wasRunning = untrack(() => boardTurnRunning())
  $effect(() => {
    if (!thread) return
    const now = boardTurnRunning()
    const before = wasRunning
    wasRunning = now
    untrack(() => {
      if (running || destroyed) return
      if (now && !before) void follow()
      else if (!now && before) void loadHistory()
    })
  })

  function fail(err: unknown): string {
    return err instanceof Error ? err.message : String(err)
  }

  function submit() {
    const line = text.trim()
    if (!line) return
    text = ''
    error = ''
    note = ''
    const route = routeBoardInput(line, items)
    switch (route.intent) {
      case 'status':
        remember({ line, intent: 'status', tasks: route.tasks })
        break
      case 'control':
        remember({ line, intent: 'control' })
        break
      case 'task':
        propose(line)
        break
      case 'question':
        void ask(line)
        break
      default:
        remember({ line, intent: 'ambiguous' })
    }
    // Only a send brings the newest exchange into view; opening the board
    // never scrolls (thread layout).
    void showNewest()
  }



  function propose(line: string) {
    const pick = boardFolder(line, folders)
    remember({ line, intent: 'task', draft: { goal: line, cwd: pick.cwd, candidates: pick.candidates, requestId: newBoardRequestID() } })
  }

  function openDraft(draft: BoardDraft | undefined) {
    if (draft) onOpenDraft(draft)
  }

  async function ask(line: string) {
    remember({ line, intent: 'question', answer: '' })
    if (running) {
      queue = [...queue, line]
      return
    }
    await send(line)
  }

  async function send(line: string) {
    running = true
    busyNote = false
    messages = []
    if (thread) {
      await historyReady
      live = { line, base: history.length }
    }
    void showNewest()
    const replyId = `board-reply-${Date.now()}`
    const onEvent = (event: ChatEvent) => {
      messages = applySideEvent(messages, event, replyId)
    }
    const ac = new AbortController()
    controller = ac
    let refused = false
    try {
      // The server says which chat is the board's; a new one (the first
      // question, or after it was archived or deleted) gets this line as
      // the first turn the server sends.
      const chat = await askBoardChat(line)
      boardChatId = chat.session_id
      if (chat.created) await followFirstTurn(chat.session_id, line, onEvent, ac.signal)
      else await streamChat({ message: line, session_id: chat.session_id, interactive_permissions: true }, onEvent, ac.signal)
    } catch (err) {
      if (refusedBusy(err)) {
        // Another turn holds the board chat: keep the words for after it.
        refused = true
        busyNote = true
        queue = [...queue, line]
      } else if (!(err instanceof DOMException && err.name === 'AbortError')) {
        if (thread) {
          // The line stays in the thread with why; nothing was sent.
          log = [...log, { at: new Date().toISOString(), line, intent: 'question' as const, error: $t.focusMain.failed(fail(err)) }].slice(-10)
          writeBoardLog(session, log)
          live = null
        } else {
          error = $t.focusMain.failed(fail(err))
        }
      }
    } finally {
      if (controller === ac) controller = null
      if (!refused) await settle(line)
      running = false
      if (refused) void follow()
      else void sendQueued()
    }
  }

  // followFirstTurn follows the turn the server sends for a new chat. The
  // server starts it after it answers, so the stream may not have it yet
  // (204): ask again until it attaches or the transcript has the answer.
  async function followFirstTurn(id: string, line: string, onEvent: (event: ChatEvent) => void, signal: AbortSignal) {
    const until = Date.now() + 15_000
    while (!signal.aborted && Date.now() < until) {
      if (await attachChatStream(id, onEvent, signal)) return
      if (await answerOf(id, line)) return
      await new Promise((resolve) => setTimeout(resolve, 300))
    }
  }

  // answerOf is the chat's answer to line in its transcript, if any yet.
  async function answerOf(id: string, line: string): Promise<string> {
    const history = await chatsApi.history(id)
    const asked = history.findLastIndex((m) => m.role === 'user' && m.content.includes(line))
    const reply = asked >= 0 ? history.slice(asked + 1).find((m) => m.role === 'assistant' && m.content.trim()) : undefined
    return reply ? stripFocusBlocks(reply.content) : ''
  }

  // settle keeps the answer to line. A turn that ended before the stream
  // attached (the server sends a new chat's first turn) streamed nothing
  // here, so the answer is read from the chat's transcript. The board shows
  // the answer, so the chat is marked read.
  async function settle(line: string) {
    const id = chatId()
    if (!id || destroyed) return
    let text = stripFocusBlocks(answer)
    if (!text.trim()) {
      try {
        text = await answerOf(id, line)
      } catch {
        // Kept as it is; the chat itself holds the answer.
      }
    }
    if (last?.intent === 'question' && last.line === line) remember({ ...last, answer: text })
    void chatsApi.seen(id).catch(() => null)
    if (thread) {
      await loadHistory()
      if (live?.line === line) live = null
    }
  }

  // follow waits out a turn already running in the board chat — another
  // tab's, or this one's before a reload — then sends what was queued. The
  // turn feed replays from its start, so its answer is the one shown.
  async function follow() {
    const id = chatId()
    if (!id || destroyed) return
    const ac = new AbortController()
    controller = ac
    running = true
    messages = []
    if (thread) {
      // Whoever asked it — this tab before a reload, or another tab — the
      // question being answered is the transcript's last line from a
      // person.
      await historyReady
      const at = history.findLastIndex((m) => m.role === 'user')
      if (at >= 0) live = { line: stripFocusBlocks(history[at].content).trim(), base: at }
    }
    const replyId = `board-follow-${Date.now()}`
    try {
      await attachChatStream(id, (event: ChatEvent) => {
        messages = applySideEvent(messages, event, replyId)
      }, ac.signal)
    } catch {
      // Aborted, or it ended as we attached.
    } finally {
      if (controller === ac) controller = null
      running = false
      if (last?.intent === 'question' && answer) remember({ ...last, answer: stripFocusBlocks(answer) })
      if (thread) {
        await loadHistory()
        live = null
      }
      void sendQueued()
    }
  }

  async function sendQueued() {
    if (running || queue.length === 0 || destroyed) return
    const { message, rest } = takeQueued(queue)
    queue = rest
    if (message) await send(message)
  }

  async function cancelAnswer() {
    const id = chatId()
    if (!id) return
    // Only the board chat's own turn: never a task's.
    await cancelChat(id)
    controller?.abort()
    note = $t.focusMain.cancelled
  }

  function asQuestion(line: string) {
    void ask(line)
  }

  function asTask(line: string) {
    propose(line)
  }

  function clear() {
    remember(null)
    if (thread) {
      // Only this tab's rule answers: the board chat keeps its transcript.
      log = []
      writeBoardLog(session, [])
    }
    messages = []
    note = ''
    error = ''
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault()
      submit()
    }
  }

  function rowLabel(row: BoardRow): string {
    return $t.focus.home.groups[row.group]
  }

  onMount(() => {
    // A browser kept the board chat's id before the server did.
    try {
      localStorage.removeItem(BOARD_CHAT_KEY)
    } catch {
      // Nothing kept.
    }
    // A reload while the board chat answered: follow it to its end.
    const id = chatId()
    if (thread) {
      historyReady = loadHistory()
      if (boardTurnRunning()) void follow()
      return
    }
    const answering = !!id && last?.intent === 'question' && boardTurnRunning()
    if (answering) void follow()
  })

  onDestroy(() => {
    destroyed = true
    controller?.abort()
  })
</script>

{#snippet ruleBody(intent: BoardIntent, line: string, tasks: string[] | undefined, draft: BoardDraft | undefined, newest: boolean)}
  {#if intent === 'status'}
    {@const status = boardStatus({ intent: 'status', tasks: tasks ?? [] }, items, activity, new Date())}
    {#if status.rows.length === 0}
      <p data-testid={tid('focus-main-status-none', newest)}>{$t.focusMain.statusNone}</p>
    {:else}
      {#if !status.named}<p data-testid={tid('focus-main-status-counts', newest)}>{$t.focusMain.statusCounts(status.running, status.waiting, status.working)}</p>{/if}
      <ul class="rows">
        {#each status.rows as row (row.item.session_id)}
          <li>
            <button type="button" class="row" onclick={() => onOpenTask(row.item.session_id)} data-testid={tid('focus-main-status-row', newest)} data-session={row.item.session_id}>
              <span class="title" data-content>{cardTitle(row.item)}</span>
              <span class="facts">{rowLabel(row)} · {stageLabel({ template: row.item.template, stages: [{ id: row.item.current, label: row.item.current_label }] }, row.item.current, $t.focus)}</span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  {:else if intent === 'control'}
    {@const targets = controlTargets(items, activity, new Date())}
    {#if targets.length === 0}
      <p data-testid={tid('focus-main-control-none', newest)}>{$t.focusMain.controlNone}</p>
    {:else}
      <p data-testid={tid('focus-main-control', newest)}>{$t.focusMain.control}</p>
      <div class="buttons">
        {#each targets as row (row.item.session_id)}
          <button type="button" class="btn btn-secondary btn-sm" onclick={() => onOpenTask(row.item.session_id)} data-testid={tid('focus-main-control-target', newest)} data-session={row.item.session_id}>
            {$t.focusMain.open}: <span data-content>{cardTitle(row.item)}</span>
          </button>
        {/each}
      </div>
    {/if}
  {:else if intent === 'task'}
    <p>{$t.focusMain.taskProposed}</p>
    <div class="buttons">
      <button type="button" class="btn btn-primary btn-sm" onclick={() => openDraft(draft)} data-testid={tid('focus-main-open-draft', newest)}>{$t.focusMain.openDraft}</button>
    </div>
  {:else if intent === 'ambiguous'}
    <p>{$t.focusMain.ambiguous}</p>
    {#if newest}<div class="buttons">
      <button type="button" class="btn btn-secondary btn-sm" onclick={() => asQuestion(line)} data-testid={tid('focus-main-as-question', newest)}>{$t.focusMain.asQuestion}</button>
      <button type="button" class="btn btn-secondary btn-sm" onclick={() => asTask(line)} data-testid={tid('focus-main-as-task', newest)}>{$t.focusMain.asTask}</button>
    </div>{/if}
  {/if}
{/snippet}

{#snippet questionBody()}
  {#if answer}
    <div class="answer" data-content data-testid="focus-main-answer"><MarkdownContent text={stripFocusBlocks(answer)} /></div>
  {:else if running}
    <p class="muted" data-testid="focus-main-thinking">{$t.focusMain.thinking}</p>
  {/if}
  {#if waitingApproval}<p class="warn" data-testid="focus-main-needs-answer">{$t.focusMain.needsAnswer}</p>{/if}
  {#if busyNote}<p class="muted">{$t.focusMain.busy}</p>{/if}
  {#if queue.length > 0}<p class="muted" data-testid="focus-main-queued">{$t.focusMain.queued(queue.length)}</p>{/if}
  <div class="buttons">
    {#if chatId()}
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => onOpenChat(chatId())} data-testid="focus-main-open-chat">{$t.focusMain.openChat}</button>
    {/if}
    {#if running}
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => void cancelAnswer()} data-testid="focus-main-cancel">{$t.focusMain.cancel}</button>
    {/if}
  </div>
{/snippet}

{#snippet notes()}
  {#if note}<p class="muted" role="status" data-testid="focus-main-note">{note}</p>{/if}
  {#if error}<p class="error" role="alert" data-testid="focus-main-error">{error}</p>{/if}
{/snippet}

<section class="main-input" aria-label={$t.focusMain.label} data-testid="focus-main">
  <form class="compose" onsubmit={(e) => { e.preventDefault(); submit() }}>
    <textarea rows="1" bind:value={text} onkeydown={onKeydown} placeholder={$t.focusMain.placeholder} aria-label={$t.focusMain.label} data-testid="focus-main-input"></textarea>
    <button type="submit" class="btn btn-primary btn-sm" disabled={!text.trim()} data-testid="focus-main-send">{$t.focusMain.send}</button>
  </form>

  {#if !collapsed}{@render between?.()}{/if}

  {#if layout === 'single'}
    {#if last}
      <div class="exchange" data-testid="focus-main-reply" data-intent={last.intent}>
        <p class="me"><span class="who">{$t.focusMain.you}</span> <span data-content>{last.line}</span></p>
        <div class="reply">
          <span class="who">{$t.focusMain.tars}</span>
          {#if last.intent === 'question'}
            {@render questionBody()}
          {:else}
            {@render ruleBody(last.intent, last.line, last.tasks, last.draft, true)}
          {/if}
          {@render notes()}
        </div>
        <button type="button" class="btn btn-ghost btn-xs clear" onclick={clear} data-testid="focus-main-clear">{$t.focusMain.clear}</button>
      </div>
    {/if}
  {:else if !collapsed && (conversation.entries.length > 0 || live || note || error)}
    <div class="thread" role="log" aria-label={$t.focusMain.thread} data-testid="focus-main-thread" bind:this={threadEl}>
      {#if conversation.hidden > 0}
        <button type="button" class="btn btn-ghost btn-xs earlier" onclick={() => { showAll = true }} data-testid="focus-main-show-earlier">{$t.focusMain.showEarlier(conversation.hidden)}</button>
      {:else if showAll && conversation.entries.length > 6}
        <button type="button" class="btn btn-ghost btn-xs earlier" onclick={() => { showAll = false }} data-testid="focus-main-hide-earlier">{$t.focusMain.hideEarlier}</button>
      {/if}
      {#each conversation.entries as entry, i (entry.kind === 'rule' ? `rule-${entry.at}-${entry.exchange.line}` : `chat-${entry.id}`)}
        {@const newest = !live && i === conversation.entries.length - 1}
        <div class="exchange" data-testid={newest ? 'focus-main-reply' : 'focus-main-exchange'} data-intent={entry.kind === 'rule' ? entry.exchange.intent : 'question'}>
          <p class="me"><span class="who">{$t.focusMain.you}</span> <span data-content>{entry.kind === 'rule' ? entry.exchange.line : entry.line}</span></p>
          <div class="reply">
            <span class="who">{$t.focusMain.tars}</span>
            {#if entry.kind === 'rule' && entry.exchange.error}
              <p class="error" role="alert" data-testid={newest ? 'focus-main-send-failed' : 'focus-main-send-failed-earlier'}>{entry.exchange.error}</p>
            {:else if entry.kind === 'rule'}
              {@render ruleBody(entry.exchange.intent, entry.exchange.line, entry.exchange.tasks, entry.exchange.draft, newest)}
            {:else if entry.answer}
              <div class="answer" data-content data-testid={newest ? 'focus-main-answer' : 'focus-main-earlier-answer'}><MarkdownContent text={entry.answer} /></div>
              {#if newest && chatId()}
                <div class="buttons">
                  <button type="button" class="btn btn-ghost btn-sm" onclick={() => onOpenChat(chatId())} data-testid="focus-main-open-chat">{$t.focusMain.openChat}</button>
                </div>
              {/if}
            {/if}
          </div>
        </div>
      {/each}
      {#if live}
        <div class="exchange" data-testid="focus-main-reply" data-intent="question">
          <p class="me"><span class="who">{$t.focusMain.you}</span> <span data-content>{live.line}</span></p>
          <div class="reply">
            <span class="who">{$t.focusMain.tars}</span>
            {@render questionBody()}
          </div>
        </div>
      {/if}
      {@render notes()}
      {#if log.length > 0}
        <button type="button" class="btn btn-ghost btn-xs" onclick={clear} data-testid="focus-main-clear">{$t.focusMain.clear}</button>
      {/if}
    </div>
  {/if}
</section>

<style>
  .main-input {
    display: grid;
    gap: var(--space-2, 8px);
    margin-bottom: var(--space-4, 16px);
  }
  .compose {
    display: flex;
    gap: var(--space-2, 8px);
    align-items: flex-end;
  }
  .compose textarea {
    flex: 1;
    resize: vertical;
    min-height: 2.25rem;
    padding: 8px 10px;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md, 6px);
    background: var(--surface-elevated);
    color: var(--text-primary);
    font: inherit;
  }
  .exchange {
    position: relative;
    display: grid;
    gap: 6px;
    padding: 10px 12px;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md, 6px);
    background: var(--surface-elevated);
  }
  .who {
    font-weight: 600;
    color: var(--text-secondary);
    margin-right: 6px;
  }
  .me, .reply p { margin: 0; }
  .rows { list-style: none; margin: 4px 0 0; padding: 0; display: grid; gap: 4px; }
  .row {
    display: flex;
    gap: 8px;
    justify-content: space-between;
    width: 100%;
    padding: 4px 6px;
    border: 0;
    border-radius: 4px;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .row:hover { background: var(--surface-hover); }
  .facts { color: var(--text-secondary); white-space: nowrap; }
  .buttons { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
  .muted { color: var(--text-secondary); }
  .warn { color: var(--warning); }
  .error { color: var(--error); }
  .clear { position: absolute; top: 6px; right: 6px; }
  .thread { display: grid; gap: 8px; }
  .thread > .exchange { padding-right: 12px; }
  .earlier { justify-self: start; }
</style>
