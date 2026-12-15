<script lang="ts">
  // Development memory's screen (/console/focus/memory, focus-first §8
  // phase 5, decisions M9–M11): the switches, the last run, and one
  // repository's (or the developer's) memories with Pin, Forget and
  // Promote to rule. The desk only. Quotes and texts are plain text — never
  // {@html}.
  import FocusNav from './FocusNav.svelte'
  import { onMount } from 'svelte'
  import { locale, t } from '../../i18n'
  import { DEVELOPER_REPO, focusMemoryAPI, type FocusMemoryAPI, type MemoryItem, type MemoryOverview, type MemorySettings, type MemorySettingsPatch } from '../../lib/api/focusMemory'
  import {
    askMemory,
    evidencePath,
    forgetMemory,
    memoryEmpty,
    memoryRowMeta,
    pickRepo,
    pinMemory,
    promoteMemory,
    promoteState,
    repoChoices,
    runLine,
    saveMemorySettings,
    sourceLine,
    splitMemoryItems,
    taskRemovedLine,
  } from '../../lib/focusMemoryScreen'

  interface Props {
    onNavigate: (path: string) => void
    api?: FocusMemoryAPI
  }

  let { onNavigate, api = focusMemoryAPI }: Props = $props()

  let overview = $state<MemoryOverview | null>(null)
  let configured = $state<MemorySettings | null>(null)
  let restart = $state(false)
  let loadError = $state('')
  let actionError = $state('')
  let status = $state('')
  let saving = $state(false)
  let repo = $state('')
  let items = $state<MemoryItem[]>([])
  let open = $state<Record<string, boolean>>({})
  let confirming = $state('')
  let busy = $state('')
  let showCandidates = $state(false)
  // A "why?" question asked of the chosen repository's memory; the answer
  // is the server's sentence (Go matched it, no model).
  let question = $state('')
  let answer = $state('')
  let asking = $state(false)

  let view = $derived(splitMemoryItems(items))
  let developer = $derived(repo === DEVELOPER_REPO)
  let choices = $derived(repoChoices(overview, $t.memoryScreen.developer))
  // The list shows while memory runs now or is switched on in the file (a
  // restart applies the file): the switch itself always shows the file.
  let on = $derived((overview?.enabled ?? false) || (configured?.enabled ?? false))

  function message(err: unknown): string {
    return err instanceof Error ? err.message : String(err)
  }

  async function loadOverview() {
    try {
      overview = await api.overview()
      configured = overview.configured
      restart = (overview.pending_restart_keys ?? []).length > 0
      loadError = ''
      repo = pickRepo(overview, repo)
      if (overview.enabled || configured.enabled) await loadItems()
    } catch (err) {
      loadError = message(err)
    }
  }

  async function loadItems() {
    if (!repo) return
    // Only the answer for the repository still chosen is shown: the first
    // load's answer for the default repository can arrive after a choice.
    const asked = repo
    try {
      const got = await api.items(asked, true)
      if (asked !== repo) return
      items = got
      loadError = ''
    } catch (err) {
      if (asked !== repo) return
      items = []
      loadError = message(err)
    }
  }

  async function save(patch: MemorySettingsPatch) {
    saving = true
    actionError = ''
    try {
      const res = await saveMemorySettings(api, patch)
      configured = res.configured
      restart = res.restart
      if (configured.enabled && items.length === 0) await loadItems()
    } catch (err) {
      actionError = $t.memoryScreen.saveFailed(message(err))
    } finally {
      saving = false
    }
  }

  async function act(id: string, run: () => Promise<void>) {
    busy = id
    actionError = ''
    status = ''
    try {
      await run()
    } catch (err) {
      actionError = $t.memoryScreen.actionFailed(message(err))
    } finally {
      busy = ''
    }
  }

  function togglePin(item: MemoryItem) {
    void act(item.id, async () => {
      items = await pinMemory(api, repo, items, item.id, !item.pinned)
    })
  }

  function forget(item: MemoryItem) {
    confirming = ''
    void act(item.id, async () => {
      items = await forgetMemory(api, repo, items, item.id)
    })
  }

  function promote(item: MemoryItem) {
    void act(item.id, async () => {
      const res = await promoteMemory(api, repo, items, item.id)
      items = res.items
      status = $t.memoryScreen.promoted
    })
  }

  async function ask() {
    asking = true
    actionError = ''
    try {
      answer = await askMemory(api, repo, question, $locale)
    } catch (err) {
      answer = ''
      actionError = $t.memoryScreen.askFailed(message(err))
    } finally {
      asking = false
    }
  }

  function chooseRepo(value: string) {
    repo = value
    answer = ''
    open = {}
    confirming = ''
    showCandidates = false
    void loadItems()
  }

  function kindLabel(kind: string): string {
    return $t.memoryScreen.kinds[kind] ?? kind
  }

  onMount(() => {
    void loadOverview()
  })
</script>

{#snippet row(item: MemoryItem, candidate: boolean)}
  {@const promo = promoteState(item, repo)}
  <li class="memory-row" class:stale={item.stale} data-testid="focus-memory-row" data-memory-id={item.id}>
    <div class="row-main">
      <span class="badge badge-default mono kind">{kindLabel(item.kind)}</span>
      <span class="text" data-content>{item.text}</span>
    </div>
    <div class="row-facts">
      <span class="mono meta" data-testid="focus-memory-meta">{memoryRowMeta(item, $t.memoryScreen, developer)}</span>
      {#if item.pinned}<span class="badge badge-accent" data-testid="focus-memory-pinned">{$t.memoryScreen.pinned}</span>{/if}
      {#if item.text_origin === 'person'}<span class="badge badge-accent" title={$t.memoryScreen.personHint} data-testid="focus-memory-person">{$t.memoryScreen.person}</span>{/if}
      {#if item.stale}<span class="badge badge-warning" data-testid="focus-memory-stale">{$t.memoryScreen.stale}</span>{/if}
      {#if item.revalidate}<span class="badge badge-warning" title={$t.memoryScreen.revalidateHint} data-testid="focus-memory-revalidate">{$t.memoryScreen.revalidate}</span>{/if}
      {#if promo === 'in_repo'}<span class="badge badge-success">{$t.memoryScreen.inRepo}</span>{/if}
    </div>
    <div class="row-actions">
      {#if item.sources.length > 0}
        <button type="button" class="btn btn-ghost btn-sm" aria-expanded={open[item.id] === true} onclick={() => (open = { ...open, [item.id]: !open[item.id] })} data-testid="focus-memory-sources-toggle">
          {open[item.id] ? $t.memoryScreen.hideSources : $t.memoryScreen.showSources(item.sources.length)}
        </button>
      {/if}
      <button type="button" class="btn btn-secondary btn-sm" disabled={busy === item.id} onclick={() => togglePin(item)} data-testid="focus-memory-pin">
        {item.pinned ? $t.memoryScreen.unpin : $t.memoryScreen.pin}
      </button>
      {#if !candidate}
        {#if promo === 'can'}
          <button type="button" class="btn btn-secondary btn-sm" title={$t.memoryScreen.promoteHint} disabled={busy === item.id} onclick={() => promote(item)} data-testid="focus-memory-promote">{$t.memoryScreen.promote}</button>
        {:else if promo === 'open' && item.promoted}
          <button type="button" class="btn btn-ghost btn-sm" onclick={() => onNavigate(`/console/focus/${encodeURIComponent(item.promoted?.pipeline_session_id ?? '')}`)} data-testid="focus-memory-promotion-open">{$t.memoryScreen.promotionOpen} ↗</button>
        {/if}
        {#if confirming === item.id}
          <span class="confirm" data-testid="focus-memory-forget-confirm">
            <span class="confirm-text">{developer ? $t.memoryScreen.forgetDeveloperConfirm : $t.memoryScreen.forgetConfirm}</span>
            <button type="button" class="btn btn-danger btn-sm" disabled={busy === item.id} onclick={() => forget(item)} data-testid="focus-memory-forget-yes">{$t.memoryScreen.forgetYes}</button>
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => (confirming = '')}>{$t.memoryScreen.cancel}</button>
          </span>
        {:else}
          <button type="button" class="btn btn-danger btn-sm" disabled={busy === item.id} onclick={() => (confirming = item.id)} data-testid="focus-memory-forget">{$t.memoryScreen.forget}</button>
        {/if}
      {/if}
    </div>
    {#if open[item.id]}
      <ul class="sources" data-testid="focus-memory-sources">
        {#each item.sources as src, i (i)}
          {@const to = evidencePath(src)}
          <li>
            <q class="quote" data-content>{src.quote}</q>
            <span class="mono source-meta" data-testid="focus-memory-source-line">{sourceLine(src, $t.memoryScreen)}</span>
            {#if to}
              <button type="button" class="btn btn-ghost btn-sm evidence" onclick={() => onNavigate(to)} data-testid="focus-memory-evidence">{$t.memoryScreen.openEvidence} ↗</button>
            {:else if src.task_removed_at}
              <span class="mono source-meta" title={$t.memoryScreen.taskRemovedHint} data-testid="focus-memory-task-removed">{taskRemovedLine(src, $t.memoryScreen)}</span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
  </li>
{/snippet}

{#snippet toggle(label: string, value: boolean, testid: string, onchange: (next: boolean) => void)}
  <button type="button" class="switch" class:on={value} role="switch" aria-checked={value} disabled={saving} onclick={() => onchange(!value)} data-testid={testid}>
    <span class="knob" aria-hidden="true"></span>
    <span class="switch-label">{label}</span>
    <span class="switch-state">{value ? $t.memoryScreen.on : $t.memoryScreen.off}</span>
  </button>
{/snippet}

<div class="focus-memory" data-testid="focus-memory">
  <FocusNav active="memory" {onNavigate} />
  <header class="memory-header">
    <div>
      <h2>{$t.memoryScreen.title}</h2>
    </div>
  </header>

  {#if loadError}<p class="banner error" data-testid="focus-memory-error">{$t.memoryScreen.loadFailed(loadError)}</p>{/if}

  {#if configured}
    <section class="switches" data-testid="focus-memory-switches">
      {@render toggle($t.memoryScreen.enabled, configured.enabled, 'focus-memory-enabled', (next) => void save({ enabled: next }))}
      <p class="explain">{$t.memoryScreen.explain}</p>
      {#if on}
        <div class="sources-switches">
          {@render toggle($t.memoryScreen.claudeCode, configured.sources.claude_code, 'focus-memory-source-claude', (next) => void save({ sources: { claude_code: next } }))}
          {@render toggle($t.memoryScreen.codex, configured.sources.codex, 'focus-memory-source-codex', (next) => void save({ sources: { codex: next } }))}
          {@render toggle($t.memoryScreen.gemini, configured.sources.gemini ?? false, 'focus-memory-source-gemini', (next) => void save({ sources: { gemini: next } }))}
        </div>
      {/if}
      {#if restart}<p class="banner notice" data-testid="focus-memory-restart">{$t.memoryScreen.restart}</p>{/if}
      {#if actionError}<p class="banner error" data-testid="focus-memory-action-error">{actionError}</p>{/if}
    </section>
  {/if}

  {#if on && overview}
    <p class="run mono" data-testid="focus-memory-last-run">{runLine(overview.last_run, $t.memoryScreen)}</p>
    {#if status}<p class="banner success" data-testid="focus-memory-status">{status}</p>{/if}

    {#if memoryEmpty(overview)}
      <p class="empty" data-testid="focus-memory-empty">{overview.repos.length === 0 ? $t.memoryScreen.noRepos : $t.memoryScreen.empty}</p>
    {:else}
      <div class="picker">
        <label class="label" for="focus-memory-repo">{$t.memoryScreen.repo}</label>
        <select id="focus-memory-repo" value={repo} onchange={(e) => chooseRepo((e.currentTarget as HTMLSelectElement).value)} data-testid="focus-memory-repo">
          {#each choices as c (c.value)}
            <option value={c.value}>{c.label}</option>
          {/each}
        </select>
      </div>

      {#if !developer}
        <form class="ask" onsubmit={(e) => { e.preventDefault(); void ask() }} data-testid="focus-memory-ask">
          <label class="label" for="focus-memory-question">{$t.memoryScreen.ask}</label>
          <div class="ask-row">
            <input id="focus-memory-question" type="text" maxlength="500" bind:value={question} placeholder={$t.memoryScreen.askPlaceholder} disabled={asking} data-testid="focus-memory-question" />
            <button type="submit" class="btn btn-secondary btn-sm" disabled={asking || !question.trim()} data-testid="focus-memory-ask-button">{$t.memoryScreen.askButton}</button>
          </div>
          {#if answer}<p class="answer" data-content data-testid="focus-memory-answer">{answer}</p>{/if}
        </form>
      {/if}

      <section class="list">
        <h3>{$t.memoryScreen.confirmedHeading(view.confirmed.length)}</h3>
        {#if view.confirmed.length === 0}
          <p class="hint">{$t.memoryScreen.noConfirmed}</p>
        {:else}
          <ul class="rows" data-testid="focus-memory-confirmed">
            {#each view.confirmed as item (item.id)}
              {@render row(item, false)}
            {/each}
          </ul>
        {/if}
      </section>

      {#if view.candidates.length > 0}
        <section class="list">
          <button type="button" class="options-toggle" aria-expanded={showCandidates} onclick={() => (showCandidates = !showCandidates)} data-testid="focus-memory-candidates-toggle">
            <span class="caret">{showCandidates ? '▾' : '▸'}</span>
            {$t.memoryScreen.candidates(view.candidates.length)}
          </button>
          {#if showCandidates}
            <ul class="rows" data-testid="focus-memory-candidates">
              {#each view.candidates as item (item.id)}
                {@render row(item, true)}
              {/each}
            </ul>
          {/if}
        </section>
      {/if}
    {/if}
  {/if}
</div>

<style>
  .focus-memory {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    max-width: 880px;
    min-width: 0;
    margin: 0 auto;
    padding: var(--space-6) var(--space-6) var(--space-10);
  }

  .memory-header h2 {
    margin: var(--space-1) 0 0;
  }

  .switches {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-4);
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
  }

  .sources-switches {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-4);
  }

  .switch {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    align-self: flex-start;
    background: none;
    border: 0;
    padding: 0;
    color: var(--text-primary);
    font: inherit;
    cursor: pointer;
  }

  .switch:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .knob {
    position: relative;
    width: 32px;
    height: 18px;
    border-radius: 9px;
    background: var(--surface-elevated);
    border: 1px solid var(--border-default);
    flex: none;
  }

  .knob::after {
    content: '';
    position: absolute;
    top: 2px;
    left: 2px;
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--text-tertiary);
    transition: transform 120ms ease;
  }

  .switch.on .knob {
    background: var(--primary-muted);
    border-color: var(--primary);
  }

  .switch.on .knob::after {
    transform: translateX(14px);
    background: var(--primary);
  }

  .switch-label {
    font-weight: 600;
  }

  .switch-state {
    color: var(--text-tertiary);
    font-size: var(--text-xs);
  }

  .explain,
  .hint,
  .empty {
    margin: 0;
    color: var(--text-secondary);
    font-size: var(--text-sm);
  }

  .run {
    margin: 0;
    color: var(--text-secondary);
    font-size: var(--text-xs);
  }

  .picker {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .label {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }

  .list h3 {
    margin: 0 0 var(--space-2);
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }

  .rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .memory-row {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    padding: var(--space-3) var(--space-4);
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    min-width: 0;
  }

  .memory-row.stale {
    opacity: 0.75;
  }

  .row-main {
    display: flex;
    align-items: baseline;
    gap: var(--space-2);
    min-width: 0;
  }

  .text {
    overflow-wrap: anywhere;
  }

  .row-facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .meta,
  .source-meta {
    color: var(--text-tertiary);
    font-size: var(--text-xs);
  }

  .row-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .confirm {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .confirm-text {
    color: var(--error);
    font-size: var(--text-sm);
  }

  .sources {
    list-style: none;
    margin: var(--space-1) 0 0;
    padding: var(--space-2) var(--space-3);
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    background: var(--surface-inset);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }

  .sources li {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }

  .quote {
    overflow-wrap: anywhere;
  }

  .evidence {
    align-self: flex-start;
  }

  .ask {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .ask-row {
    display: flex;
    gap: var(--space-2);
  }

  .ask-row input {
    flex: 1;
    min-width: 0;
  }

  .answer {
    margin: 0;
    padding: var(--space-2) var(--space-3);
    background: var(--surface-inset);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
    overflow-wrap: anywhere;
  }

  .options-toggle {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    background: none;
    border: 0;
    padding: 0;
    color: var(--text-secondary);
    font-size: var(--text-sm);
    cursor: pointer;
  }

  .caret {
    color: var(--text-tertiary);
  }
  @media (max-width: 700px) {
    .focus-memory { padding: 6px 0 20px; }
  }
</style>
