<script lang="ts">
  // The focus board (ADR §3, focus-first W1): every task, grouped by what it
  // waits on — the person, a running turn, GitHub, nothing (in progress),
  // stopped, finished. Grouping is lib/focusBoard's, from the facts the
  // list item and /v1/chat/activity carry; this screen decides nothing.
  import { onDestroy, onMount } from 'svelte'
  import { t } from '../../i18n'
  import { focusCritical, getChatActivity, getFocusQueue, listFocusPipelines } from '../../lib/api'
  import { listEasyBoard } from '../../lib/api/easy'
  import { stageLabel } from '../../lib/focus'
  import { boardGroupOrder, boardSummary, focusBoard, type BoardActivity } from '../../lib/focusBoard'
  import { showQueue } from '../../lib/focusQueue'
  import type { FocusCriticalAction, FocusListItem, FocusQueue as FocusQueueState } from '../../lib/types'
  import FocusCritical from './FocusCritical.svelte'
  import FocusNewTask from './FocusNewTask.svelte'
  import FocusNewChat from './FocusNewChat.svelte'
  import { focusChatsAPI, modelMissing, streamFocusEvents, type FocusChat } from '../../lib/api/focusChats'
  import { chatBadges, chatRows, unreadCount } from '../../lib/focusChat'
  import { listAgentRuntimeSubagents } from '../../lib/api'
  import FocusQueue from './FocusQueue.svelte'
  import { consoleMode } from '../../lib/stores/consoleMode.svelte'
  import { SETUP_KEYS, setupFlag } from '../../lib/focusSetup'

  interface Props {
    onNavigate: (path: string) => void
    // The first-run card's "Connect now": back to the setup's GitHub step.
    onConnectGitHub?: () => void
  }

  let { onNavigate, onConnectGitHub }: Props = $props()

  // The person put GitHub off during the first run (FocusSetup).
  const ghLater = setupFlag(typeof localStorage === 'undefined' ? null : localStorage, SETUP_KEYS.ghLater)

  const vibeNoticeKey = 'tars.focus.vibeHiddenDismissed'

  let items = $state<FocusListItem[]>([])
  let activity = $state<BoardActivity | null>(null)
  let queue = $state<FocusQueueState | null>(null)
  let now = $state(new Date())
  let loaded = $state(false)
  let error = $state('')
  let creating = $state(false)
  let showEarlier = $state(false)
  let vibeHidden = $state(false)
  let timer: ReturnType<typeof setInterval> | null = null
  // Focus chats (docs/plans/focus-chat W1): a group of their own after the
  // tasks, never counted in the task groups or the running slots.
  const chatsApi = focusChatsAPI(null)
  let chats = $state<FocusChat[]>([])
  let archivedChats = $state<FocusChat[]>([])
  let showArchivedChats = $state(false)
  let chatting = $state(false)
  let noModel = $state(false)
  let chatTier = $state('')
  let events: AbortController | null = null

  async function refreshChats() {
    try {
      const [active, archived] = await Promise.all([chatsApi.list(false), chatsApi.list(true)])
      chats = active
      archivedChats = archived
    } catch {
      // An older desk has no focus chats: the group stays away.
      chats = []
      archivedChats = []
    }
  }

  // The focus event stream says which chat changed: read the chats again.
  // Pipelines keep their 15-second timer.
  async function followEvents() {
    let wait = 1000
    while (events && !events.signal.aborted) {
      const ac = events
      try {
        await streamFocusEvents((event) => {
          wait = 1000
          if (event.type === 'chat') void refreshChats()
          else if (event.type === 'pipeline') void refresh()
        }, ac.signal)
      } catch {
        // Dropped or refused; try again a little later.
      }
      if (ac.signal.aborted) return
      await new Promise((resolve) => setTimeout(resolve, wait))
      wait = Math.min(wait * 2, 30_000)
      void refreshChats()
    }
  }

  function openNewChat() {
    creating = false
    chatting = true
    void modelMissing().then((missing) => { noModel = missing })
  }

  // C opens a new chat, as long as nothing is being typed.
  function onKeydown(e: KeyboardEvent) {
    if (e.key !== 'c' || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || chatting || creating) return
    const el = e.target as HTMLElement | null
    if (el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName))) return
    e.preventDefault()
    openNewChat()
  }

  function openChat(id: string) {
    onNavigate(`/console/focus/chat/${encodeURIComponent(id)}`)
  }

  async function refresh() {
    try {
      // Activity is extra: a desk that cannot answer it still lists tasks.
      // So is the queue: a desk before focus-first phase 6 has none.
      const [list, act, q] = await Promise.all([listFocusPipelines(), getChatActivity().catch(() => null), getFocusQueue().catch(() => null)])
      items = list
      activity = act
      queue = q
      now = new Date()
      error = ''
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      loaded = true
    }
  }

  // After an upgrade a workspace may hold vibe mode projects that focus
  // mode no longer shows: say so once, until dismissed.
  async function checkVibeProjects() {
    if (consoleMode.expert) return
    try {
      if (localStorage.getItem(vibeNoticeKey)) return
    } catch {
      return
    }
    try {
      const page = await listEasyBoard({ limit: 1 })
      vibeHidden = page.projects.length > 0 || page.archived > 0
    } catch {
      vibeHidden = false
    }
  }

  function dismissVibe() {
    vibeHidden = false
    try {
      localStorage.setItem(vibeNoticeKey, '1')
    } catch {
      // Not kept: the notice comes back next time, nothing worse.
    }
  }

  onMount(() => {
    void refresh()
    void refreshChats()
    void checkVibeProjects()
    void listAgentRuntimeSubagents().then((resp) => { chatTier = resp.default_tier ?? '' }).catch(() => {})
    timer = setInterval(() => { void refresh(); void refreshChats() }, 15_000)
    events = new AbortController()
    void followEvents()
  })

  onDestroy(() => {
    if (timer) clearInterval(timer)
    events?.abort()
    events = null
  })

  let board = $derived(focusBoard(items, activity, now))
  let summary = $derived(boardSummary(board))
  // Critical stops are answered in place at the top of the board.
  let critical = $derived(board.waiting.filter((r) => !!r.item.critical))
  let shown = $derived(boardGroupOrder.filter((g) => board[g].length > 0 && (g !== 'earlier' || showEarlier)))
  // The queue sits after the groups that still work (W1 ④), before the
  // finished ones.
  let queueShown = $derived(showQueue(queue))
  let queueBefore = $derived(shown.find((g) => g === 'done' || g === 'earlier') ?? '')
  let chatList = $derived(chatRows(chats))
  let chatUnread = $derived(unreadCount(chatList))

  let answering = $state('')
  let answerError = $state<Record<string, string>>({})

  async function answer(id: string, action: FocusCriticalAction, note?: string) {
    answering = id
    answerError = { ...answerError, [id]: '' }
    try {
      await focusCritical(id, action, note)
    } catch (err) {
      answerError = { ...answerError, [id]: $t.focus.critical.failed(err instanceof Error ? err.message : String(err)) }
    } finally {
      answering = ''
      await refresh()
    }
  }

  function open(id: string) {
    onNavigate(`/console/focus/${encodeURIComponent(id)}`)
  }
</script>

{#snippet chatGroup()}
  {#if chatList.length > 0 || archivedChats.length > 0}
    <section class="group" data-testid="focus-group-chats">
      <h3>{$t.focusChat.group} <span class="count mono">{chatList.length}</span>{#if chatUnread > 0}{' '}<span class="unread-count" data-testid="focus-chats-unread">{$t.focusChat.unread(chatUnread)}</span>{/if}</h3>
      <ul class="task-list">
        {#each showArchivedChats ? [...chatList, ...archivedChats] : chatList as chat (chat.session_id)}
          {@const badges = chatBadges(chat, chatTier)}
          <li>
            <button type="button" class="task-row chat-row" class:archived={chat.archived} onclick={() => openChat(chat.session_id)} data-testid="focus-chat" data-session={chat.session_id} data-unread={chat.unread ? 'true' : 'false'}>
              <span class="dot" class:on={chat.unread} aria-label={chat.unread ? $t.focusChat.unreadDot : undefined} data-testid={chat.unread ? 'focus-chat-unread' : undefined}></span>
              <span class="task-main">
                <span class="task-title" data-content>{chat.title}</span>
                <span class="task-goal" data-content>{chat.last_message || $t.focusChat.noMessage}</span>
              </span>
              <span class="task-facts">
                {#if badges.folder}<span class="badge badge-default mono" title={chat.cwd} data-content>{badges.folder}</span>{/if}
                <span class="badge badge-default" data-testid="focus-chat-permission">{badges.edit ? $t.focusChat.askToEdit : $t.focusChat.readOnly}</span>
                {#if badges.engine}<span class="badge badge-accent mono" data-testid="focus-chat-engine">{badges.engine}</span>{/if}
                {#if badges.tasks > 0}<span class="badge badge-default">{$t.focusChat.tasks(badges.tasks)}</span>{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>
      {#if archivedChats.length > 0}
        <button type="button" class="btn btn-ghost btn-sm earlier-toggle" onclick={() => { showArchivedChats = !showArchivedChats }} data-testid="focus-chats-show-archived">
          {showArchivedChats ? $t.focusChat.hideArchived : $t.focusChat.showArchived(archivedChats.length)}
        </button>
      {/if}
    </section>
  {/if}
{/snippet}

<svelte:window onkeydown={onKeydown} />

<div class="focus-home" data-testid="focus-home">
  <header class="home-header">
    <div>
      <h2>{$t.focus.home.title}</h2>
      {#if loaded && items.length > 0}
        <p class="subtitle" data-testid="focus-board-summary">{$t.focus.home.summary(summary.running, summary.waiting, summary.done)}{#if queueShown && queue}{' · '}<span class="mono" data-testid="focus-queue-slots">{$t.focus.queue.slots(queue.running, queue.max_running)}</span>{/if}</p>
      {:else}
        <p class="subtitle">{$t.focus.home.subtitle}</p>
      {/if}
    </div>
    <div class="home-actions">
      {#if consoleMode.expert}
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console')}>{$t.focus.home.advanced}</button>
      {/if}
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console/focus/release')} data-testid="focus-release-open">{$t.focus.release.open}</button>
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console/focus/templates')} data-testid="focus-templates-open">{$t.focus.templateEditor.open}</button>
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console/focus/memory')} data-testid="focus-memory-open">{$t.memoryScreen.open}</button>
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console/focus/settings')} data-testid="focus-settings-open">{$t.focus.home.settings}</button>
      {#if !chatting}
        <button type="button" class="btn btn-secondary" title={$t.focusChat.newChatTitle} onclick={openNewChat} data-testid="focus-new-chat-open">{$t.focusChat.newChat}</button>
      {/if}
      {#if !creating}
        <button type="button" class="btn btn-primary" onclick={() => { creating = true; chatting = false }} data-testid="focus-new-task-open">{$t.focus.home.newTask}</button>
      {/if}
    </div>
  </header>

  {#if vibeHidden}
    <p class="banner notice" data-testid="focus-vibe-hidden">
      <span>{$t.focus.home.vibeHidden}</span>
      <button type="button" class="btn btn-ghost btn-sm" onclick={dismissVibe}>{$t.focus.home.vibeHiddenDismiss}</button>
    </p>
  {/if}

  {#if chatting}
    <FocusNewChat {noModel} onCreated={openChat} onCancel={() => { chatting = false }} />
  {/if}

  {#if creating}
    <FocusNewTask {queue} onCreated={open} onQueued={() => { creating = false; void refresh() }} onCancel={() => { creating = false }} />
  {/if}

  {#if error}
    <p class="banner error">{$t.focus.home.loadFailed(error)}</p>
  {/if}

  {#if critical.length > 0}
    <section class="waiting" aria-label={$t.focus.critical.waiting(critical.length)} data-testid="focus-waiting">
      <h3>{$t.focus.critical.waiting(critical.length)}</h3>
      {#each critical as row (row.item.session_id)}
        {#if row.item.critical}
          <FocusCritical
            critical={row.item.critical}
            busy={answering === row.item.session_id}
            error={answerError[row.item.session_id] ?? ''}
            onAnswer={(action, note) => void answer(row.item.session_id, action, note)}
            onOpen={() => open(row.item.session_id)}
          />
        {/if}
      {/each}
    </section>
  {/if}

  {#if loaded && items.length === 0 && !error && !queueShown}
    {#if chatList.length === 0 && archivedChats.length === 0}
      {#if !creating && !chatting}
        <section class="first" data-testid="focus-first-run">
          <h3>{$t.focus.home.first.title}</h3>
          <div class="first-choices">
            <div class="first-choice picked">
              <h4>{$t.focus.home.first.taskTitle}</h4>
              <p>{$t.focus.home.first.taskBody}</p>
              <button type="button" class="btn btn-primary" onclick={() => { creating = true; chatting = false }} data-testid="focus-first-task">{$t.focus.home.first.taskStart}</button>
            </div>
            <div class="first-choice">
              <h4>{$t.focus.home.first.chatTitle}</h4>
              <p>{$t.focus.home.first.chatBody}</p>
              <button type="button" class="btn btn-secondary" onclick={openNewChat} data-testid="focus-first-chat">{$t.focus.home.first.chatStart}</button>
            </div>
          </div>
          {#if ghLater && onConnectGitHub}
            <p class="first-line" data-testid="focus-first-gh">
              {$t.focus.home.first.ghLater}
              <button type="button" class="first-link" onclick={onConnectGitHub}>{$t.focus.home.first.ghConnect}</button>
            </p>
          {/if}
          <p class="first-line">
            {$t.focus.home.first.phone}
            <button type="button" class="first-link" onclick={() => onNavigate('/console/focus/settings')}>{$t.focus.home.first.phoneLink}</button>
          </p>
        </section>
      {/if}
    {:else}
      <p class="empty">{$t.focus.home.empty}</p>
    {/if}
    {@render chatGroup()}
  {:else}
    {#each shown as group (group)}
      {#if group === 'earlier'}{@render chatGroup()}{/if}
      {#if queueShown && queue && group === queueBefore}
        <FocusQueue {queue} onChanged={() => void refresh()} onStarted={open} />
      {/if}
      <section class="group" data-testid="focus-group-{group}">
        <h3>{$t.focus.home.groups[group]} <span class="count mono">{board[group].length}</span></h3>
        {#if group === 'facts'}<p class="hint">{$t.focus.home.factsHint}</p>{/if}
        <ul class="task-list">
          {#each board[group] as row (row.item.session_id)}
            {@const item = row.item}
            <li>
              <button type="button" class="task-row" class:waiting={group === 'waiting'} onclick={() => open(item.session_id)} data-testid="focus-task" data-session={item.session_id} data-group={group}>
                <span class="task-main">
                  <span class="task-title" data-content>{item.title || item.goal}</span>
                  {#if item.goal && item.goal !== item.title}<span class="task-goal" data-content>{item.goal}</span>{/if}
                </span>
                <span class="task-facts">
                  <span class="badge badge-default">{stageLabel({ template: item.template, stages: [{ id: item.current, label: item.current_label }] }, item.current, $t.focus)}</span>
                  {#if item.critical}<span class="badge badge-warning" data-testid="focus-task-critical">{$t.focus.critical.label}</span>{:else if item.goal_mode}<span class="badge badge-accent" data-testid="focus-task-goal">{$t.focus.screen.goal}</span>{/if}
                  {#if item.pr}
                    <span class="mono pr" data-testid="focus-task-pr">{$t.focus.home.pr(item.pr.number)}{#if item.pr.checks.passed + item.pr.checks.failed + item.pr.checks.pending > 0}{" "}<span class:failed={item.pr.checks.failed > 0}>{$t.focus.home.checks(item.pr.checks.passed, item.pr.checks.failed, item.pr.checks.pending)}</span>{/if}</span>
                  {/if}
                  {#if group === 'waiting' && !item.critical && item.open_gate}
                    <span class="badge badge-warning">{$t.focus.home.gateOpen}</span>
                  {/if}
                  {#if item.slot === 'waiting_slot'}<span class="badge badge-default" data-testid="focus-task-waiting-slot">{$t.focus.queue.waitingSlot}</span>{/if}
                  {#if row.approvals > 0}
                    <span class="mono needs">{$t.focus.home.approvals(row.approvals)}</span>
                  {:else if row.running && group !== 'running'}
                    <span class="mono running">{$t.focus.home.turnRunning}</span>
                  {/if}
                </span>
              </button>
            </li>
          {/each}
        </ul>
      </section>
    {/each}
    {#if queueShown && queue && !queueBefore}
      <FocusQueue {queue} onChanged={() => void refresh()} onStarted={open} />
    {/if}
    {#if !shown.includes('earlier')}{@render chatGroup()}{/if}
    {#if board.earlier.length > 0}
      <button type="button" class="btn btn-ghost btn-sm earlier-toggle" onclick={() => { showEarlier = !showEarlier }} data-testid="focus-show-earlier">
        {showEarlier ? $t.focus.home.hideEarlier : $t.focus.home.showEarlier(board.earlier.length)}
      </button>
    {/if}
  {/if}
</div>

<style>
  .focus-home {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    max-width: 880px;
    margin: 0 auto;
    padding: var(--space-6) var(--space-6) var(--space-10);
  }

  .home-header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-4);
  }

  h2 {
    margin: 0;
  }

  .subtitle {
    margin: var(--space-1) 0 0;
    color: var(--text-secondary);
    font-size: var(--text-sm);
  }

  .home-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: var(--space-2);
  }

  .waiting,
  .group {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  h3 {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
    font-weight: 600;
  }

  .count {
    color: var(--text-tertiary);
    font-weight: 400;
  }

  .hint {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  .task-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .task-row {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    width: 100%;
    padding: var(--space-3) var(--space-4);
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    color: var(--text-primary);
    text-align: left;
    cursor: pointer;
  }

  .task-row:hover {
    border-color: var(--border-strong);
  }

  .task-row.waiting {
    border-color: var(--warning);
  }

  .task-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .task-title {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .task-goal {
    font-size: var(--text-xs);
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .task-facts {
    display: inline-flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: var(--space-2);
  }

  .pr,
  .running {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .pr .failed {
    color: var(--error);
  }

  .needs {
    font-size: var(--text-xs);
    color: var(--warning);
  }

  .chat-row.archived {
    opacity: 0.7;
  }

  .dot {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: transparent;
  }

  .dot.on {
    background: var(--primary);
  }

  .unread-count {
    color: var(--primary);
    font-weight: 400;
  }

  .earlier-toggle {
    align-self: flex-start;
  }

  .first {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    max-width: 880px;
  }
  .first h3 {
    margin: 0;
    font-size: var(--text-2xl);
    font-weight: 600;
    color: var(--text-primary);
  }
  .first-choices {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-4);
  }
  .first-choice {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-3);
    padding: var(--space-5);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
  }
  .first-choice.picked {
    border-color: var(--primary);
    background: var(--surface-elevated);
  }
  .first-choice h4 {
    margin: 0;
    font-size: var(--text-lg);
    font-weight: 600;
  }
  .first-choice p {
    margin: 0;
    color: var(--text-secondary);
    line-height: 1.6;
  }
  .first-choice .btn {
    margin-top: auto;
  }
  .first-line {
    margin: 0;
    color: var(--text-secondary);
    font-size: var(--text-sm);
  }
  .first-link {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    color: var(--primary-text);
    text-decoration: underline;
    cursor: pointer;
  }
  @media (max-width: 640px) {
    .first-choices {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .empty {
    margin: 0;
    padding: var(--space-8) var(--space-4);
    text-align: center;
    color: var(--text-tertiary);
    border: 1px dashed var(--border-default);
    border-radius: var(--radius-lg);
  }

  .banner {
    margin: 0;
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }

  .banner.error {
    background: var(--error-muted);
    color: var(--error);
  }

  .banner.notice {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    color: var(--text-secondary);
  }
</style>
