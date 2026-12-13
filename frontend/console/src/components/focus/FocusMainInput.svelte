<script lang="ts">
  // The focus board's input line (Focus v3 phase 4, focus.main_enabled).
  // lib/focusMain decides what a line asks for; this component only acts on
  // it: a status question is answered from the board's facts, a bare
  // "yes"/"stop" points at the tasks' own buttons, a request for work offers
  // a draft the person opens and starts, and a plain question goes to one
  // focus chat with no folder — the ordinary chat turn, its claim and the
  // same "after this answer" queue the chat screen keeps. Nothing here
  // starts, approves, stops or cancels a task: the one thing it cancels is
  // its own answer in the board chat.
  import { onDestroy, onMount } from 'svelte'
  import { t } from '../../i18n'
  import { APIRequestError, attachChatStream, cancelChat, streamChat } from '../../lib/api'
  import { focusChatsAPI } from '../../lib/api/focusChats'
  import type { ChatMessage } from '../../lib/chatMessages'
  import { applySideEvent } from '../../lib/sideSession'
  import { refusedBusy, takeQueued } from '../../lib/focusChat'
  import { stageLabel, stripFocusBlocks } from '../../lib/focus'
  import type { BoardActivity, BoardRow } from '../../lib/focusBoard'
  import {
    boardFolder, boardStatus, controlTargets, newBoardRequestID, routeBoardInput,
    BOARD_CHAT_KEY, BOARD_LAST_KEY, readBoardLast, writeBoardLast,
    type BoardDraft, type BoardFolder, type BoardLast,
  } from '../../lib/focusMain'
  import type { ChatEvent, FocusListItem } from '../../lib/types'
  import MarkdownContent from '../MarkdownContent.svelte'

  interface Props {
    items: FocusListItem[]
    activity: BoardActivity | null
    folders: BoardFolder[]
    onOpenTask: (sessionId: string) => void
    onOpenChat: (sessionId: string) => void
    onOpenDraft: (draft: BoardDraft) => void
  }

  let { items, activity, folders, onOpenTask, onOpenChat, onOpenDraft }: Props = $props()

  const chatsApi = focusChatsAPI(null)
  const local = typeof localStorage === 'undefined' ? null : localStorage
  const session = typeof sessionStorage === 'undefined' ? null : sessionStorage

  let text = $state('')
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

  const answer = $derived(messages.findLast((m) => m.role === 'assistant' && m.text.trim())?.text || last?.answer || '')
  const waitingApproval = $derived(messages.some((m) => m.role === 'approval' && m.approval?.state === 'pending'))
  const status = $derived(last?.intent === 'status' ? boardStatus({ intent: 'status', tasks: last.tasks ?? [] }, items, activity, new Date()) : null)
  const targets = $derived(last?.intent === 'control' ? controlTargets(items, activity, new Date()) : [])

  function remember(next: BoardLast | null) {
    last = next
    writeBoardLast(session, next)
  }

  function chatId(): string {
    try {
      return local?.getItem(BOARD_CHAT_KEY) ?? ''
    } catch {
      return ''
    }
  }

  function setChatId(id: string) {
    try {
      if (id) local?.setItem(BOARD_CHAT_KEY, id)
      else local?.removeItem(BOARD_CHAT_KEY)
    } catch {
      // Not kept: the next question starts another board chat.
    }
  }

  // boardChat is the board's chat, when it still exists.
  async function boardChat(): Promise<string> {
    const id = chatId()
    if (!id) return ''
    try {
      const chat = await chatsApi.get(id)
      if (chat.archived) await chatsApi.patch(id, { archived: false }).catch(() => null)
      return id
    } catch (err) {
      if (err instanceof APIRequestError && err.status === 404) setChatId('')
      return err instanceof APIRequestError && err.status === 404 ? '' : id
    }
  }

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
        return
      case 'control':
        remember({ line, intent: 'control' })
        return
      case 'task':
        propose(line)
        return
      case 'question':
        void ask(line)
        return
      default:
        remember({ line, intent: 'ambiguous' })
    }
  }

  function propose(line: string) {
    const pick = boardFolder(line, folders)
    remember({ line, intent: 'task', draft: { goal: line, cwd: pick.cwd, candidates: pick.candidates, requestId: newBoardRequestID() } })
  }

  function openDraft() {
    if (last?.draft) onOpenDraft(last.draft)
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
    const replyId = `board-reply-${Date.now()}`
    const onEvent = (event: ChatEvent) => {
      messages = applySideEvent(messages, event, replyId)
    }
    const ac = new AbortController()
    controller = ac
    let refused = false
    try {
      const id = await boardChat()
      if (!id) {
        // The first question starts the board's chat: no folder, reads only;
        // the server sends the first turn and this line follows it.
        const made = await chatsApi.create({ cwd: '', message: line })
        setChatId(made.session_id)
        await followFirstTurn(made.session_id, line, onEvent, ac.signal)
      } else {
        await streamChat({ message: line, session_id: id, interactive_permissions: true }, onEvent, ac.signal)
      }
    } catch (err) {
      if (refusedBusy(err)) {
        // Another turn holds the board chat: keep the words for after it.
        refused = true
        busyNote = true
        queue = [...queue, line]
      } else if (!(err instanceof DOMException && err.name === 'AbortError')) {
        error = $t.focusMain.failed(fail(err))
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

  function asQuestion() {
    if (last) void ask(last.line)
  }

  function asTask() {
    if (last) propose(last.line)
  }

  function clear() {
    remember(null)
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
    // A reload while the board chat answered: follow it to its end.
    const id = chatId()
    if (id && last?.intent === 'question' && activity?.running?.some((r) => r.session_id === id)) void follow()
  })

  onDestroy(() => {
    destroyed = true
    controller?.abort()
  })
</script>

<section class="main-input" aria-label={$t.focusMain.label} data-testid="focus-main">
  <form class="compose" onsubmit={(e) => { e.preventDefault(); submit() }}>
    <textarea rows="1" bind:value={text} onkeydown={onKeydown} placeholder={$t.focusMain.placeholder} aria-label={$t.focusMain.label} data-testid="focus-main-input"></textarea>
    <button type="submit" class="btn btn-primary btn-sm" disabled={!text.trim()} data-testid="focus-main-send">{$t.focusMain.send}</button>
  </form>

  {#if last}
    <div class="exchange" data-testid="focus-main-reply" data-intent={last.intent}>
      <p class="me"><span class="who">{$t.focusMain.you}</span> <span data-content>{last.line}</span></p>
      <div class="reply">
        <span class="who">{$t.focusMain.tars}</span>
        {#if last.intent === 'status' && status}
          {#if status.rows.length === 0}
            <p data-testid="focus-main-status-none">{$t.focusMain.statusNone}</p>
          {:else}
            {#if !status.named}<p data-testid="focus-main-status-counts">{$t.focusMain.statusCounts(status.running, status.waiting, status.working)}</p>{/if}
            <ul class="rows">
              {#each status.rows as row (row.item.session_id)}
                <li>
                  <button type="button" class="row" onclick={() => onOpenTask(row.item.session_id)} data-testid="focus-main-status-row" data-session={row.item.session_id}>
                    <span class="title" data-content>{row.item.title || row.item.goal}</span>
                    <span class="facts">{rowLabel(row)} · {stageLabel({ template: row.item.template, stages: [{ id: row.item.current, label: row.item.current_label }] }, row.item.current, $t.focus)}</span>
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
        {:else if last.intent === 'control'}
          {#if targets.length === 0}
            <p data-testid="focus-main-control-none">{$t.focusMain.controlNone}</p>
          {:else}
            <p data-testid="focus-main-control">{$t.focusMain.control}</p>
            <div class="buttons">
              {#each targets as row (row.item.session_id)}
                <button type="button" class="btn btn-secondary btn-sm" onclick={() => onOpenTask(row.item.session_id)} data-testid="focus-main-control-target" data-session={row.item.session_id}>
                  {$t.focusMain.open}: <span data-content>{row.item.title || row.item.goal}</span>
                </button>
              {/each}
            </div>
          {/if}
        {:else if last.intent === 'task'}
          <p>{$t.focusMain.taskProposed}</p>
          <div class="buttons">
            <button type="button" class="btn btn-primary btn-sm" onclick={openDraft} data-testid="focus-main-open-draft">{$t.focusMain.openDraft}</button>
          </div>
        {:else if last.intent === 'ambiguous'}
          <p>{$t.focusMain.ambiguous}</p>
          <div class="buttons">
            <button type="button" class="btn btn-secondary btn-sm" onclick={asQuestion} data-testid="focus-main-as-question">{$t.focusMain.asQuestion}</button>
            <button type="button" class="btn btn-secondary btn-sm" onclick={asTask} data-testid="focus-main-as-task">{$t.focusMain.asTask}</button>
          </div>
        {:else if last.intent === 'question'}
          {#if answer}
            <div class="answer" data-testid="focus-main-answer"><MarkdownContent text={stripFocusBlocks(answer)} /></div>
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
        {/if}
        {#if note}<p class="muted" role="status" data-testid="focus-main-note">{note}</p>{/if}
        {#if error}<p class="error" role="alert" data-testid="focus-main-error">{error}</p>{/if}
      </div>
      <button type="button" class="btn btn-ghost btn-xs clear" onclick={clear} data-testid="focus-main-clear">{$t.focusMain.clear}</button>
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
    background: var(--surface-raised);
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
    background: var(--surface-raised);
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
  .warn { color: var(--warning, #e0b03e); }
  .error { color: var(--danger, #e05b5b); }
  .clear { position: absolute; top: 6px; right: 6px; }
</style>
