<script lang="ts">
  // "New chat" on the focus board (docs/plans/focus-chat W2): the first
  // message comes first and is all a plain question needs. The rest is
  // folded under one line: a folder (none by default; recent ones, or a
  // path the server checks — the same picker as New task), an engine (a
  // tier, the chat tier by default; a pinned tier stays on the chat's
  // session) and whether files may be changed (off = plan, on = manual/Ask
  // — never auto; only with a folder). The server sends the message as the
  // first turn; the chat screen then follows it.
  import { onDestroy, onMount, tick } from 'svelte'
  import { t } from '../../i18n'
  import { APIRequestError, checkSessionFolder, listAgentRuntimeSubagents, listRecentSessionFolders, type SessionFolder } from '../../lib/api'
  import { focusChatsAPI } from '../../lib/api/focusChats'
  import { chatTierChoices, createTier, type ChatTierOption } from '../../lib/focusChat'
  import { shortCwdLabel } from '../../lib/sessionLabels'
  import FolderPickerDialog from '../FolderPickerDialog.svelte'

  interface Props {
    active?: boolean
    onCreated: (sessionId: string) => void
    onCancel: () => void
    // GET /v1/focus/readiness says the model is missing: no chat can start.
    noModel?: boolean
  }

  let { active = true, onCreated, onCancel, noModel = false }: Props = $props()

  type Check = { state: 'idle' } | { state: 'checking' } | { state: 'ok'; folder: SessionFolder } | { state: 'error'; message: string }

  const api = focusChatsAPI(null)
  let recent = $state<SessionFolder[]>([])
  let path = $state('')
  let check = $state<Check>({ state: 'idle' })
  let tiers = $state<ChatTierOption[]>([])
  let chatTier = $state('')
  let tier = $state('')
  let edit = $state(false)
  let message = $state('')
  let busy = $state(false)
  let error = $state('')
  let browsing = $state(false)
  let optionsOpen = $state(false)
  let browseOpener: HTMLElement | null = null
  let browserModalEl: HTMLDivElement | undefined = $state()
  let messageEl: HTMLTextAreaElement | undefined = $state()
  let timer: ReturnType<typeof setTimeout> | null = null
  let checkSeq = 0

  let folder = $derived(check.state === 'ok' ? check.folder : null)
  // No folder is fine; a folder typed in must check out before sending.
  let folderReady = $derived(path.trim() === '' || !!folder)
  let canSend = $derived(folderReady && !!message.trim() && !busy && !noModel)
  let tierLabel = $derived(tier === chatTier || !tier ? $t.focusChat.sheet.engineDefault(tier || chatTier) : tier)

  $effect(() => {
    if (!folder && edit) edit = false
  })

  $effect(() => {
    if (active) messageEl?.focus()
  })

  onMount(() => {
    void listRecentSessionFolders().then((list) => { recent = list }).catch(() => { recent = [] })
    void listAgentRuntimeSubagents()
      .then((resp) => {
        chatTier = resp.default_tier ?? ''
        tiers = chatTierChoices(resp.tiers ?? [], chatTier)
        tier = tiers[0]?.name ?? ''
      })
      .catch(() => { tiers = [] })
  })

  onDestroy(() => {
    if (timer) clearTimeout(timer)
  })

  function checkError(err: unknown): string {
    if (err instanceof APIRequestError && err.status === 404) return $t.focusChat.sheet.notFound
    if (err instanceof APIRequestError && err.status === 400) return $t.focusChat.sheet.notAFolder
    return err instanceof Error ? err.message : String(err)
  }

  async function runCheck(value: string) {
    const seq = ++checkSeq
    check = { state: 'checking' }
    try {
      const found = await checkSessionFolder(value)
      if (seq === checkSeq) check = { state: 'ok', folder: found }
    } catch (err) {
      if (seq === checkSeq) check = { state: 'error', message: checkError(err) }
    }
  }

  function onPathInput() {
    if (timer) clearTimeout(timer)
    checkSeq++
    error = ''
    const value = path.trim()
    if (!value) {
      check = { state: 'idle' }
      return
    }
    check = { state: 'checking' }
    timer = setTimeout(() => void runCheck(value), 250)
  }

  function pick(item: SessionFolder) {
    if (timer) clearTimeout(timer)
    checkSeq++
    path = item.path
    check = { state: 'ok', folder: item }
    void tick().then(() => messageEl?.focus())
  }

  function openBrowser(e: MouseEvent) {
    browseOpener = e.currentTarget as HTMLElement
    browsing = true
  }

  function closeBrowser() {
    browsing = false
    const opener = browseOpener
    browseOpener = null
    void tick().then(() => opener?.focus())
  }

  function onBrowsePicked(picked: string) {
    closeBrowser()
    if (timer) clearTimeout(timer)
    path = picked
    void runCheck(picked)
  }

  function onWindowKeydown(e: KeyboardEvent) {
    if (!active || e.key !== 'Escape') return
    e.preventDefault()
    if (browsing) closeBrowser()
    else onCancel()
  }

  $effect(() => {
    if (browsing) void tick().then(() => browserModalEl?.focus())
  })

  function onMessageKeydown(e: KeyboardEvent) {
    // Enter sends, as in the chat itself; Shift+Enter is a new line.
    if (e.key !== 'Enter' || e.shiftKey || e.isComposing) return
    e.preventDefault()
    if (canSend) void send()
  }

  async function send() {
    if (!canSend) return
    busy = true
    error = ''
    try {
      const created = await api.create({ cwd: folder?.path ?? '', tier: createTier(tier, chatTier), edit: !!folder && edit, message: message.trim() })
      onCreated(created.session_id)
    } catch (err) {
      error = $t.focusChat.sheet.failed(err instanceof Error ? err.message : String(err))
    } finally {
      busy = false
    }
  }
</script>

<svelte:window onkeydown={onWindowKeydown} />

<form class="new-chat" aria-label={$t.focusChat.sheet.title} data-testid="focus-new-chat" onsubmit={(e) => { e.preventDefault(); void send() }}>
  <header class="head">
    <h3>{$t.focusChat.sheet.title}</h3>
    <button type="button" class="btn btn-ghost btn-sm" onclick={onCancel} data-testid="focus-new-chat-close">{$t.focusChat.sheet.close}</button>
  </header>

  <div class="field">
    <textarea id="focus-new-chat-message" rows="3" aria-label={$t.focusChat.sheet.message} bind:this={messageEl} bind:value={message} onkeydown={onMessageKeydown} placeholder={$t.focusChat.sheet.messagePlaceholder} data-testid="focus-new-chat-message"></textarea>
  </div>

  <button type="button" class="options-toggle" aria-expanded={optionsOpen} onclick={() => { optionsOpen = !optionsOpen }} data-testid="focus-new-chat-options">
    <span aria-hidden="true">{optionsOpen ? '▾' : '▸'}</span>
    <span class="mono" data-content>{folder ? shortCwdLabel(folder.path) : $t.focusChat.sheet.noFolder}</span>
    <span>· {tierLabel} · {folder && edit ? $t.focusChat.askToEdit : $t.focusChat.readOnly}</span>
  </button>

  {#if optionsOpen}
    <div class="options">
      {#if recent.length > 0}
        <div class="recent">
          {#each recent as item (item.path)}
            <button type="button" class="folder" class:selected={folder?.path === item.path} title={item.path} onclick={() => pick(item)} data-testid="focus-new-chat-recent">
              <span class="mono" data-content>{shortCwdLabel(item.path)}</span>
            </button>
          {/each}
        </div>
      {/if}

      <div class="field">
        <label class="label" for="focus-new-chat-folder">{$t.focusChat.sheet.folder}</label>
        <div class="folder-row">
          <input id="focus-new-chat-folder" class="mono" type="text" bind:value={path} oninput={onPathInput} placeholder={$t.focusChat.sheet.folderPlaceholder} data-testid="focus-new-chat-folder" autocomplete="off" />
          <button type="button" class="btn btn-ghost btn-sm" onclick={openBrowser}>{$t.focusChat.sheet.browse}</button>
        </div>
        <p class="status" class:error={check.state === 'error'} data-testid="focus-new-chat-folder-status">
          {#if check.state === 'checking'}{$t.focusChat.sheet.checking}{:else if check.state === 'error'}{check.message}{/if}
        </p>
      </div>

      {#if tiers.length > 1}
        <div class="field">
          <label class="label" for="focus-new-chat-tier">{$t.focusChat.sheet.engine}</label>
          <select id="focus-new-chat-tier" bind:value={tier} data-testid="focus-new-chat-tier">
            {#each tiers as option (option.name)}
              <option value={option.name}>{option.name === chatTier ? $t.focusChat.sheet.engineDefault(option.name) : option.name}{option.provider_alias ? ` · ${option.provider_alias}` : ''}</option>
            {/each}
          </select>
        </div>
      {/if}

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={edit} disabled={!folder} data-testid="focus-new-chat-edit" />
          {$t.focusChat.sheet.edit}
        </label>
        <p class="status">{folder ? $t.focusChat.sheet.editHint : $t.focusChat.sheet.editNeedsFolder}</p>
      </div>
    </div>
  {/if}

  {#if noModel}
    <p class="status error" data-testid="focus-new-chat-no-model">{$t.focusChat.sheet.noModel}</p>
  {/if}
  {#if error}
    <p class="status error" role="alert">{error}</p>
  {/if}

  <div class="foot">
    <button type="submit" class="btn btn-primary" disabled={!canSend} data-testid="focus-new-chat-send">{busy ? $t.focusChat.sheet.sending : $t.focusChat.sheet.send}</button>
  </div>
</form>

{#if browsing}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="browse-backdrop" onclick={closeBrowser}>
    <div class="browse-modal" role="dialog" aria-modal="true" aria-label={$t.focusChat.sheet.browse} tabindex="-1" bind:this={browserModalEl} onclick={(e) => e.stopPropagation()}>
      <FolderPickerDialog initialPath={folder?.path} allowCreate={false} onSelect={onBrowsePicked} onCancel={closeBrowser} />
    </div>
  </div>
{/if}

<style>
  .new-chat {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    padding: clamp(16px, 3vw, 28px);
    background: linear-gradient(120deg, #b8abff09, transparent 55%), var(--surface);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  h3 {
    margin: 0;
    font-size: var(--text-xl);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  button[type='submit'] { min-height: 42px; padding-inline: 20px; }
  .options-toggle {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    align-self: flex-start;
    min-height: 32px;
    padding: 6px 10px;
    border-radius: var(--radius-md);
    background: none;
    border: none;
    color: var(--text-secondary);
    font-size: var(--text-sm);
    cursor: pointer;
  }

  .options-toggle:hover {
    background: var(--surface-hover);
    color: var(--text-primary);
  }

  .options {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding-left: var(--space-4);
    border-left: 1px solid var(--border-subtle);
  }

  .folder-row {
    display: flex;
    gap: var(--space-2);
  }

  .folder-row input {
    flex: 1;
    min-width: 0;
  }

  input[type='text'],
  textarea,
  select {
    padding: var(--space-2) var(--space-3);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font-size: var(--text-base);
  }

  textarea {
    font-family: inherit;
    resize: vertical;
    min-height: 4.5em;
  }

  input[type='text']:focus,
  textarea:focus,
  select:focus {
    outline: none;
    border-color: var(--primary);
  }

  .recent {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .folder {
    padding: var(--space-1) var(--space-2);
    background: transparent;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    cursor: pointer;
  }

  .folder.selected {
    border-color: var(--primary);
    background: var(--primary-muted);
  }

  .check {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-sm);
  }

  .status {
    min-height: 1em;
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  .status.error {
    color: var(--error);
  }

  .foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: var(--space-3);
  }

  .browse-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.6);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 1000;
    padding: var(--space-4);
  }

  .browse-modal {
    background: var(--surface-elevated);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    width: 100%;
    max-width: 560px;
    height: 70vh;
    max-height: 640px;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
</style>
