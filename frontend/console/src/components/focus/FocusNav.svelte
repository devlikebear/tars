<script lang="ts">
  import { t } from '../../i18n'
  import { consoleMode } from '../../lib/stores/consoleMode.svelte'
  import ConsoleIcon from '../ConsoleIcon.svelte'
  import { popupMenu } from '../../lib/popupMenu'

  type Tool = 'templates' | 'memory' | 'release' | 'settings'
  // compact: the two-column board's head keeps Settings and folds the other
  // tools (and Open the board) into one More menu.
  let { active, onNavigate, compact = false }: { active?: Tool; onNavigate: (path: string) => void; compact?: boolean } = $props()
  let moreOpen = $state(false)

  const tools = $derived([
    { id: 'release', icon: 'release', label: $t.focus.release.open },
    { id: 'templates', icon: 'template', label: $t.focus.templateEditor.open },
    { id: 'memory', icon: 'memory', label: $t.memoryScreen.open },
    { id: 'settings', icon: 'config', label: $t.focus.home.settings },
  ] as const)

  function follow(event: MouseEvent, path: string) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return
    event.preventDefault()
    onNavigate(path)
  }
</script>

<nav aria-label={$t.focus.home.title}>
  {#if active}
    <a class="home" href="/console/focus" onclick={e => follow(e, '/console/focus')} data-testid="focus-{active}-back">
      <ConsoleIcon name="focus" size={21} />{$t.focus.home.title}
    </a>
  {:else}
    <h2><ConsoleIcon name="focus" size={21} />{$t.focus.home.title}</h2>
  {/if}
  {#if compact}
    <div class="tools compact">
      <a class="btn btn-ghost" href="/console/focus/settings" onclick={e => follow(e, '/console/focus/settings')} data-testid="focus-settings-open">
        <ConsoleIcon name="config" />{$t.focus.home.settings}
      </a>
      <div class="more" use:popupMenu={{ open: moreOpen, onClose: () => { moreOpen = false } }}>
        <button type="button" class="btn btn-ghost" aria-haspopup="menu" aria-expanded={moreOpen} aria-label={$t.focus.home.more} title={$t.focus.home.more}
          onclick={() => { moreOpen = !moreOpen }} data-testid="focus-nav-more">⋯</button>
        {#if moreOpen}
          <div class="menu" role="menu">
            {#each tools.filter((tool) => tool.id !== 'settings') as tool}
              {@const path = '/console/focus/' + tool.id}
              <a class="btn btn-ghost" role="menuitem" href={path} onclick={e => { moreOpen = false; follow(e, path) }} data-testid="focus-{tool.id}-open">
                <ConsoleIcon name={tool.icon} />{tool.label}
              </a>
            {/each}
            {#if consoleMode.expert}
              <button type="button" class="btn btn-ghost" role="menuitem" onclick={() => { moreOpen = false; onNavigate('/console') }}><ConsoleIcon name="board" />{$t.focus.home.advanced}</button>
            {/if}
          </div>
        {/if}
      </div>
    </div>
  {:else}
  {#if consoleMode.expert}
    <button type="button" class="btn btn-ghost board" onclick={() => onNavigate('/console')}><ConsoleIcon name="board" />{$t.focus.home.advanced}</button>
  {/if}
  <div class="tools">
    {#each tools as tool}
      {@const path = '/console/focus/' + tool.id}
      <a class="btn btn-ghost" href={path} aria-current={active === tool.id ? 'page' : undefined}
        onclick={e => follow(e, path)} data-testid="focus-{tool.id}-open">
        <ConsoleIcon name={tool.icon} />{tool.label}
      </a>
    {/each}
  </div>
  {/if}
</nav>

<style>
  nav, .tools, .home, h2 {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }
  nav { flex-wrap: wrap; justify-content: space-between; }
  .home, h2 { color: var(--text-primary); font-size: var(--text-lg); font-weight: 600; }
  .home :global(svg), h2 :global(svg), .home:hover { color: var(--primary); }
  a:hover { text-decoration: none; }
  .board { margin-left: auto; }
  .tools { gap: 2px; flex-wrap: wrap; }
  .tools .btn { font-size: var(--text-sm); padding: 8px 10px; }
  .tools [aria-current] { color: var(--primary-text); background: var(--primary-muted); }
  .compact { margin-left: auto; }
  .more { position: relative; }
  .menu {
    position: absolute;
    right: 0;
    top: calc(100% + 4px);
    z-index: 20;
    display: grid;
    min-width: 12rem;
    padding: 4px;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md, 6px);
    background: var(--surface-elevated);
  }
  .menu .btn { justify-content: flex-start; font-size: var(--text-sm); }
  /* The narrow-screen rule below spreads the head's tools across the
     row; a menu's items stay one line each. */
  .tools.compact .menu .btn { flex: none; flex-direction: row; padding: 8px 10px; font-size: var(--text-sm); white-space: nowrap; }
  @media (max-width: 700px) {
    .compact { width: auto; }
    .tools:not(.compact) { width: 100%; justify-content: space-between; }
    .tools .btn { padding: 8px 3px; font-size: var(--text-xs); gap: 4px; flex-direction: column; flex: 1; }
    .board { font-size: var(--text-xs); }
  }
  @media (max-width: 360px) {
    .tools .btn { white-space: normal; text-align: center; }
    .tools { align-items: stretch; }
  }
</style>
