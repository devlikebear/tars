<script lang="ts">
  // Vibe mode's settings (/console/easy/settings): the one screen a
  // vibe-mode person has for what the expert Settings screen holds. It
  // reuses that screen's parts and routes, not copies of them:
  //   - Your phone: Tailscale remote access in plain words (the same
  //     /v1/admin/remote-access routes as RemoteAccessCard) and the
  //     PhonesCard itself, in its vibe variant.
  //   - The AI: which tier the team's turns run on, written through the
  //     config API (PATCH /v1/admin/config/values) — llm_default_tier, or
  //     the chat role's tier when one is set (lib/easySettings.ts).
  //   - Expert mode: console_expert_mode, the same way.
  // A change that needs a restart offers one and never restarts by itself
  // (the Local embeddings panel's rule). Every route here is admin-only; a
  // console without admin gets a sentence saying so.
  import FocusNav from '../focus/FocusNav.svelte'
  import FocusEngineDefaults from '../focus/FocusEngineDefaults.svelte'
  import { onMount } from 'svelte'
  import { t } from '../../i18n'
  import {
    APIRequestError,
    disableRemoteAccess,
    enableRemoteAccess,
    getConfigSchema,
    getFocusEngines,
    getRemoteAccessStatus,
    patchConfigValues,
    restartServer,
  } from '../../lib/api'
  import { engineName } from '../../lib/easy'
  import { chatTier, phoneAccess, phoneAccessBlocker, restarted, secondEngineUpdate, secondEngineValue, thinkingChoices, thinkingUpdate } from '../../lib/easySettings'
  import { consoleMode } from '../../lib/stores/consoleMode.svelte'
  import type { ConfigSchema, RemoteAccessResponse } from '../../lib/types'
  import PhonesCard from '../PhonesCard.svelte'

  // focus: the same screen as focus mode's settings (/console/focus/settings,
  // focus-first phase 2) — focus mode's words for the header, the password
  // hint and the "Show all screens" switch, the full phone card (with the
  // folders a phone may start a task in) and a way back to the board.
  let { onNavigate, focus = false }: { onNavigate: (path: string) => void; focus?: boolean } = $props()

  const s = $derived.by(() => {
    const easy = $t.easy.settings
    if (!focus) return easy
    const f = $t.focus.settings
    return {
      ...easy,
      title: f.title,
      subtitle: f.subtitle,
      phone: { ...easy.phone, access: { ...easy.phone.access, needsPassword: f.needsPassword } },
      ai: { ...easy.ai, more: f.more },
      expert: f.expert,
    }
  })

  let phase = $state<'loading' | 'ready' | 'failed' | 'forbidden'>('loading')
  let schema = $state<ConfigSchema | null>(null)
  let remote = $state<RemoteAccessResponse | null>(null)
  let remoteBusy = $state(false)
  let remoteFailed = $state(false)
  // Bumped when phone access changes, so the phone card reads the address again.
  let phoneCardKey = $state(0)

  let picked = $state('')
  let aiBusy = $state(false)
  let aiMessage = $state<'' | 'saved' | 'saveFailed'>('')
  // The second engine (focus mode only).
  let enginePicked = $state('')
  let engineBusy = $state(false)
  let engineMessage = $state<'' | 'saved' | 'saveFailed'>('')
  let codexState = $state('')
  let expertBusy = $state(false)
  let expertMessage = $state<'' | 'saved' | 'saveFailed'>('')

  let confirming = $state(false)
  let restarting = $state(false)
  let restartFailed = $state(false)

  const values = $derived<Record<string, unknown>>(schema ? { ...schema.values, ...(schema.effective_values ?? {}) } : {})
  const choices = $derived(thinkingChoices(values))
  const current = $derived(chatTier(values))
  const currentChoice = $derived(choices.find((c) => c.tier === current))
  const access = $derived(phoneAccess(remote))
  const blocker = $derived(phoneAccessBlocker(remote))
  const pending = $derived((schema?.pending_restart_keys ?? []).length > 0)
  // What the file says now, so a saved but not yet applied change shows.
  const expertSaved = $derived(schema?.values?.console_expert_mode === true)

  function forbidden(err: unknown): boolean {
    return err instanceof APIRequestError && (err.status === 401 || err.status === 403)
  }

  async function readSchema() {
    schema = await getConfigSchema()
    if (!picked) picked = chatTier({ ...schema.values, ...(schema.effective_values ?? {}) })
    if (!enginePicked) enginePicked = secondEngineValue(schema.values ?? {})
  }

  async function readRemote() {
    try {
      remote = await getRemoteAccessStatus()
    } catch {
      remote = null
      remoteFailed = true
    }
  }

  async function load() {
    phase = 'loading'
    try {
      await readSchema()
    } catch (err) {
      phase = forbidden(err) ? 'forbidden' : 'failed'
      return
    }
    phase = 'ready'
    if (focus) void readEngines()
    await readRemote()
  }

  async function checkAgain() {
    remoteFailed = false
    await readRemote()
    phoneCardKey++
  }

  async function setPhoneAccess(on: boolean) {
    if (remoteBusy) return
    remoteBusy = true
    remoteFailed = false
    try {
      remote = on ? await enableRemoteAccess() : await disableRemoteAccess()
    } catch (err) {
      // A refused turn-on carries the checks that failed; the blocker
      // sentence comes from them.
      if (err instanceof APIRequestError && Array.isArray(err.payload?.checks) && remote) {
        remote = { ...remote, checks: err.payload.checks as RemoteAccessResponse['checks'] }
      }
      if (!phoneAccessBlocker(remote)) remoteFailed = true
    } finally {
      remoteBusy = false
      phoneCardKey++
    }
  }

  async function readEngines() {
    try {
      codexState = (await getFocusEngines()).find((e) => e.id === 'codex-cli')?.state ?? ''
    } catch {
      codexState = ''
    }
  }

  async function saveEngine() {
    if (engineBusy || !enginePicked) return
    engineBusy = true
    engineMessage = ''
    try {
      await patchConfigValues(secondEngineUpdate(enginePicked))
      await readSchema()
      engineMessage = 'saved'
    } catch {
      engineMessage = 'saveFailed'
    } finally {
      engineBusy = false
    }
  }

  async function saveThinking() {
    if (aiBusy || !picked) return
    aiBusy = true
    aiMessage = ''
    try {
      await patchConfigValues(thinkingUpdate(values, picked))
      await readSchema()
      aiMessage = 'saved'
    } catch {
      aiMessage = 'saveFailed'
    } finally {
      aiBusy = false
    }
  }

  async function setExpert(on: boolean) {
    if (expertBusy) return
    expertBusy = true
    expertMessage = ''
    try {
      await patchConfigValues({ console_expert_mode: on })
      await readSchema()
      expertMessage = 'saved'
    } catch {
      expertMessage = 'saveFailed'
    } finally {
      expertBusy = false
    }
  }

  async function restart() {
    if (!confirming) {
      confirming = true
      return
    }
    confirming = false
    restarting = true
    restartFailed = false
    const before = { runtime_started_at: schema?.runtime_started_at, process_id: schema?.process_id }
    try {
      await restartServer()
      for (let attempt = 0; attempt < 60; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 1000))
        try {
          const now = await getConfigSchema()
          if (restarted(before, now)) {
            // The whole console starts again: expert mode is read before
            // the first screen is drawn.
            window.location.reload()
            return
          }
        } catch {
          // The server is on its way back.
        }
      }
      restartFailed = true
    } catch {
      restartFailed = true
    } finally {
      restarting = false
    }
  }

  function go(event: MouseEvent, path: string) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.button !== 0) return
    event.preventDefault()
    onNavigate(path)
  }

  function jumpTo(section: string) {
    const target = document.getElementById(`settings-${section}`)
    target?.focus({ preventScroll: true })
    target?.scrollIntoView({ block: 'start' })
  }

  onMount(() => {
    void load()
  })
</script>

<div class="settings-page" data-testid={focus ? 'focus-settings' : 'easy-settings'} data-state={phase}>
  {#if focus}<FocusNav active="settings" {onNavigate} />{/if}
  <header>
    <h1>{s.title}</h1>
    <p class="muted">{s.subtitle}</p>
  </header>

  {#if phase === 'loading'}
    <p class="muted">{s.loading}</p>
  {:else if phase === 'forbidden'}
    <p class="note" role="status" data-testid="easy-settings-not-owner">{s.notOwner}</p>
  {:else if phase === 'failed'}
    <p class="error" role="alert">{s.loadFailed}</p>
    <div><button type="button" class="btn btn-secondary btn-sm" onclick={load}>{s.retry}</button></div>
  {:else}
    <nav aria-label={s.title}>
      <button type="button" onclick={() => jumpTo('phone')}>{s.phone.title}</button>
      <button type="button" data-testid="settings-jump-ai" onclick={() => jumpTo('ai')}>{s.ai.title}</button>
      {#if focus}
        <button type="button" onclick={() => jumpTo('engine')}>{$t.focus.settings.engine.title}</button>
      {/if}
      <button type="button" onclick={() => jumpTo('expert')}>{s.expert.title}</button>
    </nav>
    {#if pending}
      <div class="restart" role="status" data-testid="easy-settings-restart">
        <span>{restarting ? s.restart.restarting : restartFailed ? s.restart.failed : s.restart.needed}</span>
        <button type="button" class="btn btn-primary btn-sm" disabled={restarting} onclick={restart} data-testid="easy-settings-restart-button">
          {confirming ? s.restart.confirm : s.restart.button}
        </button>
      </div>
    {/if}

    <section class="block" id="settings-phone" tabindex="-1" aria-labelledby="settings-phone-heading" data-testid="easy-settings-phone">
      <h2 id="settings-phone-heading">{s.phone.title}</h2>
      <p class="muted">{s.phone.body}</p>
      <div class="access" data-testid="easy-settings-access" data-access={access}>
        <span class="dot {access === 'on' ? 'on' : access === 'checking' ? '' : 'warn'}" aria-hidden="true"></span>
        <div class="access-text">
          <span>
            {#if remoteFailed}
              {s.phone.access.failed}
            {:else if (access === 'off' || access === 'renamed') && blocker}
              {s.phone.access[blocker]}
            {:else}
              {s.phone.access[access]}
            {/if}
          </span>
          {#if access === 'on' && remote?.url}
            <span class="muted small">{s.phone.address(remote.url)}</span>
          {/if}
        </div>
      </div>
      <div class="actions">
        {#if access === 'noTailscale'}
          <a class="btn btn-secondary btn-sm" href="https://tailscale.com/download" target="_blank" rel="noreferrer">{s.phone.getTailscale}</a>
        {/if}
        {#if access === 'off' && !blocker}
          <button type="button" class="btn btn-primary btn-sm" disabled={remoteBusy} onclick={() => setPhoneAccess(true)} data-testid="easy-settings-access-on">
            {remoteBusy ? s.phone.working : s.phone.turnOn}
          </button>
        {/if}
        {#if access === 'renamed' && !blocker}
          <button type="button" class="btn btn-primary btn-sm" disabled={remoteBusy} onclick={() => setPhoneAccess(true)} data-testid="easy-settings-access-fix">
            {remoteBusy ? s.phone.working : s.phone.fix}
          </button>
        {/if}
        {#if access === 'on' && remote?.desired_enabled}
          <button type="button" class="btn btn-ghost btn-sm" disabled={remoteBusy} onclick={() => setPhoneAccess(false)}>
            {remoteBusy ? s.phone.working : s.phone.turnOff}
          </button>
        {/if}
        {#if access !== 'checking'}
          <button type="button" class="btn btn-ghost btn-sm" disabled={remoteBusy} onclick={checkAgain}>{s.phone.checkAgain}</button>
        {/if}
      </div>
      {#key phoneCardKey}
        <PhonesCard vibe={!focus} />
      {/key}
    </section>

    <section class="block" id="settings-ai" tabindex="-1" aria-labelledby="settings-ai-heading" data-testid="easy-settings-ai">
      <h2 id="settings-ai-heading">{s.ai.title}</h2>
      <p class="muted" data-testid="easy-settings-engine">
        {currentChoice ? s.ai.engine(engineName(currentChoice.kind)) : s.ai.engineUnknown}
      </p>
      {#if choices.length === 0}
        <p class="muted">{s.ai.none}</p>
      {:else}
        <fieldset class="choices">
          <legend>{s.ai.choose}</legend>
          {#each choices as choice (choice.tier)}
            <label class="choice" class:picked={picked === choice.tier} data-testid="easy-settings-choice" data-tier={choice.tier}>
              <input type="radio" name="thinking" value={choice.tier} bind:group={picked} />
              <span class="choice-text">
                <strong>{s.ai.kinds[choice.tier] ?? choice.tier}</strong>
                {#if s.ai.kindHints[choice.tier]}<span class="muted small">{s.ai.kindHints[choice.tier]}</span>{/if}
                <span class="muted small mono">{s.ai.model(choice.model)}{choice.kind && choice.kind !== currentChoice?.kind ? ` · ${engineName(choice.kind)}` : ''}</span>
              </span>
            </label>
          {/each}
        </fieldset>
        <div class="actions">
          <button
            type="button"
            class="btn btn-primary btn-sm"
            disabled={aiBusy || picked === current}
            onclick={saveThinking}
            data-testid="easy-settings-ai-save"
          >
            {aiBusy ? s.ai.saving : s.ai.save}
          </button>
          {#if aiMessage}
            <span class={aiMessage === 'saved' ? 'muted' : 'error'} role="status">{aiMessage === 'saved' ? s.ai.saved : s.ai.saveFailed}</span>
          {/if}
        </div>
      {/if}
      <p class="muted small">{s.ai.more}</p>
    </section>

    {#if focus}
      {@const e = $t.focus.settings.engine}
      <section class="block" id="settings-engine" tabindex="-1" aria-labelledby="settings-engine-heading" data-testid="focus-settings-engine">
        <h2 id="settings-engine-heading">{e.title}</h2>
        <p class="muted">{e.body}</p>
        {#if codexState}<p class="muted small" data-testid="focus-settings-codex" data-state={codexState}>{e.codex[codexState] ?? e.codex.unknown}</p>{/if}
        <fieldset class="choices">
          <legend class="sr-only">{e.title}</legend>
          {#each [{ value: 'auto', label: e.auto }, ...choices.map((c) => ({ value: c.tier, label: e.tier(c.tier, engineName(c.kind)) })), { value: 'off', label: e.off }] as option (option.value)}
            <label class="choice" class:picked={enginePicked === option.value} data-testid="focus-settings-engine-choice" data-value={option.value}>
              <input type="radio" name="second-engine" value={option.value} bind:group={enginePicked} />
              <span class="choice-text">{option.label}</span>
            </label>
          {/each}
        </fieldset>
        <div class="actions">
          <button type="button" class="btn btn-primary btn-sm" disabled={engineBusy || enginePicked === secondEngineValue(schema?.values ?? {})} onclick={saveEngine} data-testid="focus-settings-engine-save">
            {engineBusy ? e.saving : e.save}
          </button>
          {#if engineMessage}
            <span class={engineMessage === 'saved' ? 'muted' : 'error'} role="status">{engineMessage === 'saved' ? e.saved : s.ai.saveFailed}</span>
          {/if}
        </div>
      </section>
    {/if}

    {#if focus}
      <FocusEngineDefaults values={schema?.values ?? {}} onSaved={readSchema} />
    {/if}

    <section class="block" id="settings-expert" tabindex="-1" aria-labelledby="settings-expert-heading" data-testid="easy-settings-expert">
      <h2 id="settings-expert-heading">{s.expert.title}</h2>
      <p class="muted">{consoleMode.expert ? s.expert.on : s.expert.body}</p>
      <div class="actions">
        {#if consoleMode.expert}
          <a class="btn btn-secondary btn-sm" href="/console" onclick={(e) => go(e, '/console')}>{s.expert.open}</a>
        {/if}
        {#if expertSaved}
          <button type="button" class="btn btn-ghost btn-sm" disabled={expertBusy} onclick={() => setExpert(false)} data-testid="easy-settings-expert-off">
            {s.expert.turnOff}
          </button>
        {:else}
          <button type="button" class="btn btn-secondary btn-sm" disabled={expertBusy} onclick={() => setExpert(true)} data-testid="easy-settings-expert-on">
            {s.expert.turnOn}
          </button>
        {/if}
        {#if expertMessage}
          <span class={expertMessage === 'saved' ? 'muted' : 'error'} role="status">
            {expertMessage === 'saved' ? s.expert.saved : s.ai.saveFailed}
          </span>
        {/if}
      </div>
    </section>
  {/if}
</div>

<style>
  nav {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  nav button {
    font: inherit;
    font-size: var(--text-sm);
    color: var(--text-secondary);
    padding: 8px 14px;
    background: var(--surface);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    cursor: pointer;
  }
  nav button:hover { color: var(--text-primary); background: var(--surface-hover); }
  .block { scroll-margin-top: var(--space-4); }
  .block:focus { border-color: var(--primary); outline: none; }
  .settings-page {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
    max-width: 880px;
    margin: 0 auto;
    padding: var(--space-6) var(--space-6) var(--space-8);
    box-sizing: border-box;
  }
  h1 {
    margin: 0;
    font-size: var(--text-2xl);
    font-weight: 600;
  }
  h2 {
    margin: 0;
    font-size: var(--text-lg);
    font-weight: 600;
  }
  header {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }
  p {
    margin: 0;
  }
  .muted {
    color: var(--text-secondary);
  }
  .small {
    font-size: var(--text-sm);
  }
  .mono {
    font-family: var(--font-mono);
  }
  .error {
    color: var(--error);
  }
  .note {
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-inset);
    color: var(--text-secondary);
  }
  .block {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-5);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background: var(--surface);
  }
  .restart {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border: 1px solid color-mix(in srgb, var(--warning) 45%, var(--border-default));
    border-radius: var(--radius-md);
    background: var(--warning-muted);
    color: var(--text-primary);
  }
  .access {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
  }
  .access-text {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .dot {
    flex: none;
    width: 8px;
    height: 8px;
    margin-top: 7px;
    border-radius: 50%;
    background: var(--text-ghost);
  }
  .dot.on {
    background: var(--primary);
  }
  .dot.warn {
    background: var(--warning);
  }
  .actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .choices {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    border: 0;
  }
  legend {
    margin-bottom: var(--space-2);
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }
  .choice {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    cursor: pointer;
  }
  .choice.picked {
    border-color: var(--primary);
    background: rgba(var(--primary-rgb), 0.06);
  }
  .choice input {
    margin-top: 3px;
  }
  .choice-text {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .block :global(.phones-card) {
    margin-top: var(--space-2);
  }
  @media (max-width: 640px) {
    .settings-page {
      padding: 6px 0 20px;
    }
    .block {
      padding: var(--space-4);
    }
  }
</style>
