<script lang="ts">
  // The focus board's first run (docs/decisions/focus-first-autonomy.md §2):
  // TARS has no AI set up yet. One button sets Claude Code up on every tier
  // through the easy setup route (POST /v1/admin/setup/easy), which restarts
  // the server; the page then loads again, set up. The wizard stays one
  // click away for any other provider.
  import { t } from '../../i18n'
  import { setUpEasy } from '../../lib/api/easy'
  import { getHealthz } from '../../lib/api/system'
  import { runEasySetup, type EasySetupResult } from '../../lib/easy'

  let { onNavigate }: { onNavigate: (path: string) => void } = $props()

  let result = $state<EasySetupResult | 'idle' | 'working'>('idle')

  async function run() {
    result = 'working'
    result = await runEasySetup({
      setUp: setUpEasy,
      health: getHealthz,
      sleep: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
    })
    // The whole console starts again with TARS set up.
    if (result === 'ready') window.location.reload()
  }
</script>

<div class="focus-setup" data-testid="focus-setup" data-state={result}>
  <h1>{$t.focus.setup.title}</h1>
  {#if result === 'working' || result === 'ready'}
    <p class="line"><span class="dot"></span>{$t.focus.setup.working}</p>
  {:else}
    <p class="muted">{$t.focus.setup.body}</p>
    {#if result === 'failed' || result === 'timeout'}
      <p class="error" role="alert">{result === 'timeout' ? $t.focus.setup.timeout : $t.focus.setup.failed}</p>
    {/if}
    <div class="actions">
      <button type="button" class="btn btn-primary" onclick={run} data-testid="focus-setup-claude">
        {result === 'idle' ? $t.focus.setup.useClaudeCode : $t.focus.setup.retry}
      </button>
      <button type="button" class="btn btn-ghost" onclick={() => onNavigate('/console/onboarding')} data-testid="focus-setup-wizard">{$t.focus.setup.byHand}</button>
    </div>
  {/if}
</div>

<style>
  .focus-setup {
    max-width: 880px;
    margin: 0 auto;
    padding: var(--space-8) var(--space-6);
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  h1 {
    font-size: var(--text-2xl);
    font-weight: 600;
    margin: 0;
  }
  .muted {
    color: var(--text-secondary);
    margin: 0;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    color: var(--text-secondary);
    margin: 0;
  }
  .dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--primary);
    animation: pulse 1.4s ease-in-out infinite;
  }
  .error {
    color: var(--error);
    margin: 0;
  }
  .actions {
    display: flex;
    gap: var(--space-3);
  }
  @keyframes pulse {
    50% {
      opacity: 0.3;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .dot {
      animation: none;
    }
  }
</style>
