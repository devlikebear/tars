<script lang="ts">
  // The focus pipeline screen (ADR §3): header, stepper, one card at a time,
  // the stage instruction input, and one progress line while a turn runs.
  // Everything else of the workbench — dock, tool cards, sidebar, status
  // details — stays in Advanced ("View in Advanced").
  import { onDestroy, untrack } from 'svelte'
  import { t } from '../../i18n'
  import * as api from '../../lib/api'
  import { limitWait } from '../../lib/focusCritical'
  import { findingEntry, pipelinePhase, promoteDraft, stageLabel, stepperItems, triageProgress, verifyWaitLine, type QAEntry } from '../../lib/focus'
  import { hasBots, messageRecipient, selfReviewStages, workingBot } from '../../lib/focusBots'
  import { finishedText, finishOutcome, ghUnavailable, prStageChip, type PRStageChip } from '../../lib/focusPR'
  import { shortCwdLabel } from '../../lib/sessionLabels'
  import { FocusStore, type FocusStoreApi } from '../../lib/stores/focusStore.svelte'
  import { focusViewedSession } from '../../lib/stores/focusViewedSession.svelte'
  import type { PipelineChanges } from '../../lib/mobile/desktopEvents'
  import type { FocusCard, FocusGateAction, FocusInstructWhen, FocusPlan, FocusPRDraft, FocusStageId } from '../../lib/types'
  import FocusAddFinding from './FocusAddFinding.svelte'
  import FocusCritical from './FocusCritical.svelte'
  import FocusDeck from './FocusDeck.svelte'
  import FocusDecided from './FocusDecided.svelte'
  import FocusEnginePanel from './FocusEnginePanel.svelte'
  import { limitNoteText, messageEngine } from '../../lib/focusEngine'
  import FocusGoalDismissed from './FocusGoalDismissed.svelte'
  import FocusGraph from './FocusGraph.svelte'
  import FocusStepper from './FocusStepper.svelte'
  import FocusMemoryUsed from './FocusMemoryUsed.svelte'
  import { memoryUsedCount } from '../../lib/focusMemory'
  import { consoleMode } from '../../lib/stores/consoleMode.svelte'
  import { focusChatsAPI } from '../../lib/api/focusChats'
  import FocusTaskCleanup from './FocusTaskCleanup.svelte'
  import { focusUnarchive } from '../../lib/api'
  import type { FocusCleanupAction } from '../../lib/types'

  interface Props {
    sessionId: string
    onNavigate: (path: string) => void
    // The mobile app's API for the desktop that owns the pipeline
    // (lib/mobile/focusRemote.ts); this console's own server when absent.
    remoteApi?: FocusStoreApi
    // The mobile app: no workbench to open, and goal mode can only be
    // turned off (turning it on needs the desk's admin token).
    remote?: boolean
    // The mobile app: the desktop's focus event stream for this pipeline.
    // A change reads at once; while the stream is open the timer reads
    // only every pollLiveEvery-th tick.
    changes?: PipelineChanges
    // Reads the focus chat a task was made from, on the desk that holds it
    // (the phone passes its desk's call); without it the desk's own.
    readChat?: (id: string) => Promise<unknown>
  }

  let { sessionId, onNavigate, remoteApi, remote = false, changes, readChat }: Props = $props()

  // One API for the screen's life: the mobile app remounts the screen
  // ({#key}) to open another pipeline or desktop.
  // svelte-ignore state_referenced_locally
  const store = new FocusStore(remoteApi ?? {
    getPipeline: api.getFocusPipeline,
    getSession: api.getSession,
    // The Q&A transcript is read through the pipeline, as on a phone.
    getHistory: (id: string) => (id === sessionId ? api.getSessionHistory(id) : api.getFocusQAHistory(sessionId)),
    getBotHistory: api.getFocusBotHistory,
    listCheckpoints: api.listCheckpoints,
    getCheckpointDiff: api.getCheckpointDiff,
    streamChat: api.streamChat,
    attachChatStream: api.attachChatStream,
    gate: api.focusGate,
    card: api.focusCard,
    advance: api.focusAdvance,
    addFinding: api.focusAddFinding,
    stop: api.focusStop,
    resume: api.focusResume,
    cleanup: api.focusCleanup,
    goal: api.setFocusGoal,
    critical: api.focusCritical,
    instruct: api.focusInstruct,
    reopen: api.focusReopen,
    ask: api.askFocusQuestion,
    activity: api.getChatActivity,
    memory: api.getFocusPipelineMemory,
  }, typeof localStorage === 'undefined' ? null : localStorage)

  // A turn started elsewhere (another tab, Advanced) is picked up within a
  // few seconds, and a prompt that waited for one goes out after it. With
  // the event stream open (the mobile app), the stream says so at once and
  // the timer is only a fallback: every 15 seconds instead of 3, and back
  // to 3 the moment the stream drops.
  const pollMs = 3000
  const pollLiveEvery = 5
  let pollTicks = 0
  const pollTimer = setInterval(() => {
    pollTicks++
    if (changes?.live() && pollTicks % pollLiveEvery !== 0) return
    void store.poll()
  }, pollMs)
  // svelte-ignore state_referenced_locally
  const stopChanges = changes?.listen(() => void store.poll())

  $effect(() => {
    const id = sessionId
    untrack(() => void store.load(id))
  })

  // CASE's "already on screen" exclusion (tars#1247): this pipeline's own
  // session, plus its hidden Q&A session once the drawer has one, so
  // neither pollutes the bubble while this screen already shows them.
  $effect(() => {
    focusViewedSession.set(sessionId, store.pipeline?.qa_session_id ?? null)
  })

  onDestroy(() => {
    clearInterval(pollTimer)
    stopChanges?.()
    store.dispose()
    focusViewedSession.clear()
  })

  let instruction = $state('')
  let instructionBox = $state<HTMLTextAreaElement | null>(null)
  let menuOpen = $state(false)
  // The engine of this task only (focus v3): on this desk, for a task the
  // server lets change engines (no bots, no chosen tier).
  let engineOpen = $state(false)
  // The pipeline graph under the stage bar (ADR §9 P5).
  let showGraph = $state(false)

  let pipeline = $derived(store.pipeline)
  // W6: a task made from a focus chat links back to it — on this desk only;
  // a chat deleted since reads grey, without a link.
  let fromChat = $derived(pipeline?.from_chat ?? '')
  let fromChatState = $state<'unknown' | 'link' | 'deleted'>('unknown')
  $effect(() => {
    const id = fromChat
    fromChatState = 'unknown'
    // The phone reads the chat on its own desk (readChat); the desk here.
    const read = readChat ?? (remote ? null : (chat: string) => focusChatsAPI(null).get(chat))
    if (!id || !read) return
    let live = true
    read(id)
      .then(() => { if (live) fromChatState = 'link' })
      .catch((err) => { if (live && err instanceof api.APIRequestError && err.status === 404) fromChatState = 'deleted' })
    return () => { live = false }
  })
  let phase = $derived(pipeline ? pipelinePhase(pipeline) : 'active')
  let steps = $derived(pipeline ? stepperItems(pipeline, $t.focus.stages, $t.focus.templates, $t.focus.bots) : [])
  // A pipeline with bots: who works now, who a message goes to, and the
  // reviewing stages whose bot fixes its own work.
  let working = $derived(pipeline ? workingBot(pipeline) : null)
  let recipient = $derived(pipeline && hasBots(pipeline) ? messageRecipient(pipeline) : undefined)
  // After a handoff a typed message goes to the engine working now, never
  // to the one the task left (the server routes it the same way).
  let messageTo = $derived(pipeline && !hasBots(pipeline) ? messageEngine(pipeline) : '')
  let selfReview = $derived(pipeline ? selfReviewStages(pipeline).map((id) => stageLabel(pipeline!, id, $t.focus)) : [])
  // Goal mode: on, or how it ended when that left the pipeline unfinished.
  let goal = $derived(pipeline?.goal_mode ?? null)
  let goalOn = $derived(!!goal?.enabled)
  let goalEnded = $derived.by(() => {
    const reason = goal && !goal.enabled && phase !== 'finished' ? goal.end_reason : undefined
    return reason === 'exhausted' || reason === 'pr_closed' || reason === 'e2e_failed' || reason === 'usage_limit' || reason === 'bot_unavailable' || reason === 'bot_session_missing' || reason === 'repeated_question' || reason === 'no_progress' || reason === 'cancelled' ? $t.focus.screen.goalEnded[reason] : ''
  })
  // Held at a critical stop, or waiting out a usage limit by itself.
  let critical = $derived(goalOn && goal?.held ? (pipeline?.critical ?? null) : null)
  let resumeAt = $derived(limitWait(goal))
  let viewing = $derived(store.stage)
  let openGate = $derived(pipeline?.open_gate ?? '')
  // The PR stages (P4): CI chips on the stepper, gh unavailable → pass by
  // hand, what the pipeline waits for, and how a finished one ended.
  let prChips = $derived.by(() => {
    const chips: Partial<Record<FocusStageId, PRStageChip>> = {}
    if (!pipeline) return chips
    for (const stage of ['pr', 'pr_review', 'merge'] as FocusStageId[]) {
      const chip = prStageChip(pipeline, stage)
      if (chip) chips[stage] = chip
    }
    return chips
  })
  let ghError = $derived(pipeline ? ghUnavailable(pipeline) : null)
  let outcome = $derived(pipeline ? finishOutcome(pipeline) : null)
  let prWait = $derived(pipeline && phase === 'active' && !pipeline.open_gate ? pipeline.pr_wait ?? '' : '')
  // The developer's own finding (#1196): offered where a round takes it,
  // on the current stage's deck only.
  let addFindingTo = $derived(pipeline && viewing === pipeline.current ? findingEntry(pipeline) : null)
  let canMarkDone = $derived(!!pipeline && phase === 'active' && !openGate && pipeline.current !== 'plan' && !store.running && !store.busy)
  let worktree = $derived(store.session?.worktree ?? null)
  let cwd = $derived(store.session?.worktree?.source_dir || store.session?.current_dir || '')
  let baseDirs = $derived([store.session?.worktree?.path, store.session?.current_dir].filter((d): d is string => !!d))
  // A verification waiting its turn on this machine says so, whether or
  // not a turn feed is open yet (the wait comes before the feed).
  let verifyWait = $derived(verifyWaitLine(pipeline?.verify_waiting, $t.focus.progress))
  let progress = $derived(
    verifyWait ||
      (store.running ? store.progress(pipeline?.current, $t.focus.progress, pipeline?.template ? stageLabel(pipeline, pipeline.current, $t.focus) : undefined) : ''),
  )
  let noticeText = $derived(store.notice === 'stale' ? $t.focus.screen.stale : store.notice ? $t.focus.screen.warning(store.notice) : '')

  function selectStage(stage: FocusStageId) {
    store.showStage(stage)
  }

  function onGate(gate: string, action: FocusGateAction, note?: string, edits?: FocusPlan, pr?: FocusPRDraft) {
    void store.gate(gate, action, note, edits, pr)
  }

  function onDecide(card: FocusCard, decision: string) {
    void store.markCard(card.id, 'decided', decision)
  }

  // Promote to instruction (ADR §8): the answer becomes a draft in the stage
  // input; the developer edits it and sends it.
  function promote(card: FocusCard, entry: QAEntry) {
    const draft = promoteDraft(card.title, entry, $t.focus.qa)
    instruction = instruction.trim() ? `${instruction.trimEnd()}\n\n${draft}` : draft
    requestAnimationFrame(() => {
      instructionBox?.focus()
      instructionBox?.setSelectionRange(instruction.length, instruction.length)
    })
  }

  // While a turn runs, a note goes to the pipeline (POST …/instruct) instead
  // of the chat queue: after this turn, or now by stopping the turn. Goal
  // mode stays on either way.
  const midTurn = $derived(store.running && store.canInstruct)
  const queuedNotes = $derived(store.pipeline?.queued_notes ?? [])

  async function sendInstruction(when: FocusInstructWhen = 'after_turn') {
    const text = instruction.trim()
    if (!text) return
    if (store.running) {
      if (!store.canInstruct) return
      if (await store.instruct(text, when)) instruction = ''
      return
    }
    instruction = ''
    await store.send(text)
  }

  function onInstructionKeydown(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault()
      void sendInstruction()
    }
  }

  async function toggleGoal() {
    if (!goalOn && !confirm($t.focus.screen.goalConfirm)) return
    await store.setGoal(!goalOn)
  }

  // The cleanup choice dialog (tars dogfooding #4): 'stop' stops the
  // pipeline first, then cleans up when the choice is keep/discard; 'clean'
  // only cleans up an already stopped or finished pipeline. null is closed.
  let cleanupPrompt = $state<'stop' | 'clean' | null>(null)
  // Once a pipeline stopped or finished, its worktree stays until cleaned
  // up by hand: offer the button only while one is actually left.
  let worktreeToCleanUp = $derived(!!worktree && !pipeline?.worktree_end && (phase === 'stopped' || phase === 'finished'))

  function stop() {
    menuOpen = false
    if (!worktree) {
      if (confirm($t.focus.screen.stopConfirm)) void store.stop()
      return
    }
    cleanupPrompt = 'stop'
  }

  function openCleanup() {
    cleanupPrompt = 'clean'
  }

  function cancelCleanup() {
    cleanupPrompt = null
  }

  // Failures land on the store's own actionError banner, same as every
  // other action on this screen.
  async function confirmCleanup(action: 'keep' | 'discard') {
    const mode = cleanupPrompt
    cleanupPrompt = null
    if (mode === 'stop' && !(await store.stop())) return
    await store.cleanup(action)
  }

  // Archive or delete the task with what it left (FocusTaskCleanup); the
  // desk console only — a phone neither archives nor deletes.
  let cleaning = $state<FocusCleanupAction | null>(null)
  let archived = $derived(!!pipeline?.archived_at)

  function startCleanup(action: FocusCleanupAction) {
    menuOpen = false
    cleaning = action
  }

  async function restoreTask() {
    menuOpen = false
    try {
      await focusUnarchive(sessionId)
    } finally {
      await store.load(sessionId)
    }
  }

  $effect(() => {
    if (!menuOpen) return
    const close = () => { menuOpen = false }
    const timer = setTimeout(() => document.addEventListener('click', close), 0)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('click', close)
    }
  })
</script>

<div class="focus-screen" data-testid="focus-pipeline">
  <header class="focus-header">
    <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console/focus')}>← {$t.focus.screen.back}</button>
    <div class="focus-title">
      <h2 data-content>{store.session?.title || pipeline?.goal || sessionId}</h2>
      {#if fromChat}
        {#if fromChatState === 'link'}
          <button type="button" class="badge badge-accent from-chat" onclick={() => onNavigate(`/console/focus/chat/${encodeURIComponent(fromChat)}`)} data-testid="focus-from-chat">{$t.focusChat.task.startedFromChat}</button>
        {:else if fromChatState === 'deleted'}
          <span class="badge badge-default from-chat deleted" data-testid="focus-from-chat-deleted">{$t.focusChat.task.chatDeleted}</span>
        {/if}
      {/if}
      {#if pipeline?.e2e_window === 'regular'}
        <span class="badge badge-warning" title={$t.focus.screen.regularWindowTitle} data-testid="focus-regular-window">{$t.focus.screen.regularWindow}</span>
      {/if}
      {#if cwd || worktree}
        <span class="where">
          <!-- One line; a long path loses its start (rtl ellipsis), the full
               path is in the title. <bdi> keeps the path itself left-to-right. -->
          {#if cwd}<span class="mono cwd" title={cwd} data-testid="focus-cwd" data-content><bdi>{shortCwdLabel(cwd)}</bdi></span>{/if}
          {#if worktree}
            <!-- An isolated pipeline works on its own branch, not the checkout above. -->
            <span class="badge badge-accent mono worktree-chip" title={worktree.path} data-testid="focus-worktree-chip"><span aria-hidden="true">⑂</span> <span data-content>{worktree.branch}</span></span>
          {/if}
        </span>
      {/if}
    </div>
    <div class="focus-header-actions">
      {#if !remote && consoleMode.expert}
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          title={$t.focus.screen.viewAdvancedTitle}
          data-testid="focus-view-advanced"
          onclick={() => onNavigate(`/console/chat/${encodeURIComponent(sessionId)}`)}
        >{$t.focus.screen.viewAdvanced}</button>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate('/console')} data-testid="focus-open-board">{$t.focus.home.advanced}</button>
      {/if}
      {#if pipeline && goal && (phase === 'active' || goalOn) && (!remote || goalOn)}
        <button
          type="button"
          class="btn btn-sm {goalOn ? 'btn-primary' : 'btn-ghost'}"
          aria-pressed={goalOn}
          title={goalOn ? $t.focus.screen.goalOnTitle(goal.pushes, goal.max_pushes) : $t.focus.screen.goalOffTitle}
          disabled={store.busy}
          onclick={() => void toggleGoal()}
          data-testid="focus-goal-toggle"
        ><span aria-hidden="true">◎</span> {$t.focus.screen.goal}{#if goalOn && goal.pushes > 0} <span class="goal-count">{goal.pushes}/{goal.max_pushes}</span>{/if}</button>
      {:else if pipeline && phase === 'active' && !remote}
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          aria-pressed="false"
          title={$t.focus.screen.goalOffTitle}
          disabled={store.busy}
          onclick={() => void toggleGoal()}
          data-testid="focus-goal-toggle"
        ><span aria-hidden="true">◎</span> {$t.focus.screen.goal}</button>
      {/if}
      {#if pipeline && phase === 'active' && !remote && !(pipeline.bots?.length) && !pipeline.exec_tier && !store.session?.tier_pin}
        <button
          type="button"
          class="btn btn-sm {engineOpen ? 'btn-secondary' : 'btn-ghost'}"
          aria-expanded={engineOpen}
          title={$t.focusEngine.buttonTitle}
          onclick={() => { engineOpen = !engineOpen }}
          data-testid="focus-engine-button"
        >{$t.focusEngine.button}{#if pipeline.engine_reservation?.state === 'reserved'} <span aria-hidden="true">→</span>{/if}</button>
      {/if}
      {#if pipeline && (phase === 'active' || !remote)}
        <div class="menu">
          <button type="button" class="btn btn-ghost btn-sm" aria-haspopup="menu" aria-expanded={menuOpen} aria-label={$t.focus.screen.more} title={$t.focus.screen.more} onclick={() => { menuOpen = !menuOpen }}>⋯</button>
          {#if menuOpen}
            <div class="menu-popover" role="menu">
              {#if phase === 'active'}
                <button type="button" role="menuitem" class="danger" disabled={store.busy} onclick={() => void stop()}>{$t.focus.screen.stop}</button>
              {/if}
              {#if !remote}
                {#if archived}
                  <button type="button" role="menuitem" disabled={store.busy} onclick={() => void restoreTask()} data-testid="focus-task-restore">{$t.focusTaskCleanup.restore}</button>
                {:else}
                  <button type="button" role="menuitem" disabled={store.busy} onclick={() => startCleanup('archive')} data-testid="focus-task-archive">{$t.focusTaskCleanup.archive}</button>
                {/if}
                <button type="button" role="menuitem" class="danger" disabled={store.busy} onclick={() => startCleanup('delete')} data-testid="focus-task-delete">{$t.focusTaskCleanup.delete}</button>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
      {#if worktreeToCleanUp}
        <button type="button" class="btn btn-secondary btn-sm" disabled={store.busy} title={$t.focus.screen.cleanupTitle} onclick={openCleanup} data-testid="focus-cleanup-button">{$t.focus.screen.cleanup}</button>
      {/if}
    </div>
  </header>

  {#if cleaning}
    <FocusTaskCleanup
      {sessionId}
      title={store.session?.title || pipeline?.goal || sessionId}
      action={cleaning}
      onClose={() => { cleaning = null }}
      onDone={() => { cleaning = null; onNavigate('/console/focus') }}
    />
  {/if}

  {#if cleanupPrompt}
    <div class="cleanup-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) cancelCleanup() }}>
      <div class="cleanup-modal" role="dialog" aria-modal="true" aria-label={$t.focus.screen.cleanupTitle} data-testid="focus-cleanup-dialog">
        <p>{cleanupPrompt === 'stop' ? $t.focus.screen.cleanupStopHint : $t.focus.screen.cleanupHint}</p>
        <div class="cleanup-actions">
          <button type="button" class="btn btn-secondary btn-sm" disabled={store.busy} onclick={() => void confirmCleanup('keep')} data-testid="focus-cleanup-keep">{$t.focus.screen.cleanupKeep}</button>
          <button type="button" class="btn btn-danger btn-sm" disabled={store.busy} onclick={() => void confirmCleanup('discard')} data-testid="focus-cleanup-discard">{$t.focus.screen.cleanupDiscard}</button>
          <button type="button" class="btn btn-ghost btn-sm" disabled={store.busy} onclick={cancelCleanup} data-testid="focus-cleanup-cancel">{$t.focus.screen.cleanupCancel}</button>
        </div>
      </div>
    </div>
  {/if}

  {#if engineOpen && pipeline && !remote}
    <FocusEnginePanel {sessionId} {pipeline} onChanged={() => void store.poll()} onClose={() => { engineOpen = false }} />
  {/if}

  {#if store.error === 'notFound'}
    <p class="banner">{$t.focus.screen.notFound}</p>
  {:else if store.error}
    <p class="banner error">{$t.focus.screen.loadFailed(store.error)}</p>
  {:else if pipeline}
    {#if goalEnded}<p class="banner" data-testid="focus-goal-ended">{goalEnded}</p>{/if}
    {#if critical}
      <FocusCritical
        {critical}
        busy={store.busy}
        onAnswer={remote && !remoteApi?.critical ? undefined : (action, note) => void store.answerCritical(action, note)}
      />
    {:else if resumeAt}
      <p class="banner" data-testid="focus-limit-wait">{$t.focus.critical.limitWait(resumeAt.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))}{#if limitNoteText(pipeline?.goal_mode?.limit_note, $t.focusEngine)}<br /><span data-testid="focus-limit-note">{limitNoteText(pipeline?.goal_mode?.limit_note, $t.focusEngine)}</span>{/if}</p>
    {/if}
    <div class="stage-bar">
      <FocusStepper items={steps} selected={viewing} onSelect={selectStage} chips={prChips} />
      <button
        type="button"
        class="btn btn-ghost btn-sm"
        aria-pressed={showGraph}
        title={$t.focus.graph.openTitle}
        onclick={() => { showGraph = !showGraph }}
        data-testid="focus-graph-toggle"
      >{showGraph ? $t.focus.graph.close : $t.focus.graph.open}</button>
      {#if canMarkDone && viewing === pipeline.current}
        <button type="button" class="btn btn-ghost btn-sm" title={$t.focus.screen.markDoneTitle} onclick={() => void store.advance()} data-testid="focus-mark-done">{$t.focus.screen.markDone}</button>
      {/if}
    </div>

    {#if showGraph}<FocusGraph {pipeline} />{/if}

    {#if viewing === 'plan' && memoryUsedCount(pipeline) > 0}
      <FocusMemoryUsed {sessionId} count={memoryUsedCount(pipeline)} load={remoteApi ? remoteApi.memory : api.getFocusPipelineMemory} />
    {/if}

    {#if store.viewStage && store.viewStage !== pipeline.current}
      <p class="history-line">
        <span class="label">{$t.focus.screen.history(stageLabel(pipeline, store.viewStage, $t.focus))}</span>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => store.showStage(null)}>{$t.focus.screen.backToCurrent}</button>
      </p>
    {/if}

    {#if phase === 'finished'}
      <p class="banner done" data-testid="focus-finished">{outcome ? finishedText(outcome, { ...$t.focus.pr, finished: $t.focus.screen.finished }) : $t.focus.screen.finished}</p>
    {:else if phase === 'stopped'}
      <div class="banner stopped-banner" data-testid="focus-stopped">
        <span>{$t.focus.screen.stopped}</span>
        <button type="button" class="btn btn-secondary btn-sm" title={$t.focus.screen.resumeTitle} disabled={store.busy || store.running} onclick={() => void store.resume()} data-testid="focus-resume">{$t.focus.screen.resume}</button>
      </div>
    {/if}
    {#if noticeText}<p class="banner">{noticeText}</p>{/if}
    {#if ghError}
      <div class="banner gh-banner" data-testid="focus-gh-unavailable">
        <span>{$t.focus.pr.ghUnavailable(ghError)}</span>
        <button type="button" class="btn btn-secondary btn-sm" disabled={!canMarkDone} onclick={() => void store.advance()} data-testid="focus-gh-pass">{$t.focus.pr.passByHand}</button>
      </div>
    {:else if prWait && !store.running}
      <p class="progress-line mono" role="status" data-testid="focus-pr-wait"><span class="pulse" aria-hidden="true"></span>{prWait === 'open' ? $t.focus.pr.waitOpen : prWait === 'fix' ? $t.focus.pr.waitFix : $t.focus.pr.waitMerge}</p>
    {/if}
    {#if store.actionError}<p class="banner error">{$t.focus.screen.actionFailed(store.actionError)}</p>{/if}

    {#if working}
      <p class="bot-line" data-testid="focus-working-bot">{$t.focus.bots.working(working)}</p>
    {/if}
    {#each selfReview as stage (stage)}
      <p class="bot-line" data-testid="focus-self-review">{$t.focus.bots.selfReview(stage)}</p>
    {/each}

    <!-- A running turn shows one line above the deck; the cards stay. -->
    {#if progress}
      <p class="progress-line mono" role="status" data-testid="focus-progress"><span class="pulse" aria-hidden="true"></span>{progress}</p>
      {#if store.nextPrompt}
        <!-- The turn the server sent for the pipeline: shown, not editable. -->
        <p class="next-line" data-testid="focus-next-prompt"><span class="label">{$t.focus.progress.next}</span> <span data-content>{store.nextPrompt}</span></p>
      {/if}
    {/if}

    <FocusDeck
      cards={store.deck}
      history={store.history}
      historyFor={(card) => store.historyFor(card)}
      turnFor={(card) => store.turnFor(card)}
      onFresh={() => void store.freshConversation()}
      {openGate}
      busy={store.busy}
      running={store.running}
      {baseDirs}
      {onGate}
      {onDecide}
      onSeen={(card) => void store.markSeen(card)}
      onAcknowledgeRest={(cards) => void store.acknowledgeRest(cards)}
      qaThread={(id) => store.qaThread(id)}
      qaAnswering={store.qaPending?.cardId ?? null}
      qaError={store.qaError}
      onAsk={(id, question) => store.ask(id, question)}
      onPromote={promote}
      onReopen={store.canReopen ? (card, note) => void store.reopen(card.id, note) : undefined}
      onNote={store.canInstruct ? (card, note) => void store.noteOnCard(card.id, note) : undefined}
      triage={triageProgress(pipeline)}
      {pipeline}
    />

    {#if pipeline}
      <FocusGoalDismissed
        {pipeline}
        busy={store.busy}
        onReopen={store.canReopen ? (card) => void store.reopen(card.id) : undefined}
      />
      <FocusDecided
        {pipeline}
        busy={store.busy}
        compact={remote}
        onReopen={store.canReopen ? (card, note) => void store.reopen(card.id, note) : undefined}
        onNote={store.canInstruct ? (card, note) => void store.noteOnCard(card.id, note) : undefined}
      />
    {/if}

    {#if addFindingTo}
      <FocusAddFinding kind={addFindingTo} busy={store.busy} onAdd={(finding) => store.addFinding(finding)} />
    {/if}

    <form class="instruction" onsubmit={(e) => { e.preventDefault(); void sendInstruction() }}>
      <label class="label" for="focus-instruction">{$t.focus.screen.instruction}</label>
      {#if recipient !== undefined}
        <p class="bot-line" data-testid="focus-recipient">{recipient ? $t.focus.bots.recipient(recipient) : $t.focus.bots.recipientNone}</p>
      {/if}
      {#if messageTo}
        <p class="bot-line" data-testid="focus-message-engine">{$t.focusEngine.messages(messageTo)}</p>
      {/if}
      <div class="instruction-row">
        <textarea
          id="focus-instruction"
          bind:this={instructionBox}
          rows="2"
          bind:value={instruction}
          placeholder={$t.focus.screen.instructionPlaceholder}
          onkeydown={onInstructionKeydown}
          disabled={store.running && !midTurn}
          data-testid="focus-instruction"
        ></textarea>
        {#if midTurn}
          <div class="instruction-actions">
            <button type="submit" class="btn btn-secondary" disabled={store.busy || !instruction.trim()} title={$t.focus.screen.sendAfterTurnTitle} data-testid="focus-instruct-after">{$t.focus.screen.sendAfterTurn}</button>
            <button type="button" class="btn btn-ghost" disabled={store.busy || !instruction.trim()} title={$t.focus.screen.stopAndSendTitle} onclick={() => void sendInstruction('now')} data-testid="focus-instruct-now">{$t.focus.screen.stopAndSend}</button>
          </div>
        {:else}
          <button type="submit" class="btn btn-secondary" disabled={store.running || !instruction.trim()}>{$t.focus.screen.send}</button>
        {/if}
      </div>
      {#if queuedNotes.length > 0}
        <div class="queued-notes" data-testid="focus-queued-notes">
          <p class="label">{$t.focus.screen.queuedNotes(queuedNotes.length)}</p>
          <ul>
            {#each queuedNotes as note (note.at + note.note)}
              <li>{note.note}{#if note.cut}<span class="cut">{$t.focus.screen.queuedCut}</span>{/if}</li>
            {/each}
          </ul>
        </div>
      {/if}
    </form>
  {/if}
</div>

<style>
  .focus-screen {
    box-sizing: border-box;
    width: 100%;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    max-width: 880px;
    margin: 0 auto;
    padding: var(--space-6) var(--space-6) var(--space-10);
  }

  /* At narrow widths the button group wraps below the title; the title and
     path shrink, the buttons and the branch chip never do. */
  .focus-header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
  }

  /* Retries used of the budget, on the goal toggle: the button's own colour. */
  .goal-count {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: inherit;
    opacity: 0.8;
  }

  .focus-header > .btn {
    flex: 0 0 auto;
  }

  .focus-title {
    flex: 1 1 240px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .from-chat {
    align-self: flex-start;
    border: none;
    cursor: pointer;
    font: inherit;
    font-size: var(--text-xs);
  }

  .from-chat.deleted {
    cursor: default;
    opacity: 0.7;
  }

  .focus-title h2 {
    margin: 0;
    font-size: var(--text-lg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .where {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
  }

  .worktree-chip {
    flex: 0 0 auto;
    white-space: nowrap;
    font-size: var(--text-xs);
  }

  .cwd {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    direction: rtl;
    text-align: left;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  /* Shrinks to the screen's width so its buttons wrap at phone width
     instead of running past the right edge. */
  .focus-header-actions {
    display: flex;
    flex: 0 1 auto;
    min-width: 0;
    max-width: 100%;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin-left: auto;
  }

  .menu {
    position: relative;
  }

  .menu-popover {
    position: absolute;
    right: 0;
    top: calc(100% + var(--space-1));
    z-index: 20;
    min-width: 180px;
    padding: var(--space-1);
    background: var(--surface-elevated);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
  }

  .menu-popover button {
    width: 100%;
    padding: var(--space-2);
    background: transparent;
    border: 0;
    border-radius: var(--radius-sm);
    color: var(--text-primary);
    text-align: left;
    font-size: var(--text-sm);
    cursor: pointer;
  }

  .menu-popover button:hover {
    background: var(--surface-hover);
  }

  .menu-popover .danger {
    color: var(--error);
  }

  .cleanup-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.7);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 1000;
    padding: var(--space-4);
  }

  .cleanup-modal {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    max-width: 480px;
    padding: var(--space-4);
    background: var(--surface-elevated);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }

  .cleanup-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .stage-bar {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    flex-wrap: wrap;
  }

  .history-line {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin: 0;
  }

  .banner {
    margin: 0;
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
    color: var(--text-secondary);
    font-size: var(--text-sm);
  }

  .banner.error {
    background: var(--error-muted);
    color: var(--error);
  }

  .gh-banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    background: var(--warning-muted);
    color: var(--text-primary);
  }

  .stopped-banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .banner.done {
    background: var(--primary-muted);
    color: var(--primary-text);
  }

  .progress-line {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }

  .next-line {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pulse {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--primary);
    animation: focus-pulse 1.2s ease-in-out infinite;
  }

  @keyframes focus-pulse {
    0%, 100% { opacity: 0.35; }
    50% { opacity: 1; }
  }

  @media (prefers-reduced-motion: reduce) {
    .pulse {
      animation: none;
    }
  }

  .bot-line {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }

  .instruction {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .instruction-actions {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .queued-notes ul {
    margin: var(--space-1) 0 0;
    padding-left: var(--space-4);
    color: var(--text-secondary);
    font-size: 0.875rem;
  }

  .queued-notes .cut {
    margin-left: var(--space-2);
    color: var(--text-tertiary);
    font-size: 0.75rem;
  }

  .instruction-row {
    display: flex;
    gap: var(--space-2);
    align-items: flex-end;
  }

  .instruction textarea {
    flex: 1;
    padding: var(--space-2) var(--space-3);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font-size: var(--text-base);
    resize: vertical;
  }

  .instruction textarea:focus {
    outline: none;
    border-color: var(--primary);
  }
</style>
