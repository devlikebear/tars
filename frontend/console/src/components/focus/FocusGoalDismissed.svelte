<script lang="ts">
  // "Dismissed by goal mode": every finding goal mode itself dismissed and
  // nobody took back, so a finding labelled low never disappears silently.
  // Goal mode dismisses a low finding only in the review's last allowed fix
  // round (focuspipeline.NextGoalStep). Each row can be taken back here
  // when the server says it can (pipeline.reopen); otherwise the developer
  // can still raise it again as their own finding.
  import { t } from '../../i18n'
  import { goalDismissedFindings } from '../../lib/focusDecided'
  import type { FocusCard, FocusFinding, FocusPipeline } from '../../lib/types'

  type Props = {
    pipeline: FocusPipeline
    busy?: boolean
    onReopen?: (card: FocusCard) => void
  }

  let { pipeline, busy = false, onReopen }: Props = $props()

  let cards = $derived(goalDismissedFindings(pipeline.cards))
</script>

{#if cards.length > 0}
  <section class="goal-dismissed" data-testid="focus-goal-dismissed">
    <h3 class="label">{$t.focus.goalDismissed.title(cards.length)}</h3>
    <p class="hint">{$t.focus.goalDismissed.hint}</p>
    <ul>
      {#each cards as card (card.id)}
        {@const f = card.payload as FocusFinding | undefined}
        {@const reason = pipeline.reopen?.[card.id]}
        <li data-testid="focus-goal-dismissed-row" data-card-id={card.id}>
          <div class="row-main">
            {#if f?.severity}<span class="badge badge-default">{$t.focus.finding.severity[f.severity] ?? f.severity}</span>{/if}
            {#if f?.file}<span class="mono" data-content>{f.file}{f.line ? `:${f.line}` : ''}</span>{/if}
            <span class="what" data-content>{f?.title || card.title}</span>
          </div>
          {#if onReopen && reason === ''}
            <div class="actions">
              <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => onReopen?.(card)} data-testid="focus-goal-dismissed-reopen">{$t.focus.card.takeBack}</button>
            </div>
          {:else if onReopen && reason}
            <p class="reason">{$t.focus.card.reopenReason[reason] ?? ''}</p>
          {/if}
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .goal-dismissed {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-4);
    border: 1px solid var(--warning);
    border-radius: var(--radius-lg);
    background: var(--warning-muted);
  }
  .hint,
  .reason {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-tertiary);
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  li {
    min-width: 0;
    overflow-wrap: anywhere;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }
  .row-main {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
  }
  .actions {
    display: flex;
    gap: var(--space-2);
  }
</style>
