<script lang="ts">
  // Archive or delete a focus task with what it left (worktree, branches,
  // temporary files, artifacts). The server's plan lists every item, the
  // ones it keeps and why, and the warnings; the person may untick items
  // and must tick "stop first" for a task still working. Nothing here
  // decides what is safe to remove.
  import { onMount } from 'svelte'
  import { t } from '../../i18n'
  import { APIRequestError, focusCleanupAct, getFocusCleanupPlan } from '../../lib/api'
  import { canConfirm, failedCount, initialSelection, leaveOut, planFromConflict, selectable } from '../../lib/focusTaskCleanup'
  import type { FocusCleanupAction, FocusCleanupOutcome, FocusCleanupPlan } from '../../lib/types'

  interface Props {
    sessionId: string
    title: string
    action: FocusCleanupAction
    onClose: () => void
    onDone: (outcome: FocusCleanupOutcome) => void
  }

  let { sessionId, title, action, onClose, onDone }: Props = $props()

  let plan = $state<FocusCleanupPlan | null>(null)
  let selected = $state<Set<string>>(new Set())
  let force = $state(false)
  let busy = $state(false)
  let error = $state('')
  let changed = $state(false)

  function usePlan(next: FocusCleanupPlan) {
    plan = next
    selected = initialSelection(next)
  }

  onMount(async () => {
    try {
      usePlan((await getFocusCleanupPlan(sessionId, action)).plan)
    } catch (err) {
      error = $t.focusTaskCleanup.failed(err instanceof Error ? err.message : String(err))
    }
  })

  function toggle(id: string) {
    const next = new Set(selected)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    selected = next
  }

  async function confirm() {
    if (!plan || !canConfirm(plan, force)) return
    busy = true
    error = ''
    try {
      const outcome = await focusCleanupAct(sessionId, action, { token: plan.token, force, leave_out: leaveOut(plan, selected) })
      const failed = failedCount(outcome.results)
      if (failed > 0) {
        // The task itself was archived or deleted; say what stayed.
        error = $t.focusTaskCleanup.partly(failed)
      }
      onDone(outcome)
    } catch (err) {
      const fresh = err instanceof APIRequestError && err.status === 409 ? planFromConflict(err.payload) : null
      if (fresh) {
        changed = fresh.token !== plan.token
        force = false
        usePlan(fresh)
      } else {
        error = $t.focusTaskCleanup.failed(err instanceof Error ? err.message : String(err))
      }
    } finally {
      busy = false
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && !busy) onClose()
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="cleanup-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget && !busy) onClose() }}>
  <div class="cleanup-modal" role="dialog" aria-modal="true" aria-label={$t.focusTaskCleanup.title[action]} data-testid="focus-task-cleanup" data-action={action}>
    <h3>{$t.focusTaskCleanup.title[action]}</h3>
    <p class="task-name" data-content>{title}</p>
    <p class="intro">{$t.focusTaskCleanup.intro[action]}</p>

    {#if !plan && !error}
      <p class="muted">{$t.focusTaskCleanup.loading}</p>
    {/if}

    {#if plan}
      {#if changed}<p class="banner" data-testid="focus-task-cleanup-changed">{$t.focusTaskCleanup.changed}</p>{/if}
      {#if plan.warnings && plan.warnings.length > 0}
        <div class="warnings" data-testid="focus-task-cleanup-warnings">
          <strong>{$t.focusTaskCleanup.warnings}</strong>
          <ul>
            {#each plan.warnings as w (w.code + w.detail)}
              <li data-code={w.code} data-content>{w.detail}</li>
            {/each}
          </ul>
        </div>
      {/if}
      {#if plan.items.length === 0}
        <p class="muted">{$t.focusTaskCleanup.nothing}</p>
      {:else}
        <ul class="items">
          {#each plan.items as item (item.id)}
            <li class:kept={!selectable(item)} data-testid="focus-task-cleanup-item" data-kind={item.kind}>
              <label>
                <input
                  type="checkbox"
                  checked={selectable(item) && selected.has(item.id)}
                  disabled={!selectable(item) || busy}
                  onchange={() => toggle(item.id)}
                />
                <span class="kind">{$t.focusTaskCleanup.kinds[item.kind] ?? item.kind}</span>
                <span class="mono target" title={item.target} data-content>{item.target}</span>
              </label>
              {#if item.detail}<span class="detail">{item.detail}</span>{/if}
              {#if item.skip}<span class="detail skip">{$t.focusTaskCleanup.kept(item.skip)}</span>{/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if plan.needs_force}
        <label class="force">
          <input type="checkbox" bind:checked={force} disabled={busy} data-testid="focus-task-cleanup-force" />
          <span>{$t.focusTaskCleanup.force}</span>
        </label>
        <p class="muted small">{$t.focusTaskCleanup.forceHint}</p>
      {/if}
    {/if}

    {#if error}<p class="banner error" data-testid="focus-task-cleanup-error">{error}</p>{/if}

    <div class="cleanup-actions">
      <button
        type="button"
        class="btn btn-sm {action === 'delete' ? 'btn-danger' : 'btn-primary'}"
        disabled={busy || !canConfirm(plan, force)}
        onclick={() => void confirm()}
        data-testid="focus-task-cleanup-confirm"
      >{busy ? $t.focusTaskCleanup.working : $t.focusTaskCleanup.confirm[action]}</button>
      <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={onClose} data-testid="focus-task-cleanup-cancel">{$t.focusTaskCleanup.cancel}</button>
    </div>
  </div>
</div>

<style>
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
    width: min(560px, 100%);
    max-height: calc(100vh - 2 * var(--space-4));
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-5);
    background: var(--surface-elevated);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
  }
  h3 { margin: 0; font-size: var(--text-base); }
  .task-name { margin: 0; color: var(--text-secondary); font-size: var(--text-sm); overflow-wrap: anywhere; }
  .intro { margin: 0; font-size: var(--text-sm); }
  .muted { margin: 0; color: var(--text-tertiary); font-size: var(--text-sm); }
  .small { font-size: var(--text-xs); }
  .warnings {
    padding: var(--space-3);
    border: 1px solid color-mix(in srgb, var(--warning) 55%, var(--border-subtle));
    background: var(--warning-muted);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }
  .warnings ul { margin: var(--space-1) 0 0; padding-left: var(--space-4); }
  .items { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--space-2); }
  .items li { display: flex; flex-direction: column; gap: 2px; font-size: var(--text-sm); }
  .items li.kept { color: var(--text-tertiary); }
  .items label { display: flex; align-items: center; gap: var(--space-2); min-width: 0; }
  .kind { flex: none; }
  .target { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-secondary); }
  .detail { padding-left: 26px; color: var(--text-tertiary); font-size: var(--text-xs); }
  .force { display: flex; align-items: center; gap: var(--space-2); font-size: var(--text-sm); font-weight: 500; }
  .banner { margin: 0; font-size: var(--text-sm); }
  .banner.error { color: var(--error); }
  .cleanup-actions { display: flex; gap: var(--space-2); justify-content: flex-end; }
</style>
