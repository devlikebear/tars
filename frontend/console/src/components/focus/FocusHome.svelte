<script lang="ts">
  // The focus board (ADR §3, focus-first W1): every task, grouped by what it
  // waits on — the person, a running turn, GitHub, nothing (in progress),
  // stopped, finished. Grouping is lib/focusBoard's, from the facts the
  // list item and /v1/chat/activity carry; this screen decides nothing.
  import FocusNav from './FocusNav.svelte'
  import { onDestroy, onMount } from 'svelte'
  import ConsoleIcon from '../ConsoleIcon.svelte'
  import { isTypingTarget } from '../../lib/shortcuts'
  import { t } from '../../i18n'
  import { focusCritical, getChatActivity, getFocusQueue, listFocusPipelines } from '../../lib/api'
  import { listEasyBoard } from '../../lib/api/easy'
  import { stageLabel } from '../../lib/focus'
  import { boardGroupOrder, boardSummary, focusBoard, type BoardActivity, type BoardGroup } from '../../lib/focusBoard'
  import { activeCards, cardTitle, criticalStack, foldLine, pickSelected, queueCount } from '../../lib/focusBoardLayout'
  import FocusBoardDetail from './FocusBoardDetail.svelte'
  import { showQueue } from '../../lib/focusQueue'
  import type { FocusCriticalAction, FocusListItem, FocusQueue as FocusQueueState } from '../../lib/types'
  import FocusCritical from './FocusCritical.svelte'
  import FocusNewTask from './FocusNewTask.svelte'
  import FocusNewChat from './FocusNewChat.svelte'
  import { focusChatsAPI, modelMissing, streamFocusEvents, type FocusChat } from '../../lib/api/focusChats'
  import { chatBadges, chatRows, unreadCount } from '../../lib/focusChat'
  import { listAgentRuntimeSubagents } from '../../lib/api'
  import FocusQueue from './FocusQueue.svelte'
  import FocusTaskCleanup from './FocusTaskCleanup.svelte'
  import { focusUnarchive } from '../../lib/api'
  import { failedCount } from '../../lib/focusTaskCleanup'
  import type { FocusCleanupAction, FocusCleanupOutcome } from '../../lib/types'
  import { consoleMode } from '../../lib/stores/consoleMode.svelte'
  import { SETUP_KEYS, setupFlag } from '../../lib/focusSetup'
  import { getFocusBoard, type FocusBoardState } from '../../lib/api'
  import type { BoardDraft } from '../../lib/focusMain'
  import FocusMainInput from './FocusMainInput.svelte'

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
  // Archived tasks (focus_task_cleanup.go): folded after the board.
  let archivedTasks = $state<FocusListItem[]>([])
  let showArchivedTasks = $state(false)
  // The archive/delete dialog for one task, and what the last one left.
  let cleaning = $state<{ id: string; title: string; action: FocusCleanupAction } | null>(null)
  let cleanupNote = $state('')
  let activity = $state<BoardActivity | null>(null)
  let queue = $state<FocusQueueState | null>(null)
  let now = $state(new Date())
  let loaded = $state(false)
  let error = $state('')
  // Only mount editors the user opened. Keep the inactive one in memory
  // while switching so folder choices, options and attachments survive.
  let editor = $state<'task' | 'chat' | null>(null)
  let taskOpen = $state(false)
  let chatOpen = $state(false)
  const creating = $derived(editor === 'task')
  const chatting = $derived(editor === 'chat')
  let showEarlier = $state(false)
  let vibeHidden = $state(false)
  let timer: ReturnType<typeof setInterval> | null = null
  // Focus chats (docs/plans/focus-chat W1): a group of their own after the
  // tasks, never counted in the task groups or the running slots.
  const chatsApi = focusChatsAPI(null)
  let chats = $state<FocusChat[]>([])
  let archivedChats = $state<FocusChat[]>([])
  let showArchivedChats = $state(false)
  let noModel = $state(false)
  let chatTier = $state('')
  let events: AbortController | null = null
  // The board's input line (focus.main_enabled, off by default): off or on
  // an older desk, the board is exactly what it was.
  let mainBoard = $state<FocusBoardState | null>(null)
  // A draft the input opened in the New task sheet.
  let boardDraft = $state<BoardDraft | null>(null)
  // Counts the focus events that name the board chat, so the board
  // conversation reads its transcript again (another tab asked).
  let boardChatChanged = $state(0)
  // The two-column board (docs/plans/focus-main/phase-4b-board-layout.md,
  // only with the input on): which card the right column shows and
  // whether the folded line is open, both kept in this tab.
  const selectedKey = 'tars.focus.board.selected'
  const foldKey = 'tars.focus.board.fold'
  let picked = $state(readTab(selectedKey))
  let foldOpen = $state(readTab(foldKey) === '1')

  function readTab(key: string): string {
    try {
      return sessionStorage.getItem(key) ?? ''
    } catch {
      return ''
    }
  }

  function writeTab(key: string, value: string) {
    try {
      sessionStorage.setItem(key, value)
    } catch {
      // Not kept: a reload starts from the first card and a closed fold.
    }
  }

  // The card on the right stays the person's until they pick another: the
  // first card shown is kept too, so a task that newly stops or waits
  // (and so moves to the top) never takes the right column.
  $effect(() => {
    if (board2 && selected && selected !== picked) select(selected)
  })

  function select(id: string) {
    picked = id
    writeTab(selectedKey, id)
  }

  function toggleFold() {
    foldOpen = !foldOpen
    writeTab(foldKey, foldOpen ? '1' : '')
  }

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
          if (event.type === 'chat') {
            void refreshChats()
            if (event.session_id && event.session_id === mainBoard?.chat_id) boardChatChanged += 1
          }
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
    chatOpen = true
    editor = 'chat'
    void modelMissing().then((missing) => { noModel = missing })
  }

  function openNewTask() {
    boardDraft = null
    taskOpen = true
    editor = 'task'
  }

  function openBoardDraft(draft: BoardDraft) {
    boardDraft = draft
    taskOpen = true
    editor = 'task'
  }

  function closeTask() {
    boardDraft = null
    taskOpen = false
    editor = chatOpen ? 'chat' : null
  }

  function closeChat() {
    chatOpen = false
    editor = taskOpen ? 'task' : null
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.defaultPrevented || e.isComposing || e.repeat || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return
    if (chatting || creating || isTypingTarget(e.target) || document.querySelector('[aria-modal="true"]')) return
    if (e.key !== 'c' && e.key !== 'n') return
    e.preventDefault()
    if (e.key === 'n') openNewTask()
    else openNewChat()
  }

  function openChat(id: string) {
    onNavigate(`/console/focus/chat/${encodeURIComponent(id)}`)
  }

  async function refresh() {
    try {
      // Activity is extra: a desk that cannot answer it still lists tasks.
      // So is the queue: a desk before focus-first phase 6 has none.
      const [list, act, q, archived] = await Promise.all([
        listFocusPipelines(),
        getChatActivity().catch(() => null),
        getFocusQueue().catch(() => null),
        listFocusPipelines(true).catch(() => [] as FocusListItem[]),
      ])
      items = list
      archivedTasks = archived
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
    void getFocusBoard().then((state) => { mainBoard = state }).catch(() => { mainBoard = null })
    timer = setInterval(() => { void refresh(); void refreshChats() }, 15_000)
    events = new AbortController()
    void followEvents()
  })

  onDestroy(() => {
    if (timer) clearInterval(timer)
    events?.abort()
    events = null
  })

  let query = $state('')
  const term = $derived(query.trim().toLowerCase())
  const allTasks = $derived(focusBoard(items, activity, now))
  const summary = $derived(boardSummary(allTasks))
  // Search only filters the task rows. Live totals, critical decisions,
  // chats and the queue remain visible regardless of the search term.
  const matches = $derived(items.filter(item =>
    [item.title, item.goal, item.pr && `#${item.pr.number}`]
      .some(value => value?.toLowerCase().includes(term))))
  const board = $derived(term ? focusBoard(matches, activity, now) : allTasks)
  // Critical stops are answered in place at the top of the board.
  let critical = $derived(allTasks.waiting.filter((r) => !!r.item.critical))
  let shown = $derived(boardGroupOrder.filter((g) => board[g].length > 0 && (g !== 'earlier' || term || showEarlier)))
  // The queue sits after the groups that still work (W1 ④), before the
  // finished ones.
  let queueShown = $derived(showQueue(queue))
  function queueSlot(groups: BoardGroup[]): BoardGroup | '' {
    return groups.find((g) => g === 'done' || g === 'earlier') ?? ''
  }
  let chatList = $derived(chatRows(chats))
  const firstRun = $derived(loaded && !error && !items.length && !queueShown && !chatList.length && !archivedChats.length && !creating && !chatting)
  let chatUnread = $derived(unreadCount(chatList))
  // The two-column board: unfinished tasks are cards (search never hides
  // them), finished work, chats and the queue sit in the fold.
  const board2 = $derived(!!mainBoard?.enabled && loaded && !firstRun)
  const cards = $derived(activeCards(allTasks))
  const selected = $derived(pickSelected(cards, picked))
  const selectedRow = $derived(cards.find((r) => r.item.session_id === selected) ?? null)
  const stack = $derived(criticalStack(items))
  const foldCounts = $derived(foldLine(allTasks, chatList.length, queueCount(queue)))
  const foldShown = $derived((['done', 'earlier'] as BoardGroup[]).filter((g) => board[g].length > 0 && (g !== 'earlier' || term || showEarlier)))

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

  function startCleanup(item: FocusListItem, action: FocusCleanupAction) {
    cleanupNote = ''
    cleaning = { id: item.session_id, title: item.title || item.goal, action }
  }

  function cleanupDone(outcome: FocusCleanupOutcome) {
    const failed = failedCount(outcome.results)
    cleanupNote = failed > 0 ? $t.focusTaskCleanup.partly(failed) : ''
    cleaning = null
    void refresh()
  }

  async function restore(id: string) {
    cleanupNote = ''
    try {
      await focusUnarchive(id)
    } catch (err) {
      cleanupNote = $t.focusTaskCleanup.failed(err instanceof Error ? err.message : String(err))
    }
    await refresh()
  }
</script>

{#snippet taskActions(item: FocusListItem)}
  <span class="task-actions" role="group" aria-label={$t.focusTaskCleanup.actionsLabel}>
    {#if item.archived_at}
      <button type="button" class="btn btn-ghost btn-xs" onclick={() => void restore(item.session_id)} data-testid="focus-task-restore">{$t.focusTaskCleanup.restore}</button>
    {:else}
      <button type="button" class="btn btn-ghost btn-xs" onclick={() => startCleanup(item, 'archive')} data-testid="focus-task-archive">{$t.focusTaskCleanup.archive}</button>
    {/if}
    <button type="button" class="btn btn-ghost btn-xs danger" onclick={() => startCleanup(item, 'delete')} data-testid="focus-task-delete">{$t.focusTaskCleanup.delete}</button>
  </span>
{/snippet}

{#snippet overview()}
<div class="overview" class:observatory={!board2 && !creating && !chatting} class:editing={creating || chatting}>
  {#if items.length > 0}
    <p class="subtitle" data-testid="focus-board-summary">{$t.focus.home.summary(summary.running, summary.waiting, summary.done)}{#if queueShown && queue}{' · '}<span class="mono" data-testid="focus-queue-slots">{$t.focus.queue.slots(queue.running, queue.max_running)}</span>{/if}</p>
  {:else if !creating && !chatting}
    <p class="subtitle">{$t.focus.home.subtitle}</p>
  {/if}
  <div class="launch">
    {#if creating || chatting}
      <span class="current-mode"><ConsoleIcon name={creating ? 'task' : 'chat'} />
        {creating ? $t.focus.home.newTask : $t.focusChat.newChat}
      </span>
    {/if}
    {#if !creating}
      <button type="button" class="btn" class:btn-primary={!chatting} class:btn-ghost={chatting} aria-keyshortcuts="n" onclick={openNewTask} data-testid="focus-new-task-open"><ConsoleIcon name="plus" />{$t.focus.home.newTask}<kbd aria-hidden="true">N</kbd></button>
    {/if}
    {#if !chatting}
      <button type="button" class="btn" class:btn-secondary={!creating} class:btn-ghost={creating} aria-keyshortcuts="c" title={$t.focusChat.newChatTitle} onclick={openNewChat} data-testid="focus-new-chat-open"><ConsoleIcon name="chat" />{$t.focusChat.newChat}<kbd aria-hidden="true">C</kbd></button>
    {/if}
  </div>
</div>
{/snippet}

{#snippet vibeBanner()}
  {#if vibeHidden}
    <p class="banner notice" data-testid="focus-vibe-hidden">
      <span>{$t.focus.home.vibeHidden}</span>
      <button type="button" class="btn btn-ghost btn-sm" onclick={dismissVibe}>{$t.focus.home.vibeHiddenDismiss}</button>
    </p>
  {/if}
{/snippet}

{#snippet editors()}
  {#if chatOpen}
    <div hidden={!chatting}>
      <FocusNewChat active={chatting} {noModel} onCreated={openChat} onCancel={closeChat} />
    </div>
  {/if}

  {#if taskOpen}
    <div hidden={!creating}>
      {#key boardDraft?.requestId ?? ''}
        <FocusNewTask active={creating} {queue} {boardDraft} onCreated={open} onQueued={() => { closeTask(); void refresh() }} onCancel={closeTask} />
      {/key}
    </div>
  {/if}
{/snippet}

{#snippet criticalSection(list: FocusListItem[])}
  {#if list.length > 0}
    <section class="waiting" aria-label={$t.focus.critical.waiting(list.length)} data-testid="focus-waiting">
      <h3>{$t.focus.critical.waiting(list.length)}</h3>
      {#each list as item (item.session_id)}
        {#if item.critical}
          <FocusCritical
            critical={item.critical}
            busy={answering === item.session_id}
            error={answerError[item.session_id] ?? ''}
            onAnswer={(action, note) => void answer(item.session_id, action, note)}
            onOpen={() => open(item.session_id)}
          />
        {/if}
      {/each}
    </section>
  {/if}
{/snippet}

{#snippet searchBox()}
  <label class="search">
    <ConsoleIcon name="search" />
    <input type="search" aria-label={$t.focus.home.search} placeholder={$t.focus.home.searchHint}
      bind:value={query} onkeydown={e => { if (e.key === 'Escape') query = '' }} />
  </label>
{/snippet}

{#snippet boardCards()}
  {#if cards.length > 0}
    <ul class="cards" aria-label={$t.focus.home.title}>
      {#each cards as row (row.item.session_id)}
        {@const item = row.item}
        <li>
          <button type="button" class="card" class:waiting={row.group === 'waiting'} aria-pressed={item.session_id === selected}
            onclick={() => select(item.session_id)} data-testid="focus-task" data-session={item.session_id} data-group={row.group}>
            <span class="state" data-group={row.group} aria-hidden="true"></span>
            <span class="card-title" data-content>{cardTitle(item)}</span>
            <span class="card-facts">
              <span class="group-word" data-testid="focus-task-state">{$t.focus.home.groups[row.group]}</span>
              <span class="stage">{stageLabel({ template: item.template, stages: [{ id: item.current, label: item.current_label }] }, item.current, $t.focus)}</span>
              {#if item.engine}<span class="mono engine" data-testid="focus-task-engine">{item.engine}</span>{/if}
              {#if item.pr}<span class="mono pr" data-testid="focus-task-pr">{$t.focus.home.pr(item.pr.number)}</span>{/if}
              {#if item.slot === 'waiting_slot'}<span class="badge badge-default" data-testid="focus-task-waiting-slot">{$t.focus.queue.waitingSlot}</span>{/if}
              {#if item.critical}
                <span class="badge badge-warning" data-testid="focus-task-critical">{$t.focus.critical.label}</span>
              {:else if row.approvals > 0 || (row.group === 'waiting' && item.open_gate)}
                <span class="badge badge-warning">{$t.focus.home.gateOpen}</span>
              {:else if item.goal_mode}
                <span class="badge badge-accent" data-testid="focus-task-goal">{$t.focus.screen.goal}</span>
              {/if}
            </span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}
  <button type="button" class="fold" aria-expanded={foldOpen} title={foldOpen ? $t.focus.home.foldHide : undefined} onclick={toggleFold} data-testid="focus-fold">
    <span class="chevron" aria-hidden="true">{foldOpen ? '▾' : '▸'}</span>
    <span>{$t.focus.home.fold(foldCounts.done, foldCounts.chats, foldCounts.queue)}{$t.focus.home.foldEarlier(foldCounts.earlier)}</span>
    {#if chatUnread > 0}<span class="unread-count">{$t.focusChat.unread(chatUnread)}</span>{/if}
  </button>
  {#if foldOpen}
    <div class="fold-body" data-testid="focus-fold-body">
      {@render searchBox()}
      {#if term && !matches.length}
        <p class="empty" role="status" data-testid="focus-no-results">{$t.focus.home.noResults}</p>
      {:else if term && foldShown.length === 0}
        <!-- Search filters only the fold: what matched is still working. -->
        <p class="empty" role="status" data-testid="focus-fold-search-cards">{$t.focus.home.searchOnCards}</p>
      {/if}
      {@render groupList(foldShown)}
      {#if !term}{@render archivedGroup()}{/if}
    </div>
  {/if}
{/snippet}

{#snippet groupList(groups: BoardGroup[])}
  {#each groups as group (group)}
    {#if group === 'earlier'}{@render chatGroup()}{/if}
    {#if queueShown && queue && group === queueSlot(groups)}
      <FocusQueue {queue} onChanged={() => void refresh()} onStarted={open} />
    {/if}
    <section class="group" data-testid="focus-group-{group}">
      <h3>{$t.focus.home.groups[group]} <span class="count mono">{board[group].length}</span></h3>
      {#if group === 'facts'}<p class="hint">{$t.focus.home.factsHint}</p>{/if}
      <ul class="task-list">
        {#each board[group] as row (row.item.session_id)}
          {@const item = row.item}
          <li class="task-item">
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
            {@render taskActions(item)}
          </li>
        {/each}
      </ul>
    </section>
  {/each}
  {#if queueShown && queue && !queueSlot(groups)}
    <FocusQueue {queue} onChanged={() => void refresh()} onStarted={open} />
  {/if}
  {#if !groups.includes('earlier')}{@render chatGroup()}{/if}
  {#if !term && board.earlier.length > 0}
    <button type="button" class="btn btn-ghost btn-sm earlier-toggle" onclick={() => { showEarlier = !showEarlier }} data-testid="focus-show-earlier">
      {showEarlier ? $t.focus.home.hideEarlier : $t.focus.home.showEarlier(board.earlier.length)}
    </button>
  {/if}
{/snippet}

{#snippet archivedGroup()}
  {#if archivedTasks.length > 0}
    <button type="button" class="btn btn-ghost btn-sm earlier-toggle" onclick={() => { showArchivedTasks = !showArchivedTasks }} data-testid="focus-show-archived-tasks">
      {showArchivedTasks ? $t.focusTaskCleanup.hideArchived : $t.focusTaskCleanup.showArchived(archivedTasks.length)}
    </button>
    {#if showArchivedTasks}
      <section class="group" data-testid="focus-group-archived">
        <h3>{$t.focusTaskCleanup.archivedGroup} <span class="count mono">{archivedTasks.length}</span></h3>
        <ul class="task-list">
          {#each archivedTasks as item (item.session_id)}
            <li class="task-item">
              <button type="button" class="task-row archived" onclick={() => open(item.session_id)} data-testid="focus-archived-task" data-session={item.session_id}>
                <span class="task-main">
                  <span class="task-title" data-content>{item.title || item.goal}</span>
                </span>
              </button>
              {@render taskActions(item)}
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  {/if}
{/snippet}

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

<div class="focus-home" class:wide={board2} data-testid="focus-home">
  <FocusNav {onNavigate} compact={board2} />

  {#if !firstRun && loaded}{@render overview()}{/if}

  {#if board2 && mainBoard}
  {@render vibeBanner()}
  {#if error}
    <p class="banner error">{$t.focus.home.loadFailed(error)}</p>
  {/if}
  <div class="board2" class:alone={stack.length === 0 && !selectedRow} data-testid="focus-board2">
    <div class="left" data-testid="focus-board-left">
      <FocusMainInput layout="thread" collapsed={creating || chatting} chatChanged={boardChatChanged} between={boardCards} {items} {activity} folders={mainBoard.folders ?? []} chatId={mainBoard.chat_id ?? ""} onOpenTask={open} onOpenChat={openChat} onOpenDraft={openBoardDraft} />
      {@render editors()}
    </div>
    {#if stack.length > 0 || selectedRow}
      <aside class="right" data-testid="focus-board-right">
        {@render criticalSection(stack)}
        {#if selectedRow}
          <FocusBoardDetail row={selectedRow} onOpen={open} onCleanup={startCleanup} refreshKey={selectedRow.item.updated_at ?? ''} />
        {/if}
      </aside>
    {/if}
  </div>
  {#if cleanupNote}<p class="banner" data-testid="focus-task-cleanup-note">{cleanupNote}</p>{/if}
  {:else}
  {#if mainBoard?.enabled && loaded}
    <FocusMainInput {items} {activity} folders={mainBoard.folders ?? []} chatId={mainBoard.chat_id ?? ""} onOpenTask={open} onOpenChat={openChat} onOpenDraft={openBoardDraft} />
  {/if}

  {@render vibeBanner()}

  {@render editors()}

  {#if error}
    <p class="banner error">{$t.focus.home.loadFailed(error)}</p>
  {/if}

  {@render criticalSection(critical.map((r) => r.item))}

  {#if items.length}
    {@render searchBox()}
    {#if term && !matches.length}
      <p class="empty" role="status" data-testid="focus-no-results">{$t.focus.home.noResults}</p>
    {/if}
  {/if}

  {#if loaded && items.length === 0 && !error && !queueShown}
    {#if chatList.length === 0 && archivedChats.length === 0}
      {#if firstRun}
        <section class="first" data-testid="focus-first-run">
          <div class="welcome observatory">
            <h3>{$t.focus.home.first.title}</h3>
            <p>{$t.focus.home.subtitle}</p>
          </div>
          <div class="first-choices">
            {#each ['task', 'chat'] as kind}
              {@const task = kind === 'task'}
              <button type="button" class="first-choice" class:picked={task}
                data-testid={task ? 'focus-new-task-open' : 'focus-new-chat-open'}
                aria-keyshortcuts={task ? 'n' : 'c'} onclick={task ? openNewTask : openNewChat}>
                <span class="choice-icon"><ConsoleIcon name={task ? 'task' : 'chat'} size={24} /></span>
                <kbd aria-hidden="true">{task ? 'N' : 'C'}</kbd>
                <strong>{task ? $t.focus.home.first.taskTitle : $t.focus.home.first.chatTitle}</strong>
                <span class="description">{task ? $t.focus.home.first.taskBody : $t.focus.home.first.chatBody}</span>
                <span class="choice-link" data-testid={task ? 'focus-first-task' : 'focus-first-chat'}>
                  {task ? $t.focus.home.first.taskStart : $t.focus.home.first.chatStart}
                  <ConsoleIcon name="arrow" />
                </span>
              </button>
            {/each}
          </div>
          {#if ghLater && onConnectGitHub}
            <p class="first-line" data-testid="focus-first-gh">
              {$t.focus.home.first.ghLater}
              <button type="button" class="first-link" onclick={onConnectGitHub}>{$t.focus.home.first.ghConnect}</button>
            </p>
          {/if}
          <p class="first-line">
            <ConsoleIcon name="phone" />{$t.focus.home.first.phone}
            <button type="button" class="first-link" onclick={() => onNavigate('/console/focus/settings')}>{$t.focus.home.first.phoneLink}</button>
          </p>
        </section>
      {/if}
    {:else}
      <p class="empty">{$t.focus.home.empty}</p>
    {/if}
    {@render chatGroup()}
  {:else}
    {@render groupList(shown)}
  {/if}
  {#if !term}{@render archivedGroup()}{/if}
  {#if cleanupNote}<p class="banner" data-testid="focus-task-cleanup-note">{cleanupNote}</p>{/if}
  {/if}
</div>

{#if cleaning}
  <FocusTaskCleanup
    sessionId={cleaning.id}
    title={cleaning.title}
    action={cleaning.action}
    onClose={() => { cleaning = null }}
    onDone={cleanupDone}
  />
{/if}

<style>
  .focus-home {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    max-width: 880px;
    margin: 0 auto;
    padding: var(--space-6) var(--space-6) var(--space-10);
  }

  .focus-home.wide { max-width: 1240px; }
  .board2 {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(300px, 380px);
    gap: var(--space-5);
    align-items: start;
  }
  .board2.alone { grid-template-columns: minmax(0, 1fr); }
  .left, .right, .fold-body { display: flex; flex-direction: column; gap: var(--space-3); min-width: 0; }
  /* Sticky, but never taller than the window: with many critical stops
     the column scrolls on its own, so Open task stays reachable. */
  .right { position: sticky; top: var(--space-4); max-height: calc(100vh - 2 * var(--space-4)); overflow-y: auto; }
  .cards { display: flex; flex-direction: column; gap: 6px; margin: 0; padding: 0; list-style: none; }
  .card {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    width: 100%;
    padding: 9px 12px;
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .card:hover { background: var(--surface-elevated); border-color: var(--border-strong); }
  .card[aria-pressed="true"] { border-color: var(--primary); background: color-mix(in srgb, var(--primary) 7%, var(--surface)); }
  .card.waiting { border-color: color-mix(in srgb, var(--warning) 55%, var(--border-subtle)); }
  .state { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--text-tertiary); }
  .state[data-group="waiting"] { background: var(--warning); }
  .state[data-group="running"] { background: var(--primary); }
  .state[data-group="facts"] { background: var(--info, #6aa8ff); }
  .state[data-group="stopped"] { background: var(--error); }
  .card-title { flex: 1; min-width: 0; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .card-facts { display: inline-flex; align-items: center; gap: var(--space-2); flex: none; font-size: var(--text-xs); color: var(--text-secondary); }
  .engine { color: var(--text-tertiary); }
  .group-word { color: var(--text-primary); }
  .fold {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    width: 100%;
    padding: 7px 12px;
    border: 1px dashed var(--border-subtle);
    border-radius: var(--radius-md);
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    font-size: var(--text-sm);
    text-align: left;
    cursor: pointer;
  }
  .fold:hover { color: var(--text-primary); border-color: var(--border-strong); }
  .chevron { width: 1em; }
  @media (max-width: 900px) {
    .board2 { grid-template-columns: minmax(0, 1fr); }
    .right { order: -1; position: static; }
    .card-facts .engine { display: none; }
  }

  .launch, .overview, .first-line, .choice-link {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
  .overview.editing { justify-content: space-between; }
  .search {
    position: relative;
    display: flex;
    align-items: center;
    color: var(--text-tertiary);
  }
  .search :global(svg) { position: absolute; left: 14px; pointer-events: none; }
  .search input { padding-left: 40px; font-size: var(--text-sm); }
  .editing .launch {
    order: -1;
    padding: 3px;
    border-radius: 12px;
    background: var(--surface-inset);
    border: 1px solid var(--border-subtle);
    gap: 3px;
  }
  .editing kbd { display: none; }
  .current-mode {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 8px 14px;
    font-size: var(--text-sm);
    font-weight: 600;
    color: var(--primary-text);
    background: var(--primary-muted);
    border-radius: var(--radius-md);
  }
  .editing [aria-keyshortcuts="n"] { order: -1; }
  .overview.observatory {
    flex-direction: column;
    align-items: flex-start;
    gap: 18px;
    padding: 26px;
  }
  .subtitle { font-size: var(--text-md); font-weight: 600; text-shadow: 0 1px 8px #090b19; }
  .editing .subtitle { color: var(--text-secondary); font-size: var(--text-sm); }
  kbd {
    font: 500 12px var(--font-mono);
    border: 1px solid color-mix(in srgb, currentColor 28%, transparent);
    padding: 2px 6px;
    border-radius: var(--radius-sm);
  }
  .group h3 { font-size: var(--text-base); margin-top: 6px; color: var(--text-primary); }
  .count { background: var(--surface-elevated); padding: 2px 7px; border-radius: 8px; margin-left: 4px; }

  section.waiting,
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
    background: var(--surface-elevated);
    border-color: var(--border-strong);
  }

  /* Archive/delete sit on the row's right edge, shown on hover or focus
     (always on touch screens). */
  .task-item { position: relative; }
  .task-actions {
    position: absolute;
    top: 6px;
    right: 8px;
    display: flex;
    gap: 2px;
    opacity: 0;
    transition: opacity 120ms ease;
  }
  .task-item:hover .task-actions,
  .task-item:focus-within .task-actions { opacity: 1; }
  @media (hover: none) { .task-actions { opacity: 1; position: static; justify-content: flex-end; } }
  .task-actions .btn {
    padding: 2px 8px;
    font-size: var(--text-xs);
    background: var(--surface-elevated);
  }
  .task-actions .danger { color: var(--error); }
  .task-row.archived { opacity: 0.75; }

  .task-row[data-group="running"] { border-color: color-mix(in srgb, var(--primary) 45%, var(--border-subtle)); }
  .task-row.waiting {
    border-color: color-mix(in srgb, var(--warning) 55%, var(--border-subtle));
    background: linear-gradient(100deg, var(--warning-muted), transparent 44%), var(--surface);
  }

  .task-row.waiting:hover { border-color: var(--warning); }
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
  .welcome {
    padding: clamp(26px, 4vw, 44px);
    display: grid;
    align-content: center;
    min-height: 254px;
    gap: 12px;
  }
  .welcome h3 {
    font-size: clamp(30px, 3.2vw, 42px);
    letter-spacing: -0.045em;
    color: white;
    max-width: 12em;
    line-height: 1.14;
  }
  .welcome p { max-width: 28em; color: #e1e0f6; font-size: 15px; }
  .first-choices {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-4);
  }
  .first-choice {
    --tint: #8cd8fc;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    position: relative;
    gap: 10px;
    padding: 26px;
    border: 1px solid var(--border-default);
    border-radius: 18px;
    text-align: left;
    cursor: pointer;
    background: radial-gradient(ellipse at top left, color-mix(in srgb, var(--tint) 8%, transparent), transparent 75%), var(--surface);
    transition: border-color 180ms, box-shadow 180ms;
  }
  .first-choice.picked { --tint: var(--primary); }
  .first-choice:hover, .first-choice:focus-visible {
    border-color: var(--tint);
    box-shadow: 0 8px 30px #08091655;
  }
  .first-choice kbd { position: absolute; right: 24px; top: 25px; color: var(--text-tertiary); }
  .choice-icon {
    display: grid;
    place-items: center;
    width: 44px;
    height: 44px;
    border-radius: 14px;
    color: var(--tint);
    background: color-mix(in srgb, var(--tint) 13%, transparent);
    margin-bottom: 6px;
  }
  .first-choice strong { font-size: 21px; letter-spacing: -0.025em; line-height: 1.2; }
  .description { color: var(--text-secondary); word-break: keep-all; line-height: 1.65; }
  .choice-link { margin-top: auto; padding-top: 12px; color: var(--tint); font-weight: 600; }
  .first-line {
    justify-content: center;
    color: var(--text-secondary);
    font-size: var(--text-sm);
    padding-top: 10px;
  }
  @media (max-width: 700px) {
    .focus-home { padding: 6px 0 20px; gap: 12px; }
    .welcome { padding: 22px; min-height: 200px; }
    .welcome h3, .welcome p { max-width: 75%; text-shadow: 0 1px 6px #080b21; }
    .first-choice { padding: 18px; gap: 7px; }
    .choice-link { padding-top: 4px; }
    .search {
    position: relative;
    display: flex;
    align-items: center;
    color: var(--text-tertiary);
  }
  .search :global(svg) { position: absolute; left: 14px; pointer-events: none; }
  .search input { padding-left: 40px; font-size: var(--text-sm); }
  .editing .launch {
    order: -1;
    padding: 3px;
    border-radius: 12px;
    background: var(--surface-inset);
    border: 1px solid var(--border-subtle);
    gap: 3px;
  }
  .editing kbd { display: none; }
  .current-mode {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 8px 14px;
    font-size: var(--text-sm);
    font-weight: 600;
    color: var(--primary-text);
    background: var(--primary-muted);
    border-radius: var(--radius-md);
  }
  .editing [aria-keyshortcuts="n"] { order: -1; }
  .overview.observatory { padding: 18px; }
    kbd { display: none; }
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
    .task-row { flex-wrap: wrap; gap: 8px; }
    .task-main { flex-basis: 80%; }
    .task-facts { justify-content: flex-start; max-width: 100%; overflow-wrap: anywhere; }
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
