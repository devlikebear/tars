<script lang="ts">
  // A critical stop (focus-first-autonomy.md W4): the three lines the
  // server wrote — what stopped, why, the answers — with one button per
  // answer. Used on the board and on the pipeline screen. "Send
  // instructions" opens a box for the developer's words first.
  import { locale, t } from '../../i18n'
  import { criticalButtons, criticalLines } from '../../lib/focusCritical'
  import type { FocusCritical, FocusCriticalAction } from '../../lib/types'

  interface Props {
    critical: FocusCritical
    busy?: boolean
    // Absent where the stop cannot be answered (a paired phone): the
    // lines show and a sentence says where to answer.
    onAnswer?: (action: FocusCriticalAction, note?: string) => void
    onOpen?: () => void
    error?: string
  }

  let { critical, busy = false, onAnswer, onOpen, error = '' }: Props = $props()

  let lines = $derived(criticalLines(critical, $locale))
  let buttons = $derived(criticalButtons(critical, $locale))
  let writing = $state(false)
  let note = $state('')

  function press(action: FocusCriticalAction, needsNote: boolean) {
    if (!onAnswer) return
    if (needsNote) {
      writing = true
      return
    }
    onAnswer(action)
  }

  function send() {
    const text = note.trim()
    if (!text || !onAnswer) return
    onAnswer('instruct', text)
    writing = false
    note = ''
  }
</script>

<section class="critical" aria-label={$t.focus.critical.label} data-testid="focus-critical" data-kind={critical.kind}>
  <div class="head">
    <span class="badge badge-warning">{$t.focus.critical.label}</span>
    {#if onOpen}<button type="button" class="btn btn-ghost btn-sm" onclick={onOpen} data-testid="focus-critical-open">{$t.focus.critical.open}</button>{/if}
  </div>
  <p class="what" data-content data-testid="focus-critical-what">{lines?.what ?? $t.focus.critical.fallback}</p>
  {#if lines?.why}<p class="why" data-content data-testid="focus-critical-why">{lines.why}</p>{/if}
  {#if onAnswer}
    {#if writing}
      <div class="note">
        <textarea rows="3" bind:value={note} placeholder={$t.focus.critical.notePlaceholder} aria-label={$t.focus.critical.notePlaceholder} disabled={busy} data-testid="focus-critical-note"></textarea>
        <div class="buttons">
          <button type="button" class="btn btn-primary btn-sm" disabled={busy || !note.trim()} onclick={send} data-testid="focus-critical-send">{$t.focus.critical.send}</button>
          <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => { writing = false }}>{$t.focus.critical.cancel}</button>
        </div>
      </div>
    {:else}
      <div class="buttons" role="group" aria-label={$t.focus.critical.answers}>
        {#each buttons as button (button.action)}
          <button
            type="button"
            class="btn btn-sm {button.primary ? 'btn-primary' : button.action === 'stop' ? 'btn-ghost' : 'btn-secondary'}"
            disabled={busy}
            onclick={() => press(button.action, button.needsNote)}
            data-testid={`focus-critical-${button.action}`}
          >{button.label}</button>
        {/each}
      </div>
    {/if}
  {:else}
    <p class="why">{$t.focus.critical.answerAtDesk}</p>
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
</section>

<style>
  .critical {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3) var(--space-4);
    background: var(--surface);
    border: 1px solid var(--border-default);
    border-left: 3px solid var(--warning);
    border-radius: var(--radius-md);
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  p {
    margin: 0;
  }

  .what {
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .why {
    color: var(--text-secondary);
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .note {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  textarea {
    width: 100%;
    padding: var(--space-2);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    color: var(--text-primary);
    font: inherit;
    resize: vertical;
  }

  .error {
    color: var(--error);
    font-size: var(--text-sm);
  }
</style>
