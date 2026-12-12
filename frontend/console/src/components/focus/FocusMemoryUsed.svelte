<script lang="ts">
  // "Memory: N notes used" on the plan stage (focus-first §8 phase 4): the
  // development memories the server put on the pipeline's first turn. A
  // click reads them (GET …/memory) and lists them; a forgotten one is
  // simply not there.
  import { t } from '../../i18n'
  import { memoryItemMeta } from '../../lib/focusMemory'
  import type { FocusMemoryItem, FocusMemoryList } from '../../lib/types'

  interface Props {
    sessionId: string
    count: number
    load?: (sessionId: string) => Promise<FocusMemoryList>
  }

  let { sessionId, count, load }: Props = $props()

  let open = $state(false)
  let items = $state<FocusMemoryItem[] | null>(null)
  let error = $state('')
  let loading = $state(false)

  async function toggle() {
    open = !open
    if (!open || items || loading || !load) return
    loading = true
    error = ''
    try {
      items = (await load(sessionId)).items ?? []
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      loading = false
    }
  }
</script>

<div class="memory-used" data-testid="focus-memory-used">
  <button
    type="button"
    class="memory-toggle"
    aria-expanded={open}
    title={$t.focus.memory.title}
    disabled={!load}
    onclick={() => void toggle()}
    data-testid="focus-memory-toggle"
  ><span class="caret" aria-hidden="true">{open ? '▾' : '▸'}</span>{$t.focus.memory.used(count)}</button>
  {#if open}
    <div class="memory-list" data-testid="focus-memory-list">
      {#if loading}
        <p class="dim">{$t.focus.memory.loading}</p>
      {:else if error}
        <p class="error">{$t.focus.memory.failed(error)}</p>
      {:else if items && items.length === 0}
        <p class="dim">{$t.focus.memory.gone}</p>
      {:else if items}
        <ul>
          {#each items as item (item.id)}
            <li data-testid="focus-memory-item">
              <span class="badge badge-default mono">{item.kind}</span>
              <span class="text">{item.text}</span>
              <span class="meta mono">{memoryItemMeta(item, $t.focus.memory)}</span>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
</div>

<style>
  .memory-used {
    margin: var(--space-1) 0;
    min-width: 0;
  }

  .memory-toggle {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    padding: 0;
    border: none;
    background: none;
    color: var(--text-secondary);
    font-size: var(--text-xs);
    cursor: pointer;
  }

  .memory-toggle:hover:not(:disabled),
  .memory-toggle:focus-visible {
    color: var(--text-primary);
  }

  .memory-toggle:disabled {
    cursor: default;
  }

  .caret {
    color: var(--text-tertiary);
  }

  .memory-list {
    margin-top: var(--space-1);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-inset);
    font-size: var(--text-sm);
  }

  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-1);
    min-width: 0;
  }

  .text {
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .meta,
  .dim {
    color: var(--text-tertiary);
    font-size: var(--text-xs);
  }

  .dim,
  .error {
    margin: 0;
  }

  .error {
    color: var(--error);
    font-size: var(--text-xs);
  }
</style>
