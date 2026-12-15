<script lang="ts">
  // The two-column focus board's right column (docs/plans/focus-main/
  // phase-4b-board-layout.md): the selected task — its stage, engine, pull
  // request, what it waits on, its stages and the way in. It reads only the
  // selected pipeline; critical stops are answered in the stack above it.
  import { t } from '../../i18n'
  import { getFocusPipeline } from '../../lib/api'
  import { stageLabel, stepperItems } from '../../lib/focus'
  import { cardTitle } from '../../lib/focusBoardLayout'
  import type { BoardRow } from '../../lib/focusBoard'
  import type { FocusCleanupAction, FocusListItem, FocusPipeline } from '../../lib/types'
  import FocusStepper from './FocusStepper.svelte'
  import { popupMenu } from '../../lib/popupMenu'

  interface Props {
    row: BoardRow
    onOpen: (id: string) => void
    onCleanup: (item: FocusListItem, action: FocusCleanupAction) => void
    // Changes when the task does (its list item's updated_at), so the
    // stages are read again only then.
    refreshKey: string
  }

  let { row, onOpen, onCleanup, refreshKey }: Props = $props()

  const item = $derived(row.item)
  // The id alone: row is a new object on every board refresh, and the
  // effects below must not re-run (and close the menu) for that.
  const id = $derived(row.item.session_id)
  let pipeline = $state<FocusPipeline | null>(null)
  let menuOpen = $state(false)
  // The stages could not be read: say so, with a way to try again.
  let failed = $state(false)
  let retry = $state(0)

  $effect(() => {
    const want = id
    void refreshKey
    void retry
    let gone = false
    failed = false
    getFocusPipeline(want)
      .then((p) => { if (!gone && p.session_id === want) pipeline = p })
      .catch(() => { if (!gone) { pipeline = null; failed = true } })
    return () => { gone = true }
  })

  $effect(() => {
    // Another task: its own menu, its own stages.
    void id
    menuOpen = false
  })

  const shown = $derived(pipeline?.session_id === item.session_id ? pipeline : null)
  const steps = $derived(shown ? stepperItems(shown, $t.focus.stages, $t.focus.templates, $t.focus.bots) : [])
  const stage = $derived(stageLabel({ template: item.template, stages: [{ id: item.current, label: item.current_label }] }, item.current, $t.focus))
</script>

<section class="detail" aria-label={cardTitle(item)} data-testid="focus-board-detail" data-session={item.session_id}>
  <header>
    <h3 data-content>{cardTitle(item)}</h3>
    <div class="more" use:popupMenu={{ open: menuOpen, onClose: () => { menuOpen = false } }}>
      <button type="button" class="btn btn-ghost btn-xs" aria-haspopup="menu" aria-expanded={menuOpen} aria-label={$t.focus.home.detailMore} title={$t.focus.home.detailMore}
        onclick={() => { menuOpen = !menuOpen }} data-testid="focus-board-detail-more">⋯</button>
      {#if menuOpen}
        <div class="menu" role="menu">
          <button type="button" class="btn btn-ghost btn-sm" role="menuitem" onclick={() => { menuOpen = false; onCleanup(item, 'archive') }} data-testid="focus-task-archive">{$t.focusTaskCleanup.archive}</button>
          <button type="button" class="btn btn-ghost btn-sm danger" role="menuitem" onclick={() => { menuOpen = false; onCleanup(item, 'delete') }} data-testid="focus-task-delete">{$t.focusTaskCleanup.delete}</button>
        </div>
      {/if}
    </div>
  </header>

  <p class="facts">
    <span class="state" data-testid="focus-board-detail-state">{$t.focus.home.groups[row.group]}</span>
    <span class="badge badge-default">{stage}</span>
    {#if item.engine}<span class="mono engine" data-testid="focus-board-detail-engine">{item.engine}</span>{/if}
    {#if item.goal_mode && !item.critical}<span class="badge badge-accent">{$t.focus.screen.goal}</span>{/if}
    {#if item.pr}
      <a class="mono pr" href={item.pr.url} target="_blank" rel="noreferrer">{$t.focus.home.pr(item.pr.number)}</a>
      {#if item.pr.checks.passed + item.pr.checks.failed + item.pr.checks.pending > 0}
        <span class="mono" class:failed={item.pr.checks.failed > 0}>{$t.focus.home.checks(item.pr.checks.passed, item.pr.checks.failed, item.pr.checks.pending)}</span>
      {/if}
    {/if}
  </p>

  {#if row.approvals > 0}
    <p class="waits" data-testid="focus-board-detail-waits">{$t.focus.home.approvals(row.approvals)}</p>
  {:else if !item.critical && row.group === 'waiting' && item.open_gate}
    <p class="waits" data-testid="focus-board-detail-waits">{$t.focus.home.gateOpen}</p>
  {/if}

  {#if steps.length > 0}
    <div class="steps"><FocusStepper items={steps} selected={null} onSelect={() => onOpen(item.session_id)} /></div>
  {:else if failed}
    <p class="muted" data-testid="focus-board-detail-failed">
      {$t.focus.home.detailFailed}
      <button type="button" class="btn btn-ghost btn-xs" onclick={() => { retry += 1 }} data-testid="focus-board-detail-retry">{$t.focus.home.detailRetry}</button>
    </p>
  {:else if !shown}
    <p class="muted">{$t.focus.home.detailLoading}</p>
  {/if}

  <div class="actions">
    <button type="button" class="btn btn-primary btn-sm" onclick={() => onOpen(item.session_id)} data-testid="focus-board-detail-open">{$t.focus.home.detailOpen}</button>
  </div>
</section>

<style>
  .detail {
    display: grid;
    gap: var(--space-2, 8px);
    padding: 12px 14px;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md, 6px);
    background: var(--surface-elevated);
  }
  header { display: flex; align-items: flex-start; justify-content: space-between; gap: 8px; }
  h3 { margin: 0; font-size: var(--text-base); font-weight: 600; overflow-wrap: anywhere; }
  .facts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: 0; font-size: var(--text-sm); color: var(--text-secondary); }
  .state { color: var(--text-primary); }
  .engine { color: var(--text-secondary); }
  .pr { color: var(--text-secondary); }
  .failed { color: var(--error); }
  .waits { margin: 0; color: var(--warning); font-size: var(--text-sm); }
  .muted { margin: 0; color: var(--text-secondary); font-size: var(--text-sm); }
  .steps { overflow-x: auto; }
  .actions { display: flex; justify-content: flex-end; }
  .more { position: relative; }
  .menu {
    position: absolute;
    right: 0;
    top: calc(100% + 4px);
    z-index: 20;
    display: grid;
    min-width: 9rem;
    padding: 4px;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md, 6px);
    background: var(--surface-elevated);
  }
  .menu .btn { justify-content: flex-start; }
  .danger { color: var(--error); }
</style>
