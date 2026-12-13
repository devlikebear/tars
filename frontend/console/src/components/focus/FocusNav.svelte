<script lang="ts">
  import { t } from '../../i18n'
  import { consoleMode } from '../../lib/stores/consoleMode.svelte'
  import ConsoleIcon from '../ConsoleIcon.svelte'

  type Tool = 'templates' | 'memory' | 'release' | 'settings'
  let { active, onNavigate }: { active?: Tool; onNavigate: (path: string) => void } = $props()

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
  @media (max-width: 700px) {
    .tools { width: 100%; justify-content: space-between; }
    .tools .btn { padding: 8px 3px; font-size: var(--text-xs); gap: 4px; flex-direction: column; flex: 1; }
    .board { font-size: var(--text-xs); }
  }
  @media (max-width: 360px) {
    .tools .btn { white-space: normal; text-align: center; }
    .tools { align-items: stretch; }
  }
</style>
