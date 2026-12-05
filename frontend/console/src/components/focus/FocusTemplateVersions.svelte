<script lang="ts">
  // A template's versions with the numbers of the tasks that ran each
  // (GET /v1/focus/templates/{id}/versions), and going back to one
  // (POST …/versions/{n}/restore) with an inline confirm.
  import { onMount } from 'svelte'
  import { t } from '../../i18n'
  import { getFocusTemplateVersions, restoreFocusTemplateVersion } from '../../lib/api'
  import { APIRequestError } from '../../lib/api/client'
  import { focusBotChangeText, focusTemplateBotError } from '../../lib/focusTemplateEdit'
  import { canRestoreVersion, versionLabel, versionOrigin, versionStatsText } from '../../lib/focusTemplateVersions'
  import type { FocusBotChange, FocusTemplateVersions } from '../../lib/types'

  interface Props {
    id: string
    onRestored: () => void
  }

  let { id, onRestored }: Props = $props()

  let data = $state<FocusTemplateVersions | null>(null)
  let loadError = $state('')
  let confirming = $state(0)
  let restoring = $state(false)
  let restoreError = $state('')
  let restoredText = $state('')
  // Bot changes the server asked to confirm before going back.
  let botChanges = $state<FocusBotChange[]>([])
  let baseVersion = $state('')

  let s = $derived($t.focus.templateEditor.versions)

  async function load() {
    try {
      data = await getFocusTemplateVersions(id)
      loadError = ''
    } catch (err) {
      loadError = err instanceof Error ? err.message : String(err)
    }
  }

  onMount(() => {
    void load()
  })

  function ask(n: number) {
    confirming = n
    restoreError = ''
    restoredText = ''
    botChanges = []
    baseVersion = ''
  }

  async function restore(n: number) {
    restoring = true
    restoreError = ''
    try {
      const out = await restoreFocusTemplateVersion(id, n, botChanges.length ? { bot_changes: botChanges, base_version: baseVersion } : undefined)
      restoredText = s.restored(n, out.version.n)
      confirming = 0
      botChanges = []
      await load()
      onRestored()
    } catch (err) {
      const payload = err instanceof APIRequestError ? err.payload : undefined
      if (payload?.code === 'bot_changes_unconfirmed' && payload.bot_changes?.length) {
        botChanges = payload.bot_changes
        baseVersion = payload.base_version ?? ''
      } else {
        const text = focusTemplateBotError(payload?.code, $t.focus.templateEditor.bots) ?? (err instanceof Error ? err.message : String(err))
        restoreError = s.restoreFailed(text)
      }
    } finally {
      restoring = false
    }
  }
</script>

<div class="versions-panel" data-testid="focus-templates-versions">
  {#if loadError}
    <p class="banner error">{s.loadFailed(loadError)}</p>
  {:else if !data}
    <p class="hint">{s.loading}</p>
  {:else}
    {#if data.builtin}<p class="hint">{s.builtinNote}</p>{/if}
    {#if data.versions.length === 0}
      <p class="hint" data-testid="focus-templates-versions-none">{s.none}</p>
    {/if}
    {#if restoredText}<p class="banner success" data-testid="focus-templates-restored">{restoredText}</p>{/if}
    {#if restoreError}<p class="banner error" data-testid="focus-templates-restore-error">{restoreError}</p>{/if}
    <ul class="versions-list">
      {#each data.versions as v, i (`${v.n}-${v.hash ?? ''}-${i}`)}
        <li class="version-row" data-testid="focus-templates-version" data-version={v.n}>
          <div class="version-main">
            <span class="version-name mono">{versionLabel(v, data.builtin, s)}</span>
            {#if v.current}<span class="badge badge-accent">{s.current}</span>{/if}
            {#if versionOrigin(v, s)}<span class="hint">{versionOrigin(v, s)}</span>{/if}
          </div>
          <p class="version-stats" data-testid="focus-templates-version-stats">{versionStatsText(v.stats, s)}</p>
          {#if canRestoreVersion(v, data.builtin)}
            {#if confirming === v.n}
              <div class="confirm-restore">
                <span class="hint">{s.restoreConfirm(v.n)}</span>
                {#each botChanges as change (change.stage)}
                  <span class="hint" data-testid="focus-templates-restore-bot" data-content>
                    {focusBotChangeText(change, change.stage, $t.focus.templateEditor.bots)}
                  </span>
                {/each}
                <button type="button" class="btn btn-ghost btn-sm" onclick={() => { confirming = 0 }} disabled={restoring}>{$t.focus.templateEditor.cancel}</button>
                <button type="button" class="btn btn-primary btn-sm" onclick={() => void restore(v.n)} disabled={restoring} data-testid="focus-templates-confirm-restore">
                  {botChanges.length ? s.confirmRestoreBots : s.confirmRestore}
                </button>
              </div>
            {:else}
              <button type="button" class="btn btn-ghost btn-sm" onclick={() => ask(v.n)} data-testid="focus-templates-restore">{s.restore}</button>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .versions-panel {
    margin-top: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface);
  }
  .versions-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .version-row + .version-row {
    border-top: 1px solid var(--border-subtle);
    padding-top: var(--space-2);
  }
  .version-main {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-wrap: wrap;
  }
  .version-stats {
    margin: 2px 0 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }
  .confirm-restore {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin-top: 4px;
  }
  .banner {
    margin: 0 0 var(--space-2);
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }
  .banner.error {
    background: var(--error-muted);
    color: var(--error);
  }
  .banner.success {
    background: var(--success-muted);
    color: var(--success);
  }
  .hint {
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }
</style>
