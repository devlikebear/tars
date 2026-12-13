<script lang="ts">
  // The focus board's first run (docs/decisions/focus-first-autonomy.md §2):
  // what a new install still needs before a task can run, one step at a
  // time — choose an AI, install its program, sign in to it, then GitHub,
  // which is optional. Which step shows is lib/focusSetup's setupView over
  // the server's facts; this screen decides nothing. It reads the facts
  // again every few seconds, so finishing a step outside TARS (installing,
  // signing in) is enough to move on.
  //
  // Choosing sets Claude Code up on every tier through the easy setup route
  // (POST /v1/admin/setup/easy), which restarts the server; the page then
  // loads again. The wizard stays one click away for any other AI.
  import { onDestroy, onMount } from 'svelte'
  import { t } from '../../i18n'
  import { restartServer } from '../../lib/api/config'
  import { getEasyReadiness, openSignInWindow, setUpEasy } from '../../lib/api/easy'
  import { getFocusChecks } from '../../lib/api/focus'
  import { getHealthz } from '../../lib/api/system'
  import { START_COMMANDS, engineName, runEasySetup, startPollMs, type EasyReadiness, type EasySetupResult } from '../../lib/easy'
  import { offersSignInWindow, pressSignIn } from '../../lib/easySignIn'
  import {
    GH_INSTALL_URL,
    GH_SIGN_IN_COMMAND,
    SETUP_KEYS,
    SETUP_STEPS,
    claudeInstallCommand,
    ghInstallCommand,
    ghStateOf,
    restartForEngine,
    serverOS,
    setSetupFlag,
    setupShell,
    setupFlag,
    setupSteps,
    setupView,
    type GhState,
    type RestartResult,
  } from '../../lib/focusSetup'

  let {
    needsSetup = false,
    setupOnly = false,
    onNavigate,
    onDone,
  }: {
    // /v1/healthz: nothing is set up yet.
    needsSetup?: boolean
    // /v1/healthz: the server runs without an engine.
    setupOnly?: boolean
    onNavigate: (path: string) => void
    // Nothing is left to set up: the board takes over.
    onDone?: () => void
  } = $props()

  const plansURL = 'https://claude.ai/upgrade'
  const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))
  const local = typeof localStorage === 'undefined' ? null : localStorage
  const session = typeof sessionStorage === 'undefined' ? null : sessionStorage

  let readiness = $state<EasyReadiness | null>(null)
  let gh = $state<GhState | null>(null)
  let ghLater = $state(setupFlag(local, SETUP_KEYS.ghLater))
  const restarted = setupFlag(session, SETUP_KEYS.restarted)

  let view = $derived(setupView({ needsSetup, setupOnly, readiness, gh, ghLater, restarted }))
  let steps = $derived(setupSteps(view))
  let name = $derived(engineName(readiness?.engine_kind))
  let claude = $derived((readiness?.engine_kind ?? 'claude-code-cli') === 'claude-code-cli')

  // Choosing.
  let choosing = $state<EasySetupResult | 'idle' | 'working'>('idle')
  async function choose() {
    choosing = 'working'
    choosing = await runEasySetup({ setUp: setUpEasy, health: getHealthz, sleep })
    // The whole console starts again with TARS set up.
    if (choosing === 'ready') window.location.reload()
  }

  // Reading the facts. Each is kept when a read fails: a server that is
  // restarting answers nothing for a moment.
  let checkingGh = $state(false)
  async function read(fresh = false) {
    if (needsSetup) return
    try {
      readiness = await getEasyReadiness()
    } catch {
      // Kept as it was.
    }
    try {
      gh = ghStateOf(await getFocusChecks(fresh))
    } catch {
      // A server that cannot say never stops the person.
      gh = gh ?? 'unknown'
    }
  }
  async function checkGh() {
    checkingGh = true
    await read(true)
    checkingGh = false
  }

  let timer: ReturnType<typeof setInterval> | undefined
  onMount(() => {
    void read()
    // gh is read fresh while its step is the one on screen: signing in
    // outside TARS moves it on.
    timer = setInterval(() => void read(view === 'github'), startPollMs)
  })
  onDestroy(() => {
    clearInterval(timer)
    clearTimeout(waitTimer)
  })

  // Starting the server again once the AI's program is there.
  let restart = $state<RestartResult | 'idle' | 'working'>('idle')
  $effect(() => {
    if (view !== 'restart' || restart !== 'idle') return
    restart = 'working'
    setSetupFlag(session, SETUP_KEYS.restarted, true)
    void restartForEngine({ restart: restartServer, health: getHealthz, sleep }).then((result) => {
      restart = result
      // Whatever it came to, the page reads the server anew: with an
      // engine the setup goes on, without one it says so (stuck).
      if (result !== 'failed') window.location.reload()
    })
  })

  // Done: the flags of this run are dropped and the board takes over.
  $effect(() => {
    if (view !== 'done') return
    setSetupFlag(session, SETUP_KEYS.restarted, false)
    onDone?.()
  })

  // Signing in.
  let canOpenWindow = $derived(!!readiness && offersSignInWindow(readiness, window.self !== window.top))
  let signIn = $state<'idle' | 'opening' | 'opened' | 'failed'>('idle')
  let waiting = $state(false)
  let waitTimer: ReturnType<typeof setTimeout> | undefined
  async function openWindow() {
    if (signIn === 'opening' || waiting) return
    signIn = 'opening'
    const press = await pressSignIn(openSignInWindow)
    if (press.state === 'opened') {
      waiting = true
      waitTimer = setTimeout(() => (waiting = false), press.waitMs)
    }
    signIn = press.state === 'notNeeded' ? 'idle' : press.state
    if (press.state === 'notNeeded') void read()
  }

  function later() {
    setSetupFlag(local, SETUP_KEYS.ghLater, true)
    ghLater = true
  }

  // The commands are for the computer TARS runs on (the readiness answer's
  // os), which may not be the one showing this page.
  let os = $derived(serverOS(readiness, typeof navigator === 'undefined' ? '' : navigator.userAgent))
  let shell = $derived(setupShell(os))
  let shellName = $derived($t.focus.setup.shells[shell])
  let ghInstall = $derived(ghInstallCommand(os))

  let copied = $state('')
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text)
      copied = text
      setTimeout(() => {
        if (copied === text) copied = ''
      }, 2000)
    } catch {
      // The command is on screen to copy by hand.
    }
  }

  const wizard = () => onNavigate(needsSetup ? '/console/onboarding' : '/console/onboarding?reentry=1')
</script>

{#snippet command(text: string)}
  <div class="command">
    <span class="shell" data-testid="focus-setup-shell" data-shell={shell}>{shellName}</span>
    <code data-testid="focus-setup-command">{text}</code>
    <button type="button" class="btn btn-secondary btn-sm" onclick={() => copy(text)}>
      {copied === text ? $t.focus.setup.copied : $t.focus.setup.copy}
    </button>
  </div>
{/snippet}

{#snippet watching(text: string)}
  <p class="line"><span class="dot" aria-hidden="true"></span>{text}</p>
{/snippet}

<div class="focus-setup" data-testid="focus-setup" data-view={view} data-state={choosing}>
  <ol class="steps" aria-label={$t.focus.setup.title}>
    {#each SETUP_STEPS as step, i (step)}
      <li class={steps[step]} aria-current={steps[step] === 'now' ? 'step' : undefined} data-testid="focus-setup-step" data-step={step} data-step-state={steps[step]}>
        <span class="n" aria-hidden="true">{steps[step] === 'done' ? '✓' : i + 1}</span>
        <span>{step === 'install' ? $t.focus.setup.steps.install(name) : $t.focus.setup.steps[step]}</span>
        {#if steps[step] === 'done'}<span class="sr-only">{$t.focus.setup.stepDone}</span>{/if}
      </li>
    {/each}
  </ol>

  <div class="panel" aria-live="polite">
    {#if view === 'choose'}
      <h1 class="observatory">{$t.focus.setup.choose.title}</h1>
      {#if choosing === 'working' || choosing === 'ready'}
        {@render watching($t.focus.setup.working)}
      {:else}
        <p class="muted">{$t.focus.setup.choose.body}</p>
        {#if choosing === 'failed' || choosing === 'timeout'}
          <p class="error" role="alert">{choosing === 'timeout' ? $t.focus.setup.timeout : $t.focus.setup.failed}</p>
        {/if}
        <div class="choices">
          <section class="choice picked">
            <span class="eyebrow">{$t.focus.setup.choose.recommended}</span>
            <h2>Claude Code</h2>
            <p class="muted">{$t.focus.setup.choose.claudeBody}</p>
            <button type="button" class="btn btn-primary" onclick={choose} data-testid="focus-setup-claude">
              {choosing === 'idle' ? $t.focus.setup.useClaudeCode : $t.focus.setup.retry}
            </button>
          </section>
          <section class="choice">
            <span class="eyebrow quiet">{$t.focus.setup.choose.otherEyebrow}</span>
            <h2>{$t.focus.setup.choose.otherTitle}</h2>
            <p class="muted">{$t.focus.setup.choose.otherBody}</p>
            <button type="button" class="btn btn-secondary" onclick={wizard} data-testid="focus-setup-wizard">{$t.focus.setup.byHand}</button>
          </section>
        </div>
      {/if}
    {:else if view === 'install'}
      <h1>{$t.focus.setup.install.title(name)}</h1>
      {#if claude}
        <p class="muted">{$t.focus.setup.install.body(shellName)}</p>
        {#if shell === 'powershell'}<p class="muted small">{$t.focus.setup.install.powershellHint}</p>{/if}
        {@render command(claudeInstallCommand(os))}
        <p class="muted small">
          {$t.focus.setup.install.plan}
          <a href={plansURL} target="_blank" rel="noopener noreferrer">{$t.focus.setup.install.planLink}</a>
        </p>
      {:else}
        <p class="muted">{$t.focus.setup.install.other(name)}</p>
      {/if}
      <div class="actions">
        <button type="button" class="btn btn-secondary" onclick={wizard} data-testid="focus-setup-wizard">{$t.focus.setup.byHand}</button>
      </div>
      {@render watching($t.focus.setup.install.waiting)}
    {:else if view === 'signIn'}
      <h1>{$t.focus.setup.signIn.title(name)}</h1>
      {#if canOpenWindow}
        <p class="muted">{$t.focus.setup.signIn.body}</p>
        <div class="actions">
          <button type="button" class="btn btn-primary" disabled={signIn === 'opening' || waiting} onclick={openWindow} data-testid="focus-setup-sign-in">
            {signIn === 'opening' ? $t.focus.setup.signIn.opening : signIn === 'opened' ? $t.focus.setup.signIn.again : $t.focus.setup.signIn.open}
          </button>
          <button type="button" class="btn btn-secondary" onclick={wizard} data-testid="focus-setup-wizard">{$t.focus.setup.byHand}</button>
        </div>
        {#if signIn === 'opened'}<p class="muted" data-testid="focus-setup-sign-in-opened">{$t.focus.setup.signIn.opened}</p>{/if}
        {#if signIn === 'failed'}
          <p class="error" role="alert">{$t.focus.setup.signIn.failed(shellName)}</p>
          {@render command(START_COMMANDS.signIn)}
        {/if}
      {:else}
        <p class="muted">{$t.focus.setup.signIn.bodyByHand(shellName)}</p>
        {@render command(START_COMMANDS.signIn)}
        <div class="actions">
          <button type="button" class="btn btn-secondary" onclick={wizard} data-testid="focus-setup-wizard">{$t.focus.setup.byHand}</button>
        </div>
      {/if}
      <p class="note">{$t.focus.setup.signIn.note}</p>
      {@render watching($t.focus.setup.signIn.waiting)}
    {:else if view === 'restart'}
      <h1>{$t.focus.setup.restart.title}</h1>
      {#if restart === 'failed'}
        <p class="error" role="alert">{$t.focus.setup.restart.failed}</p>
      {:else}
        {@render watching($t.focus.setup.restart.body)}
      {/if}
    {:else if view === 'stuck'}
      <h1>{$t.focus.setup.stuck.title}</h1>
      <p class="muted">{$t.focus.setup.stuck.body}</p>
      <div class="actions">
        <button type="button" class="btn btn-primary" onclick={wizard} data-testid="focus-setup-wizard">{$t.focus.setup.stuck.open}</button>
      </div>
    {:else if view === 'github'}
      <h1>{$t.focus.setup.github.title}</h1>
      <p class="muted">{$t.focus.setup.github.body}</p>
      <p class="fact" data-testid="focus-setup-gh" data-gh={gh}>
        <span class="ring" aria-hidden="true"></span>
        {gh === 'missing' ? $t.focus.setup.github.missing : $t.focus.setup.github.signedOut}
      </p>
      {#if gh === 'missing'}
        <p class="muted small">{$t.focus.setup.github.install}</p>
        {#if ghInstall}
          {@render command(ghInstall)}
        {:else}
          <a href={GH_INSTALL_URL} target="_blank" rel="noopener noreferrer">{$t.focus.setup.github.installLink}</a>
        {/if}
        {#if shell === 'powershell'}<p class="muted small">{$t.focus.setup.github.newWindow}</p>{/if}
        <p class="muted small">{$t.focus.setup.github.thenSignIn}</p>
      {/if}
      {@render command(GH_SIGN_IN_COMMAND)}
      <div class="actions">
        <button type="button" class="btn btn-primary" disabled={checkingGh} onclick={checkGh} data-testid="focus-setup-gh-check">
          {checkingGh ? $t.focus.setup.github.checking : $t.focus.setup.github.check}
        </button>
        <button type="button" class="btn btn-secondary" onclick={later} data-testid="focus-setup-gh-later">{$t.focus.setup.github.later}</button>
      </div>
    {:else}
      <h1>{$t.focus.setup.title}</h1>
      {@render watching($t.focus.setup.checking)}
    {/if}
  </div>
</div>

<style>
  .focus-setup {
    max-width: 880px;
    margin: 0 auto;
    padding: var(--space-8) var(--space-6);
    display: flex;
    flex-direction: column;
    gap: var(--space-8);
  }
  .steps {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: var(--space-3);
  }
  .steps li {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding-top: var(--space-2);
    border-top: 3px solid var(--border-strong);
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }
  .steps li.done,
  .steps li.now {
    border-top-color: var(--primary);
  }
  .steps li.done {
    color: var(--text-primary);
  }
  .steps li.now {
    color: var(--text-primary);
    font-weight: 600;
  }
  .steps .n {
    font-family: var(--font-mono);
    color: var(--text-tertiary, var(--text-secondary));
  }
  .steps li.done .n,
  .steps li.now .n {
    color: var(--primary-text);
  }
  .panel {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    width: 100%;
  }
  h1.observatory {
    padding: 48px 42% 48px 30px;
    color: white;
    text-shadow: 0 1px 8px #090b19;
  }
  @media (max-width: 640px) {
    h1.observatory { padding: 24px 24% 24px 20px; font-size: 23px; }
  }
  h1 {
    font-size: var(--text-2xl);
    font-weight: 600;
    margin: 0;
  }
  h2 {
    font-size: var(--text-lg);
    font-weight: 600;
    margin: 0;
  }
  p {
    margin: 0;
  }
  .muted {
    color: var(--text-secondary);
    line-height: 1.6;
  }
  .small {
    font-size: var(--text-sm);
  }
  .choices {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-4);
  }
  .choice {
    background: var(--surface);
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-3);
    padding: var(--space-5);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
  }
  .choice.picked {
    border-color: var(--primary);
    background: var(--surface-elevated);
  }
  .choice .btn {
    margin-top: auto;
  }
  .eyebrow {
    font-size: var(--text-xs);
    font-weight: 600;
    letter-spacing: 0.08em;
    color: var(--primary-text);
  }
  .eyebrow.quiet {
    color: var(--text-secondary);
  }
  .command {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-3) var(--space-3) var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
    background: var(--surface-inset);
  }
  .command .shell {
    flex: none;
    padding: 2px var(--space-2);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    font-size: var(--text-xs);
    color: var(--text-secondary);
    white-space: nowrap;
  }
  .command code {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    color: var(--primary-text);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    color: var(--text-secondary);
  }
  .dot {
    flex: none;
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--primary);
    animation: pulse 1.4s ease-in-out infinite;
  }
  .fact {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
    background: var(--surface-elevated);
  }
  .ring {
    flex: none;
    width: 14px;
    height: 14px;
    border-radius: 50%;
    border: 2px solid var(--warning);
    box-sizing: border-box;
  }
  .note {
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    color: var(--text-secondary);
    font-size: var(--text-sm);
    line-height: 1.6;
  }
  .error {
    color: var(--error);
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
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
  @media (max-width: 640px) {
    .steps {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .choices {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
