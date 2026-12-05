<script lang="ts">
  // The board's queue (focus-first W1 ④): the tasks waiting for a running
  // slot, in the order they start, with the tasks that could not start.
  // The server decides what starts and when; this list only reorders,
  // starts one now (past the limit once) or takes one out.
  import { t } from '../../i18n'
  import { cancelFocusQueue, moveFocusQueue, startFocusQueue } from '../../lib/api'
  import { failedEntries, movedPosition, queuedEntries } from '../../lib/focusQueue'
  import type { FocusQueue } from '../../lib/types'

  interface Props {
    queue: FocusQueue
    onChanged: () => void
    onStarted: (sessionId: string) => void
  }

  let { queue, onChanged, onStarted }: Props = $props()

  let queued = $derived(queuedEntries(queue))
  let failed = $derived(failedEntries(queue))
  let busy = $state('')
  let error = $state('')

  async function act(id: string, run: () => Promise<unknown>) {
    busy = id
    error = ''
    try {
      await run()
    } catch (err) {
      error = $t.focus.queue.actionFailed(err instanceof Error ? err.message : String(err))
    } finally {
      busy = ''
      onChanged()
    }
  }

  function move(id: string, to: number | null) {
    if (to === null) return
    void act(id, () => moveFocusQueue(id, to))
  }

  function startNow(id: string) {
    void act(id, async () => {
      const started = await startFocusQueue(id)
      if (started.session_id) onStarted(started.session_id)
    })
  }

  function folderName(cwd: string): string {
    const parts = cwd.split(/[\\/]/).filter(Boolean)
    return parts[parts.length - 1] ?? cwd
  }
</script>

<section class="queue" data-testid="focus-queue">
  <h3>{$t.focus.queue.title} <span class="count mono">{queued.length}</span></h3>
  <p class="hint">{$t.focus.queue.hint}</p>
  {#if queue.resting_limit}<p class="hint warn" data-testid="focus-queue-limit">{$t.focus.queue.restingLimit}</p>{/if}
  {#if error}<p class="hint error" data-testid="focus-queue-error">{error}</p>{/if}
  <ol class="entries">
    {#each queued as entry (entry.id)}
      <li class="entry" data-testid="focus-queue-entry" data-id={entry.id}>
        <span class="pos mono">{$t.focus.queue.position(entry.position ?? 0)}</span>
        <span class="main">
          <span class="title" data-content>{entry.title || entry.goal}</span>
          <span class="where mono" data-content>{folderName(entry.cwd)}</span>
        </span>
        <span class="actions">
          <button type="button" class="btn btn-ghost btn-sm" aria-label={$t.focus.queue.up} title={$t.focus.queue.up} disabled={!!busy || movedPosition(entry, queued.length, 'up') === null} onclick={() => move(entry.id, movedPosition(entry, queued.length, 'up'))} data-testid="focus-queue-up">↑</button>
          <button type="button" class="btn btn-ghost btn-sm" aria-label={$t.focus.queue.down} title={$t.focus.queue.down} disabled={!!busy || movedPosition(entry, queued.length, 'down') === null} onclick={() => move(entry.id, movedPosition(entry, queued.length, 'down'))} data-testid="focus-queue-down">↓</button>
          <button type="button" class="btn btn-ghost btn-sm" disabled={!!busy} onclick={() => startNow(entry.id)} data-testid="focus-queue-start">{$t.focus.queue.startNow}</button>
          <button type="button" class="btn btn-ghost btn-sm" disabled={!!busy} onclick={() => void act(entry.id, () => cancelFocusQueue(entry.id))} data-testid="focus-queue-remove">{$t.focus.queue.remove}</button>
        </span>
      </li>
    {/each}
    {#each failed as entry (entry.id)}
      <li class="entry failed" data-testid="focus-queue-failed" data-id={entry.id}>
        <span class="pos mono">!</span>
        <span class="main">
          <span class="title" data-content>{entry.title || entry.goal}</span>
          <span class="where err">{$t.focus.queue.failed(entry.error ?? '')}</span>
        </span>
        <span class="actions">
          <button type="button" class="btn btn-ghost btn-sm" disabled={!!busy} onclick={() => startNow(entry.id)} data-testid="focus-queue-retry">{$t.focus.queue.retry}</button>
          <button type="button" class="btn btn-ghost btn-sm" disabled={!!busy} onclick={() => void act(entry.id, () => cancelFocusQueue(entry.id))} data-testid="focus-queue-remove">{$t.focus.queue.remove}</button>
        </span>
      </li>
    {/each}
  </ol>
</section>

<style>
  .queue {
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

  .hint.warn {
    color: var(--warning);
  }

  .hint.error {
    color: var(--error);
  }

  .entries {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .entry {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-2) var(--space-4);
    background: var(--surface);
    border: 1px dashed var(--border-default);
    border-radius: var(--radius-lg);
  }

  .entry.failed {
    border-color: var(--error);
  }

  .pos {
    min-width: 1.5em;
    color: var(--text-tertiary);
    font-size: var(--text-sm);
  }

  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .title {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .where {
    font-size: var(--text-xs);
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .where.err {
    color: var(--error);
  }

  .actions {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }
</style>
