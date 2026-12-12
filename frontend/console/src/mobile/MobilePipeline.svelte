<script lang="ts">
  // One pipeline on one desktop, in the app (docs/decisions/mobile-remote.md
  // §1): the desktop console's own pipeline screen, given an API that sends
  // every request to the desktop that owns the pipeline. What the screen
  // links to inside the console — another pipeline, or anything else —
  // opens here or in that desktop's console in the browser.
  import FocusPipeline from '../components/focus/FocusPipeline.svelte'
  import { remoteFocusApi } from '../lib/mobile/focusRemote'
  import { focusChatsAPI } from '../lib/api/focusChats'
  import { targetOf, type PairedDesktop } from '../lib/mobile/desktops'
  import { isDemoDesktop } from '../lib/mobile/demoDesk'
  import { pipelineChanges, type DesktopEvents } from '../lib/mobile/desktopEvents'

  interface Props {
    desktop: PairedDesktop
    sessionId: string
    // The desktops' event streams; without them the screen reads every 3
    // seconds.
    events?: DesktopEvents
    onOpen: (sessionId: string) => void
    // A task made from a focus chat links back to it (W6).
    onOpenChat?: (chatId: string) => void
    onClose: () => void
  }

  let { desktop, sessionId, events, onOpen, onOpenChat, onClose }: Props = $props()
  // svelte-ignore state_referenced_locally
  const chats = focusChatsAPI(targetOf(desktop))

  // MobileApp remounts this screen ({#key}) for another pipeline or desktop.
  // svelte-ignore state_referenced_locally
  const api = remoteFocusApi(targetOf(desktop), sessionId)
  // svelte-ignore state_referenced_locally
  const changes = events ? pipelineChanges(events, desktop.id, sessionId) : undefined

  function navigate(path: string) {
    if (path === '/console/focus') return onClose()
    const chat = /^\/console\/focus\/chat\/([^/?#]+)$/.exec(path)
    if (chat) return onOpenChat?.(decodeURIComponent(chat[1]))
    const pipeline = /^\/console\/focus\/([^/?#]+)$/.exec(path)
    if (pipeline) return onOpen(decodeURIComponent(pipeline[1]))
    // The demo desk has no console to open.
    if (isDemoDesktop(desktop)) return
    window.open(`${desktop.baseURL.replace(/\/+$/, '')}${path}`, '_blank', 'noopener')
  }

  // Links the screen renders into the console (a harness proposal's
  // pipeline, say) are relative to the desktop, not to the app.
  function onClick(event: MouseEvent) {
    const link = (event.target as Element | null)?.closest?.('a[href^="/console/"]')
    if (!link) return
    event.preventDefault()
    navigate(link.getAttribute('href') ?? '')
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="mobile-pipeline" onclick={onClick} data-testid="mobile-pipeline" data-desktop={desktop.name}>
  <div class="desk-bar"><span class="desk">{desktop.name}</span></div>
  <FocusPipeline {sessionId} onNavigate={navigate} remoteApi={api} remote {changes} readChat={(id) => chats.get(id)} />
</div>

<style>
  .mobile-pipeline {
    min-height: 100dvh;
    padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom);
    display: flex;
    flex-direction: column;
  }

  /* The console's pipeline screen at phone width. Only what a phone needs
     differently is changed here; the desktop console keeps its own styles.
     A phone has no room to spare for padding, and no keyboard for the
     deck's shortcuts. Titles wrap instead of ending in an ellipsis: a cut
     question cannot be answered. */
  .mobile-pipeline :global(.focus-screen) {
    padding: var(--space-3) var(--space-4) var(--space-8);
    width: 100%;
    box-sizing: border-box;
  }

  .mobile-pipeline :global(.focus-title h2),
  .mobile-pipeline :global(.focus-card-title) {
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .mobile-pipeline :global(.focus-card-title) {
    flex-basis: 100%;
  }

  .mobile-pipeline :global(.deck-keys) {
    display: none;
  }

  .mobile-pipeline :global(button),
  .mobile-pipeline :global(.btn) {
    min-height: 40px;
  }

  .desk-bar {
    padding: var(--space-2) var(--space-4) 0;
  }

  .desk {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: rgb(var(--primary-rgb));
    background: rgba(var(--primary-rgb), 0.1);
    border-radius: var(--radius-sm);
    padding: 2px 6px;
  }
</style>
