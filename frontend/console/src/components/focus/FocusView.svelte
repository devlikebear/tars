<script lang="ts">
  // The /console/focus route: the focus home, or one session's pipeline
  // screen, the release train, the template editor or the settings; while the server needs setup, the setup
  // panel. Loaded lazily (lib/routeComponents.ts).
  import FocusHome from './FocusHome.svelte'
  import FocusPipeline from './FocusPipeline.svelte'
  import FocusChat from './FocusChat.svelte'
  import FocusReleaseTrain from './FocusReleaseTrain.svelte'
  import FocusTemplates from './FocusTemplates.svelte'
  import FocusMemory from './FocusMemory.svelte'
  import FocusSetup from './FocusSetup.svelte'
  import EasySettings from '../easy/EasySettings.svelte'
  import { SETUP_KEYS, setSetupFlag, setupFlag } from '../../lib/focusSetup'

  interface Props {
    sessionId?: string
    // A focus chat's session (/console/focus/chat/<id>).
    chatId?: string
    release?: boolean
    templates?: boolean
    settings?: boolean
    // Development memory's screen (/console/focus/memory).
    memory?: boolean
    // The server still needs setup: the board sets TARS up first.
    needsSetup?: boolean
    // The server runs without an engine (what is set up could not start).
    setupOnly?: boolean
    onNavigate: (path: string) => void
  }

  let { sessionId, chatId, release = false, templates = false, settings = false, memory = false, needsSetup = false, setupOnly = false, onNavigate }: Props = $props()

  // The first run goes through reloads (the server restarts once an AI is
  // chosen), so the browser remembers that a setup is under way: the board
  // keeps showing it until nothing is left (signing in, GitHub).
  const local = typeof localStorage === 'undefined' ? null : localStorage
  let inSetup = $state(setupFlag(local, SETUP_KEYS.running))
  $effect(() => {
    if ((needsSetup || setupOnly) && !inSetup) {
      setSetupFlag(local, SETUP_KEYS.running, true)
      inSetup = true
    }
  })
  function setupDone() {
    setSetupFlag(local, SETUP_KEYS.running, false)
    inSetup = false
  }
  // "Connect now" on the board's first-run card: the GitHub step again.
  function connectGitHub() {
    setSetupFlag(local, SETUP_KEYS.ghLater, false)
    setSetupFlag(local, SETUP_KEYS.running, true)
    inSetup = true
  }
  let home = $derived(!release && !settings && !templates && !memory && !chatId && !sessionId)
</script>

{#if needsSetup || setupOnly || (inSetup && home)}
  <FocusSetup {needsSetup} {setupOnly} {onNavigate} onDone={setupDone} />
{:else if release}
  <FocusReleaseTrain {onNavigate} />
{:else if settings}
  <EasySettings focus {onNavigate} />
{:else if templates}
  <FocusTemplates {onNavigate} />
{:else if memory}
  <FocusMemory {onNavigate} />
{:else if chatId}
  {#key chatId}
    <FocusChat sessionId={chatId} {onNavigate} />
  {/key}
{:else if sessionId}
  {#key sessionId}
    <FocusPipeline {sessionId} {onNavigate} />
  {/key}
{:else}
  <FocusHome {onNavigate} onConnectGitHub={connectGitHub} />
{/if}
