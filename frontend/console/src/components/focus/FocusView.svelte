<script lang="ts">
  // The /console/focus route: the focus home, or one session's pipeline
  // screen, or the release train; while the server needs setup, the setup
  // panel. Loaded lazily (lib/routeComponents.ts).
  import FocusHome from './FocusHome.svelte'
  import FocusPipeline from './FocusPipeline.svelte'
  import FocusReleaseTrain from './FocusReleaseTrain.svelte'
  import FocusTemplates from './FocusTemplates.svelte'
  import FocusSetup from './FocusSetup.svelte'

  interface Props {
    sessionId?: string
    release?: boolean
    templates?: boolean
    // The server still needs setup: the board sets TARS up first.
    needsSetup?: boolean
    onNavigate: (path: string) => void
  }

  let { sessionId, release = false, templates = false, needsSetup = false, onNavigate }: Props = $props()
</script>

{#if needsSetup}
  <FocusSetup {onNavigate} />
{:else if release}
  <FocusReleaseTrain {onNavigate} />
{:else if templates}
  <FocusTemplates {onNavigate} />
{:else if sessionId}
  {#key sessionId}
    <FocusPipeline {sessionId} {onNavigate} />
  {/key}
{:else}
  <FocusHome {onNavigate} />
{/if}
