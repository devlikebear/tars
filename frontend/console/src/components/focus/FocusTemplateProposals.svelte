<script lang="ts">
  // Template proposals (focus-first 3b, W7): after a task ends the server may
  // propose a change to a stage's instructions, citing the evidence it
  // collected. Each pending proposal shows the stage text as a line diff and
  // the cited evidence; Apply makes a new template version, Edit and apply
  // lets the person change the text first, Dismiss records that the change
  // is not wanted (it is never proposed again). An applied proposal can be
  // rolled back while the template is still at the version it made.
  // All routes are admin; a console without the admin token shows nothing.
  import { onMount } from 'svelte'
  import { t } from '../../i18n'
  import {
    applyFocusTemplateProposal,
    dismissFocusTemplateProposal,
    listFocusTemplateProposals,
    rollbackFocusTemplateProposal,
    setDefaultFocusTemplate,
    setFocusTemplateAutoApply,
  } from '../../lib/api'
  import { APIRequestError } from '../../lib/api/client'
  import {
    MAX_INSTRUCTION_BYTES,
    applyTarget,
    citedEvidence,
    editHeading,
    evidenceText,
    lineDiff,
    overridesFrom,
    proposalErrorText,
    utf8Bytes,
  } from '../../lib/focusTemplateProposals'
  import type { FocusTemplate, FocusTemplateProposal, FocusTemplateProposals } from '../../lib/types'

  interface Props {
    templates: FocusTemplate[]
    hubVersions: Record<string, string>
    templateName: (id: string) => string
    // Called with the proposals' view after each load, and after a change
    // that made a new template version.
    onLoaded: (view: FocusTemplateProposals) => void
    onChanged: () => void
  }

  let { templates, hubVersions, templateName, onLoaded, onChanged }: Props = $props()

  let view = $state<FocusTemplateProposals | null>(null)
  let busy = $state('')
  let error = $state('')
  let status = $state('')
  // The proposal being edited before applying, and its texts by edit key.
  let editingId = $state('')
  let texts = $state<Record<string, string>>({})
  // After applying to a new copy of a built-in template: offer it as the
  // default for new tasks.
  let offerDefault = $state('')
  let showRecent = $state(false)

  let s = $derived($t.focus.templateEditor.proposals)
  let pending = $derived(view?.proposals.filter((p) => p.state === 'pending') ?? [])
  let recent = $derived(view?.proposals.filter((p) => p.state !== 'pending').slice(0, 10) ?? [])

  async function load() {
    try {
      view = await listFocusTemplateProposals()
      onLoaded(view)
    } catch {
      // A browser user session, or a server without proposals: no panel.
      view = null
    }
  }

  onMount(() => {
    void load()
  })

  function templateOf(id: string): FocusTemplate | undefined {
    return templates.find((item) => item.id === id)
  }

  function codeOf(err: unknown): string | undefined {
    return err instanceof APIRequestError ? (err.payload?.code as string | undefined) : undefined
  }

  async function act(id: string, fn: () => Promise<void>) {
    if (busy) return
    busy = id
    error = ''
    status = ''
    try {
      await fn()
      await load()
    } catch (err) {
      error = proposalErrorText(codeOf(err), err instanceof Error ? err.message : String(err), s)
    } finally {
      busy = ''
    }
  }

  function apply(p: FocusTemplateProposal, edited: boolean) {
    void act(p.id, async () => {
      const out = await applyFocusTemplateProposal(p.id, edited ? overridesFrom(p, texts) : undefined)
      status = s.applied(templateName(out.template.id) || out.template.name, out.version.n)
      editingId = ''
      if (out.copied && view?.default !== out.template.id) offerDefault = out.template.id
      onChanged()
    })
  }

  function dismiss(p: FocusTemplateProposal) {
    void act(p.id, async () => {
      await dismissFocusTemplateProposal(p.id)
      status = s.dismissed
    })
  }

  function rollback(p: FocusTemplateProposal) {
    void act(p.id, async () => {
      const out = await rollbackFocusTemplateProposal(p.id)
      status = s.rolledBack(templateName(out.template.id) || out.template.name, out.version.n)
      onChanged()
    })
  }

  function makeDefault(id: string) {
    void act(id, async () => {
      await setDefaultFocusTemplate(id)
      offerDefault = ''
      status = s.defaultSet(templateName(id) || id)
      onChanged()
    })
  }

  function toggleAuto(id: string, enabled: boolean) {
    void act(id, async () => {
      await setFocusTemplateAutoApply(id, enabled)
    })
  }

  function startEdit(p: FocusTemplateProposal) {
    editingId = p.id
    texts = Object.fromEntries(p.edits.map((e) => [e.key, e.after]))
  }

  let editTooLong = $derived(Object.values(texts).some((text) => utf8Bytes(text) > MAX_INSTRUCTION_BYTES || !text.trim()))
</script>

{#if view && (pending.length > 0 || recent.length > 0 || offerDefault)}
  <section class="proposals" data-testid="focus-proposals">
    <header>
      <h3>{s.title}</h3>
      <p class="hint">{s.intro}</p>
    </header>

    {#if status}<p class="banner success" data-testid="focus-proposals-status">{status}</p>{/if}
    {#if error}<p class="banner error" data-testid="focus-proposals-error">{error}</p>{/if}

    {#if offerDefault}
      <div class="banner offer" data-testid="focus-proposals-offer-default">
        <span>{s.makeDefault(templateName(offerDefault) || offerDefault)}</span>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => { offerDefault = '' }}>{s.makeDefaultNo}</button>
        <button type="button" class="btn btn-primary btn-sm" disabled={!!busy} onclick={() => makeDefault(offerDefault)} data-testid="focus-proposals-make-default">{s.makeDefaultYes}</button>
      </div>
    {/if}

    {#each pending as p (p.id)}
      {@const target = applyTarget(p)}
      {@const template = templateOf(p.template_id)}
      <article class="proposal" data-testid="focus-proposal" data-proposal-id={p.id}>
        <div class="proposal-head">
          <strong data-content>{templateName(p.template_id) || p.template_id}</strong>
          {#if p.goal}<span class="hint" data-content>{s.fromTask(p.goal)}</span>{/if}
        </div>
        {#if p.summary}<p class="summary" data-testid="focus-proposal-summary" data-content>{p.summary}</p>{/if}

        {#each p.edits as e (e.key)}
          <div class="edit" data-testid="focus-proposal-edit">
            <div class="edit-head mono">{editHeading(e, template, s)}</div>
            {#if editingId === p.id}
              <textarea rows="6" bind:value={texts[e.key]} data-testid="focus-proposal-edit-text"></textarea>
              <span class="hint" class:over={utf8Bytes(texts[e.key] ?? '') > MAX_INSTRUCTION_BYTES}>{s.tooLong(utf8Bytes(texts[e.key] ?? ''))}</span>
            {:else}
              {#if e.before_default}<p class="hint">{s.defaultText}</p>{/if}
              <pre class="diff mono" data-testid="focus-proposal-diff">{#each lineDiff(e.before, e.after) as line, i (i)}<span class="line {line.op}" data-op={line.op}>{line.op === 'add' ? '+ ' : line.op === 'del' ? '- ' : '  '}{line.text}</span>
{/each}</pre>
            {/if}
            {#if e.why}<p class="why" data-content>{e.why}</p>{/if}
          </div>
        {/each}

        {#if citedEvidence(p).length > 0}
          <div class="evidence">
            <span class="label">{s.evidence}</span>
            <ul>
              {#each citedEvidence(p) as item (item.id)}
                <li data-testid="focus-proposal-evidence"><span class="mono">{item.id}</span> <span data-content>{evidenceText(item, s)}</span></li>
              {/each}
            </ul>
          </div>
        {/if}

        {#if target.copy && !templateOf(target.id)}
          <p class="hint">{s.builtinNote(target.id)}</p>
        {/if}
        {#if hubVersions[target.id]}
          <p class="banner warning" data-testid="focus-proposal-hub-warning">{s.hubWarning}</p>
        {/if}

        <div class="actions">
          {#if editingId === p.id}
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => { editingId = '' }} disabled={!!busy}>{s.cancelEdit}</button>
            <button type="button" class="btn btn-primary btn-sm" disabled={!!busy || editTooLong} onclick={() => apply(p, true)} data-testid="focus-proposal-apply-edited">{s.saveEdited}</button>
          {:else}
            <button type="button" class="btn btn-ghost btn-sm" disabled={!!busy} onclick={() => dismiss(p)} data-testid="focus-proposal-dismiss">{s.dismiss}</button>
            <button type="button" class="btn btn-secondary btn-sm" disabled={!!busy} onclick={() => startEdit(p)} data-testid="focus-proposal-edit-open">{s.editAndApply}</button>
            <button type="button" class="btn btn-primary btn-sm" disabled={!!busy} onclick={() => apply(p, false)} data-testid="focus-proposal-apply">
              {target.copy && !templateOf(target.id) ? s.applyCopy(target.id) : s.apply(templateName(target.id) || target.id)}
            </button>
          {/if}
        </div>

        {#if !target.copy && template && !template.builtin}
          <label class="auto">
            <input type="checkbox" checked={!!view.auto[target.id]} disabled={!!busy} onchange={(ev) => toggleAuto(target.id, ev.currentTarget.checked)} data-testid="focus-proposal-auto-apply" />
            {s.autoApply}
          </label>
          <span class="hint">{s.autoApplyHint}</span>
        {/if}
      </article>
    {/each}

    {#if recent.length > 0}
      <button type="button" class="btn btn-ghost btn-sm recent-toggle" onclick={() => { showRecent = !showRecent }} data-testid="focus-proposals-recent-toggle">
        {s.recent} ({recent.length})
      </button>
      {#if showRecent}
        <ul class="recent" data-testid="focus-proposals-recent">
          {#each recent as p (p.id)}
            <li data-testid="focus-proposal-recent" data-state={p.state}>
              <span class="badge badge-{p.state === 'applied' ? 'success' : 'default'}">{s.state[p.state]}</span>
              {#if p.decided_by === 'auto'}<span class="badge badge-accent">{s.auto}</span>{/if}
              <span data-content>{p.summary || p.edits.map((e) => editHeading(e, templateOf(p.template_id), s)).join(', ')}</span>
              {#if p.applied_to && p.applied_version}<span class="mono hint">{s.appliedAs(templateName(p.applied_to) || p.applied_to, p.applied_version)}</span>{/if}
              {#if p.state === 'applied'}
                <button type="button" class="btn btn-ghost btn-sm" disabled={!!busy} onclick={() => rollback(p)} data-testid="focus-proposal-rollback">{s.rollback}</button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
  </section>
{/if}

<style>
  .proposals {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-4);
    background: var(--surface);
    border: 1px solid var(--primary);
    border-radius: var(--radius-lg);
  }

  header h3 {
    margin: 0;
  }

  header p {
    margin: var(--space-1) 0 0;
  }

  .proposal {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
  }

  .proposal-head {
    display: flex;
    align-items: baseline;
    gap: var(--space-2);
    flex-wrap: wrap;
  }

  .summary,
  .why {
    margin: 0;
    font-size: var(--text-sm);
  }

  .why {
    color: var(--text-secondary);
  }

  .edit {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .edit-head {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .diff {
    margin: 0;
    padding: var(--space-2);
    max-height: 320px;
    overflow: auto;
    font-size: var(--text-xs);
    background: var(--surface-inset);
    border-radius: var(--radius-sm);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .line {
    display: block;
  }

  .line.add {
    background: var(--success-muted);
    color: var(--success);
  }

  .line.del {
    background: var(--error-muted);
    color: var(--error);
    text-decoration: line-through;
  }

  .line.same {
    color: var(--text-secondary);
  }

  textarea {
    width: 100%;
    resize: vertical;
    font: inherit;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
  }

  .evidence ul {
    margin: var(--space-1) 0 0;
    padding-left: var(--space-4);
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }

  .label {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .auto {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-sm);
  }

  .hint {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .hint.over {
    color: var(--error);
  }

  .recent-toggle {
    align-self: flex-start;
  }

  .recent {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
  }

  .recent li {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-wrap: wrap;
  }

  .banner {
    margin: 0;
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
    font-size: var(--text-sm);
  }

  .banner.error {
    background: var(--error-muted);
    color: var(--error);
  }

  .banner.warning {
    background: var(--warning-muted);
    color: var(--warning);
  }

  .banner.success {
    background: var(--success-muted);
    color: var(--success);
  }

  .banner.offer {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-wrap: wrap;
  }

  .banner.offer span {
    flex: 1;
  }
</style>
