<script lang="ts">
  // "What TARS decided" (focus-first phase 1b, W3): every decision goal
  // mode made on this task, newest first, with the fixed rule it applied.
  // A row can be taken back or noted here as on its card; the server says
  // per card whether it can be taken back (pipeline.reopen). A narrow
  // screen (the phone) shows the newest three until asked for all.
  import { t } from '../../i18n'
  import { decidedByTARS, visibleDecided, DECIDED_PREVIEW, type DecidedRow } from '../../lib/focusDecided'
  import type { FocusCard, FocusPipeline } from '../../lib/types'

  type Props = {
    pipeline: FocusPipeline
    busy?: boolean
    compact?: boolean
    onReopen?: (card: FocusCard, note?: string) => void
    onNote?: (card: FocusCard, note: string) => void
  }

  let { pipeline, busy = false, compact = false, onReopen, onNote }: Props = $props()

  let rows = $derived(decidedByTARS(pipeline.cards))
  let showAll = $state(false)
  let shown = $derived(compact ? visibleDecided(rows, showAll) : rows)

  let writing = $state<{ id: string; kind: 'note' | 'answer' } | null>(null)
  let text = $state('')

  function time(at: string): string {
    const d = new Date(at)
    return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  }

  function decisionLabel(decision: string | undefined): string {
    switch (decision) {
      case 'approve':
        return $t.focus.gate.approve
      case 'retry':
        return $t.focus.gate.retry
      case 'fix':
        return $t.focus.finding.fix
      case 'dismiss':
        return $t.focus.finding.dismiss
      default:
        return decision ?? ''
    }
  }

  function takeBack(row: DecidedRow) {
    if (!onReopen) return
    if (row.card.kind === 'decision') {
      writing = { id: row.card.id, kind: 'answer' }
      return
    }
    if (row.card.kind === 'gate' && !confirm($t.focus.card.reopenPlanConfirm)) return
    onReopen(row.card)
  }

  function send(card: FocusCard) {
    const note = text.trim()
    if (!note || !writing) return
    if (writing.kind === 'answer') onReopen?.(card, note)
    else onNote?.(card, note)
    text = ''
    writing = null
  }
</script>

{#if rows.length > 0}
  <section class="decided" data-testid="focus-decided">
    <header class="decided-head">
      <h3 class="label">{$t.focus.decided.title(rows.length)}</h3>
      {#if compact && rows.length > DECIDED_PREVIEW}
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => { showAll = !showAll }} data-testid="focus-decided-all">{showAll ? $t.focus.decided.showLess : $t.focus.decided.showAll(rows.length)}</button>
      {/if}
    </header>
    <ul>
      {#each shown as row (row.card.id)}
        {@const reason = pipeline.reopen?.[row.card.id]}
        <li class:reversed={row.reversed} data-testid="focus-decided-row" data-card-id={row.card.id} data-rule={row.rule}>
          <div class="row-main">
            <span class="mono time">{time(row.at)}</span>
            <span class="what" data-content>{row.card.title}</span>
            <span class="decision">{decisionLabel(row.card.decision)}</span>
            {#if row.reversed}<span class="badge badge-default" data-testid="focus-decided-reversed">{$t.focus.decided.reversed}</span>{/if}
          </div>
          {#if row.rule}<p class="rule">{$t.focus.decided.rule[row.rule]}</p>{/if}
          {#if !row.reversed && (onReopen || onNote)}
            <div class="actions">
              {#if onReopen && reason === ''}
                <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => takeBack(row)} data-testid="focus-decided-reopen">{row.card.kind === 'decision' ? $t.focus.card.answerYourself : $t.focus.card.takeBack}</button>
              {:else if onReopen && reason}
                <span class="reason">{$t.focus.card.reopenReason[reason] ?? ''}</span>
              {/if}
              {#if onNote}
                <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => { writing = { id: row.card.id, kind: 'note' } }} data-testid="focus-decided-note">{$t.focus.card.addNote}</button>
              {/if}
            </div>
            {#if writing?.id === row.card.id}
              <form class="note-form" onsubmit={(e) => { e.preventDefault(); send(row.card) }}>
                <textarea rows="2" bind:value={text} placeholder={writing.kind === 'answer' ? $t.focus.card.answerPlaceholder : $t.focus.card.notePlaceholder} data-testid="focus-decided-note-input"></textarea>
                <div class="actions">
                  <button type="submit" class="btn btn-secondary btn-sm" disabled={busy || !text.trim()} data-testid="focus-decided-note-send">{$t.focus.screen.send}</button>
                  <button type="button" class="btn btn-ghost btn-sm" onclick={() => { writing = null; text = '' }}>{$t.focus.card.cancelNote}</button>
                </div>
              </form>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .decided {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background: var(--surface);
  }
  .decided-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  li {
    min-width: 0;
    overflow-wrap: anywhere;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }
  li.reversed .what,
  li.reversed .decision {
    color: var(--text-tertiary);
  }
  .row-main {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
  }
  .time {
    color: var(--text-tertiary);
  }
  .decision {
    color: var(--text-secondary);
  }
  .rule,
  .reason {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-tertiary);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }
  .note-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
</style>
