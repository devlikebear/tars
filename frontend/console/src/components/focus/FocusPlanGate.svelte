<script lang="ts">
  // G1 (ADR §4, §7): the proposed plan — tasks, the stages that apply, and
  // the verification commands — which the developer edits and approves
  // before any change is made. Unticking a stage skips it; approve sends the
  // edited plan as `edits`.
  import { untrack } from 'svelte'
  import { t } from '../../i18n'
  import { planDiagramMarkdown, planEdits, stageLabel } from '../../lib/focus'
  import { planScreens } from '../../lib/easy'
  import EasySketch from '../easy/EasySketch.svelte'
  import MarkdownContent from '../MarkdownContent.svelte'
  import type { FocusPipeline, FocusPlan, FocusStageId } from '../../lib/types'

  interface Props {
    // The gate card: a new card (a revised plan) resets the edits; the same
    // card re-read from the server keeps them.
    cardId: string
    plan: FocusPlan | null
    // The gate is open and the card undecided: the plan can be edited.
    open: boolean
    busy: boolean
    onApprove: (edits: FocusPlan, note?: string) => void
    onRequestChanges: (note: string) => void
    onStop: () => void
    // The pipeline: the stages of its template can be skipped, plan cannot.
    pipeline?: FocusPipeline | null
  }

  let { cardId, plan, open, busy, onApprove, onRequestChanges, onStop, pipeline = null }: Props = $props()

  const devStages: FocusStageId[] = ['build', 'review', 'pr', 'pr_review', 'merge']
  let optionalStages = $derived(pipeline ? pipeline.stages.map((s) => s.id).filter((id) => id !== 'plan') : devStages)

  // The visual plan, when the task asked for one: screen sketches, a
  // Mermaid diagram, or (a wireframe of work with no screen) the diagram.
  let screens = $derived(plan && pipeline?.visual_plan ? planScreens(plan) : [])
  let diagram = $derived(pipeline?.visual_plan ? planDiagramMarkdown(plan) : '')

  let skipped = $state(new Set<string>())
  let verify = $state('')
  let asking = $state(false)
  let note = $state('')
  // why: the developer's own reason for approving, sent with the approval
  // (it reaches the agent and development memory keeps it as theirs).
  let why = $state('')
  let seededFor: string | null = null

  $effect(() => {
    if (cardId === seededFor) return
    seededFor = cardId
    untrack(() => seed())
  })

  function seed() {
    skipped = new Set(optionalStages.filter((s) => !plan?.stages.includes(s)))
    verify = (plan?.verify ?? []).join('\n')
    asking = false
    note = ''
    why = ''
  }

  function toggle(stage: FocusStageId) {
    const next = new Set(skipped)
    if (next.has(stage)) next.delete(stage)
    else next.add(stage)
    skipped = next
  }

  function approve() {
    if (!plan) return
    // Stages the plan did not list but the developer ticked are added back.
    const withAll = { ...plan, stages: ['plan', ...optionalStages] as FocusStageId[] }
    onApprove(planEdits(withAll, { skipped, verify }), why.trim() || undefined)
  }

  function sendChanges() {
    const text = note.trim()
    if (!text) return
    onRequestChanges(text)
  }
</script>

{#if !plan}
  <p class="muted">{$t.focus.gate.noPlan}</p>
{:else}
  <div class="plan-gate" data-testid="focus-plan-gate">
    <section>
      <h4 class="label">{$t.focus.gate.tasks}</h4>
      <ol class="plan-tasks">
        {#each plan.tasks as task, i (i)}
          <li>
            <span class="task-title" data-content>{task.title}</span>
            {#if task.done}<span class="task-done" data-content>{$t.focus.gate.taskDone(task.done)}</span>{/if}
          </li>
        {/each}
      </ol>
    </section>

    {#if screens.length > 0}
      <section data-testid="focus-plan-wireframe">
        <h4 class="label">{$t.focus.gate.wireframe}</h4>
        <div class="plan-screens">
          {#each screens as screen, i (i)}
            <EasySketch {screen} />
          {/each}
        </div>
      </section>
    {/if}

    {#if diagram}
      <section data-testid="focus-plan-diagram">
        <h4 class="label">{$t.focus.gate.diagram}</h4>
        <div class="plan-diagram" data-content><MarkdownContent text={diagram} /></div>
      </section>
    {/if}

    <section>
      <h4 class="label">{$t.focus.gate.stages}</h4>
      <div class="plan-stages">
        {#each optionalStages as stage (stage)}
          <label class="stage-toggle" class:off={skipped.has(stage)}>
            <input type="checkbox" checked={!skipped.has(stage)} disabled={!open || busy} onchange={() => toggle(stage)} data-testid={`focus-plan-stage-${stage}`} />
            {stageLabel(pipeline, stage, $t.focus)}
          </label>
        {/each}
      </div>
      {#if open}<p class="hint">{$t.focus.gate.stagesHint}</p>{/if}
    </section>

    <section>
      <label class="label" for="focus-verify">{$t.focus.gate.verify}</label>
      {#if open}
        <textarea id="focus-verify" class="mono" rows={Math.max(2, verify.split('\n').length)} bind:value={verify} disabled={busy} data-testid="focus-plan-verify"></textarea>
        <p class="hint">{$t.focus.gate.verifyHint}</p>
      {:else}
        <pre class="mono" data-content>{plan.verify.join('\n')}</pre>
      {/if}
      {#if plan.e2e?.length}
        {#if plan.e2e_setup?.length}
          <h4 class="label">{$t.focus.gate.e2eSetup}</h4>
          <pre class="mono" data-content>{plan.e2e_setup.join('\n')}</pre>
        {/if}
        <h4 class="label">{$t.focus.gate.e2e}</h4>
        <pre class="mono" data-content>{plan.e2e.join('\n')}</pre>
        {#if !plan.e2e_setup?.length}<p class="hint" data-testid="focus-plan-e2e-no-setup">{$t.focus.gate.e2eNoSetup}</p>{/if}
        {#if plan.e2e_teardown?.length}
          <h4 class="label">{$t.focus.gate.e2eTeardown}</h4>
          <pre class="mono" data-content>{plan.e2e_teardown.join('\n')}</pre>
        {/if}
      {/if}
    </section>

    {#if open}
      {#if asking}
        <div class="changes-form">
          <textarea rows="3" bind:value={note} placeholder={$t.focus.gate.notePlaceholder} disabled={busy} data-testid="focus-gate-note"></textarea>
          <div class="actions">
            <button type="button" class="btn btn-secondary btn-sm" disabled={busy || !note.trim()} onclick={sendChanges}>{$t.focus.gate.sendChanges}</button>
            <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => { asking = false }}>{$t.focus.gate.cancel}</button>
          </div>
        </div>
      {:else}
        <label class="label" for="focus-plan-why">{$t.focus.gate.approveNote}</label>
        <textarea id="focus-plan-why" rows="2" bind:value={why} placeholder={$t.focus.gate.approveNotePlaceholder} disabled={busy} data-testid="focus-plan-approve-note"></textarea>
        <div class="actions">
          <button type="button" class="btn btn-primary" disabled={busy} onclick={approve} data-testid="focus-gate-approve">{$t.focus.gate.approve}</button>
          <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => { asking = true }} data-testid="focus-gate-request-changes">{$t.focus.gate.requestChanges}</button>
          <button type="button" class="btn btn-danger" disabled={busy} onclick={onStop}>{$t.focus.gate.stop}</button>
        </div>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .plan-gate {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  h4 {
    margin: 0;
  }

  .plan-screens {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: var(--space-3);
  }

  /* A plan's sketch shows every part: the vibe blueprint clips its frame
     to keep cards even, but here a clipped part is a part not reviewed. */
  .plan-screens :global(.frame) {
    max-height: none;
  }

  .plan-diagram {
    overflow-x: auto;
  }

  /* Mermaid marks node text with its own "label" class: keep the words
     as the plan wrote them, not as the console's uppercase field label. */
  .plan-diagram :global(svg .label) {
    text-transform: none;
    letter-spacing: normal;
    font-family: inherit;
  }

  .plan-tasks {
    margin: 0;
    padding-left: var(--space-5);
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .task-title {
    display: block;
    color: var(--text-primary);
  }

  .task-done {
    display: block;
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .plan-stages {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .stage-toggle {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    padding: var(--space-1) var(--space-2);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    cursor: pointer;
  }

  .stage-toggle.off {
    border-style: dashed;
    color: var(--text-tertiary);
    text-decoration: line-through;
  }

  textarea {
    width: 100%;
    box-sizing: border-box;
    padding: var(--space-2);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font-size: var(--text-sm);
    resize: vertical;
  }

  textarea:focus {
    outline: none;
    border-color: var(--primary);
  }

  pre {
    margin: 0;
    padding: var(--space-2);
    background: var(--surface-inset);
    border-radius: var(--radius-sm);
    font-size: var(--text-xs);
    white-space: pre-wrap;
  }

  .hint,
  .muted {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .changes-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
</style>
