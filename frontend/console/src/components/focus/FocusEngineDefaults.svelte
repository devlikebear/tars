<script lang="ts">
  // The default engines (focus v3, wireframe screen 09 "role defaults"):
  // which engine new development tasks and new chats start on —
  // focus.engine_defaults.dev / .chat, written through the config API. A
  // task or chat made earlier keeps the engine it was made with. Auto is
  // the tiers.
  import { onMount } from 'svelte'
  import { t } from '../../i18n'
  import { listFocusEngines, patchConfigValues } from '../../lib/api'
  import { defaultsUpdate, engineOptions } from '../../lib/focusEngine'
  import type { FocusEngineList } from '../../lib/types'

  interface Props {
    // values is the config as the file says now.
    values: Record<string, unknown>
    onSaved: () => Promise<void> | void
  }

  let { values, onSaved }: Props = $props()

  let list = $state<FocusEngineList | null>(null)
  let loadFailed = $state(false)
  let dev = $state('auto')
  let chat = $state('auto')
  let limitHandoff = $state(false)
  let busy = $state(false)
  let message = $state<'' | 'saved' | 'saveFailed'>('')

  const saved = $derived({ dev: String(values.focus_engine_dev ?? '') || 'auto', chat: String(values.focus_engine_chat ?? '') || 'auto', limit: values.focus_limit_handoff_enabled === true })
  const lt = $derived($t.focusEngine.limit)
  const options = $derived(engineOptions(list?.engines ?? [], $t.focusEngine))
  const d = $derived($t.focusEngine.defaults)

  onMount(async () => {
    dev = saved.dev
    chat = saved.chat
    limitHandoff = saved.limit
    try {
      list = await listFocusEngines()
    } catch {
      loadFailed = true
    }
  })

  async function save() {
    if (busy) return
    busy = true
    message = ''
    try {
      await patchConfigValues(defaultsUpdate(dev, chat, limitHandoff))
      await onSaved()
      message = 'saved'
    } catch {
      message = 'saveFailed'
    } finally {
      busy = false
    }
  }

  function problem(role: 'dev' | 'chat'): string {
    const reason = list?.default_problems?.[role]
    return reason ? d.problem($t.focusEngine.reasons[reason] ?? reason) : ''
  }
</script>

<section class="block" id="settings-engine-defaults" tabindex="-1" aria-labelledby="settings-engine-defaults-heading" data-testid="focus-settings-engine-defaults">
  <h2 id="settings-engine-defaults-heading">{d.title}</h2>
  <p class="muted">{d.body}</p>
  {#if loadFailed}
    <p class="error" role="alert">{d.saveFailed}</p>
  {:else}
    {#each [{ role: 'dev' as const, label: d.dev }, { role: 'chat' as const, label: d.chat }] as row (row.role)}
      <div class="row">
        <label class="label" for="focus-engine-default-{row.role}">{row.label}</label>
        {#if row.role === 'dev'}
          <select id="focus-engine-default-dev" bind:value={dev} disabled={busy || !list} data-testid="focus-engine-default-dev">
            <option value="auto">{$t.focusEngine.auto}</option>
            {#each options as o (o.ref)}<option value={o.ref} disabled={o.disabled}>{o.text}</option>{/each}
          </select>
        {:else}
          <select id="focus-engine-default-chat" bind:value={chat} disabled={busy || !list} data-testid="focus-engine-default-chat">
            <option value="auto">{$t.focusEngine.auto}</option>
            {#each options as o (o.ref)}<option value={o.ref} disabled={o.disabled}>{o.text}</option>{/each}
          </select>
        {/if}
      </div>
      {#if problem(row.role)}<p class="error small" data-testid="focus-engine-default-problem-{row.role}">{problem(row.role)}</p>{/if}
    {/each}
    <h3>{lt.title}</h3>
    <label class="check">
      <input type="checkbox" bind:checked={limitHandoff} disabled={busy || !list} data-testid="focus-engine-limit-handoff" />
      {lt.enabled}
    </label>
    <p class="muted small">{lt.hint}</p>
    <div class="actions">
      <button type="button" class="btn btn-primary btn-sm" disabled={busy || !list || (dev === saved.dev && chat === saved.chat && limitHandoff === saved.limit)} onclick={() => void save()} data-testid="focus-engine-defaults-save">
        {busy ? d.saving : d.save}
      </button>
      {#if message}
        <span class={message === 'saved' ? 'muted' : 'error'} role="status">{message === 'saved' ? d.saved : d.saveFailed}</span>
      {/if}
    </div>
  {/if}
</section>

<style>
  /* The settings screen's block, which its scoped styles do not reach. */
  .block {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-5);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background: var(--surface);
    scroll-margin-top: var(--space-4);
  }
  .block:focus { border-color: var(--primary); outline: none; }
  h2 { margin: 0; font-size: var(--text-lg); font-weight: 600; }
  h3 { margin: var(--space-2) 0 0; font-size: var(--text-base); font-weight: 600; }
  .check { display: flex; align-items: center; gap: var(--space-2); font-size: var(--text-sm); }
  p { margin: 0; }
  .row { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
  .row .label { min-width: 10rem; }
  .row select { min-width: 0; max-width: 100%; }
  .actions { display: flex; align-items: center; flex-wrap: wrap; gap: var(--space-2); }
  .muted { color: var(--text-secondary); }
  .error { color: var(--error); }
  .small { font-size: var(--text-sm); }
</style>
