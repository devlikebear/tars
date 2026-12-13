<script lang="ts">
  // The engine of this task only (focus v3, wireframe screen 09): the
  // engine it runs on now, the next one to hand it to at the next stage,
  // and what became of the last handoff. Handing it to another company's
  // engine asks first, naming what is sent and to whom. The server decides
  // when the switch happens; nothing here starts one.
  import { onMount } from 'svelte'
  import { t } from '../../i18n'
  import { APIRequestError, cancelFocusEngine, listFocusEngines, reserveFocusEngine } from '../../lib/api'
  import { consentOf, currentEngine, engineGen, engineName, engineOptions, newRequestId, reservationLine, reserveErrorText, vendorName, type EngineConsent } from '../../lib/focusEngine'
  import type { FocusEngine, FocusPipeline } from '../../lib/types'

  interface Props {
    sessionId: string
    pipeline: FocusPipeline
    onChanged: () => void
    onClose: () => void
  }

  let { sessionId, pipeline, onChanged, onClose }: Props = $props()

  let engines = $state<FocusEngine[]>([])
  let loadError = $state('')
  let picked = $state('')
  let busy = $state(false)
  let error = $state('')
  let consent = $state<EngineConsent | null>(null)
  // One request id per reservation attempt: sent again unchanged after
  // consent, so the server sees the same request.
  let requestId = ''

  const current = $derived(currentEngine(pipeline))
  const reservation = $derived(pipeline.engine_reservation)
  const pending = $derived(reservation?.state === 'reserved')
  const options = $derived(engineOptions(engines, $t.focusEngine))
  const nowName = $derived(current ? engineName(engines, current) : $t.focusEngine.auto)
  const line = $derived(reservation ? reservationLine(reservation, nowName, engineName(engines, reservation.to), $t.focusEngine) : '')

  onMount(async () => {
    try {
      engines = (await listFocusEngines()).engines ?? []
      picked = engines.find((e) => e.selectable && e.ref !== current)?.ref ?? ''
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err)
    }
  })

  async function reserve(withConsent = false) {
    if (busy || !picked) return
    busy = true
    error = ''
    if (!withConsent) requestId = newRequestId()
    try {
      await reserveFocusEngine(sessionId, { request_id: requestId, expect_gen: engineGen(pipeline), to: picked, consent: withConsent })
      consent = null
      onChanged()
    } catch (err) {
      if (err instanceof APIRequestError) {
        const ask = consentOf(err.status, err.payload as Record<string, unknown> | undefined)
        if (ask) {
          consent = ask
        } else {
          error = reserveErrorText(err.status, err.payload?.code as string | undefined, err.message, $t.focusEngine)
          onChanged()
        }
      } else {
        error = reserveErrorText(0, undefined, err instanceof Error ? err.message : String(err), $t.focusEngine)
      }
    } finally {
      busy = false
    }
  }

  async function cancel() {
    if (busy || !reservation) return
    busy = true
    error = ''
    try {
      await cancelFocusEngine(sessionId, reservation.request_id)
    } catch (err) {
      error = err instanceof APIRequestError
        ? reserveErrorText(err.status, err.payload?.code as string | undefined, err.message, $t.focusEngine)
        : String(err)
    } finally {
      busy = false
      onChanged()
    }
  }
</script>

<section class="engine-panel" aria-labelledby="focus-engine-title" data-testid="focus-engine-panel">
  <div class="head">
    <h3 id="focus-engine-title">{$t.focusEngine.title}</h3>
    <button type="button" class="btn btn-ghost btn-sm" onclick={onClose} data-testid="focus-engine-close">{$t.focusEngine.close}</button>
  </div>
  <p class="now" data-testid="focus-engine-now">{$t.focusEngine.now(nowName)}</p>
  {#if loadError}
    <p class="error" role="alert">{loadError}</p>
  {:else}
    <div class="row">
      <label class="label" for="focus-engine-next">{$t.focusEngine.next}</label>
      <select id="focus-engine-next" bind:value={picked} disabled={pending || busy} data-testid="focus-engine-select">
        {#each options as o (o.ref)}
          <option value={o.ref} disabled={o.disabled || o.ref === current}>{o.text}</option>
        {/each}
      </select>
    </div>
    <p class="muted small">{$t.focusEngine.note}</p>
    <div class="actions">
      <button type="button" class="btn btn-primary btn-sm" disabled={busy || pending || !picked || picked === current} onclick={() => void reserve()} data-testid="focus-engine-reserve">
        {busy && !pending ? $t.focusEngine.reserving : $t.focusEngine.reserve}
      </button>
      {#if pending}
        <button type="button" class="btn btn-secondary btn-sm" disabled={busy} onclick={() => void cancel()} data-testid="focus-engine-cancel">{$t.focusEngine.cancel}</button>
      {/if}
    </div>
  {/if}
  {#if line}<p class="status" role="status" data-testid="focus-engine-status" data-state={reservation?.state}>{line}</p>{/if}
  {#if error}<p class="error" role="alert" data-testid="focus-engine-error">{error}</p>{/if}

  {#if consent}
    {@const c = $t.focusEngine.consent}
    <div class="consent" role="dialog" aria-modal="false" aria-labelledby="focus-engine-consent-title" data-testid="focus-engine-consent">
      <h4 id="focus-engine-consent-title">{c.title(vendorName(consent.toVendor, $t.focusEngine))}</h4>
      <p>{c.body}</p>
      <ul>
        {#each consent.sends as item (item)}<li>{c.sends[item] ?? item}</li>{/each}
      </ul>
      <div class="actions">
        <button type="button" class="btn btn-primary btn-sm" disabled={busy} onclick={() => void reserve(true)} data-testid="focus-engine-consent-confirm">{c.confirm}</button>
        <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => { consent = null }} data-testid="focus-engine-consent-back">{c.back}</button>
      </div>
    </div>
  {/if}
</section>

<style>
  .engine-panel {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
  }
  .head { display: flex; align-items: center; justify-content: space-between; gap: var(--space-2); }
  h3 { margin: 0; font-size: var(--text-sm); }
  h4 { margin: 0; font-size: var(--text-sm); }
  .now { margin: 0; font-size: var(--text-sm); color: var(--text-secondary); overflow-wrap: anywhere; }
  .row { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
  .row select { min-width: 0; max-width: 100%; }
  .actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
  .muted { margin: 0; color: var(--text-tertiary); }
  .small { font-size: var(--text-xs); }
  .status { margin: 0; font-size: var(--text-sm); color: var(--text-primary); }
  .error { margin: 0; font-size: var(--text-sm); color: var(--error); }
  .consent {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3);
    border: 1px solid color-mix(in srgb, var(--warning) 55%, var(--border-subtle));
    border-radius: var(--radius-md);
  }
  .consent p, .consent ul { margin: 0; font-size: var(--text-sm); }
  .consent ul { padding-left: var(--space-4); }
</style>
