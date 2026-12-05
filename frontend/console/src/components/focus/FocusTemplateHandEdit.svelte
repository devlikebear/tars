<script lang="ts">
  // Hand-editing a user template's stage instructions (focus-first 3b, W7
  // item 5). Only the texts change; adding or removing stages stays with the
  // natural-language editor. Saving is the same PUT as a draft's save, so
  // it makes a new version.
  import { untrack } from 'svelte'
  import { t } from '../../i18n'
  import { saveFocusTemplate } from '../../lib/api'
  import { MAX_INSTRUCTION_BYTES, utf8Bytes } from '../../lib/focusTemplateProposals'
  import type { FocusTemplate, FocusTemplateStage } from '../../lib/types'

  interface Props {
    template: FocusTemplate
    onSaved: (saved: FocusTemplate) => void
    onClose: () => void
  }

  let { template, onSaved, onClose }: Props = $props()

  // A copy of the stages being edited: only instructions and
  // fix_instructions change. The panel is remounted for another template.
  let stages = $state<FocusTemplateStage[]>(untrack(() => template.stages.map((s) => ({ ...s }))))
  let saving = $state(false)
  let error = $state('')

  let s = $derived($t.focus.templateEditor.handEdit)
  let tooLong = $derived(stages.some((st) => utf8Bytes(st.instructions ?? '') > MAX_INSTRUCTION_BYTES || utf8Bytes(st.fix_instructions ?? '') > MAX_INSTRUCTION_BYTES))
  let changed = $derived(
    stages.some((st, i) => (st.instructions ?? '') !== (template.stages[i]?.instructions ?? '') || (st.fix_instructions ?? '') !== (template.stages[i]?.fix_instructions ?? '')),
  )

  function isReview(stage: FocusTemplateStage): boolean {
    return (stage.kind || stage.id) === 'review'
  }

  async function save() {
    if (saving || tooLong || !changed) return
    saving = true
    error = ''
    try {
      const cleaned = stages.map((st) => {
        const out: FocusTemplateStage = { ...st }
        if (!out.instructions?.trim()) delete out.instructions
        if (!out.fix_instructions?.trim()) delete out.fix_instructions
        return out
      })
      const saved = await saveFocusTemplate({ ...template, stages: cleaned }, template.id)
      onSaved(saved)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      saving = false
    }
  }
</script>

<div class="hand-edit" data-testid="focus-templates-hand-edit">
  <p class="hint">{s.intro}</p>
  {#each stages as stage, i (stage.id)}
    <div class="stage" data-testid="focus-templates-hand-edit-stage" data-stage={stage.id}>
      <span class="stage-name mono">{stage.label || stage.id}</span>
      <label class="label" for="hand-edit-{stage.id}">{s.instructions}</label>
      <textarea
        id="hand-edit-{stage.id}"
        rows="3"
        bind:value={stages[i].instructions}
        placeholder={s.defaultPlaceholder}
        data-testid="focus-templates-hand-edit-instructions"
      ></textarea>
      <span class="hint" class:over={utf8Bytes(stage.instructions ?? '') > MAX_INSTRUCTION_BYTES}>{s.bytes(utf8Bytes(stage.instructions ?? ''))}</span>
      {#if isReview(stage)}
        <label class="label" for="hand-edit-fix-{stage.id}">{s.fixInstructions}</label>
        <textarea id="hand-edit-fix-{stage.id}" rows="2" bind:value={stages[i].fix_instructions} placeholder={s.defaultPlaceholder}></textarea>
        <span class="hint" class:over={utf8Bytes(stage.fix_instructions ?? '') > MAX_INSTRUCTION_BYTES}>{s.bytes(utf8Bytes(stage.fix_instructions ?? ''))}</span>
      {/if}
    </div>
  {/each}
  {#if tooLong}<p class="banner error">{s.tooLong}</p>{/if}
  {#if error}<p class="banner error" data-testid="focus-templates-hand-edit-error">{error}</p>{/if}
  <div class="actions">
    <button type="button" class="btn btn-ghost btn-sm" onclick={onClose} disabled={saving}>{s.close}</button>
    <button type="button" class="btn btn-primary btn-sm" disabled={saving || tooLong || !changed} onclick={() => void save()} data-testid="focus-templates-hand-edit-save">
      {saving ? s.saving : s.save}
    </button>
  </div>
</div>

<style>
  .hand-edit {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin-top: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
  }

  .stage {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .stage-name {
    font-weight: 600;
    font-size: var(--text-sm);
  }

  .label,
  .hint {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .hint {
    margin: 0;
  }

  .hint.over {
    color: var(--error);
  }

  textarea {
    width: 100%;
    resize: vertical;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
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
</style>
