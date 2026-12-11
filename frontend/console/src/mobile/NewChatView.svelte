<script lang="ts">
  // + New → Chat (docs/plans/focus-chat W2 on the phone): a computer that
  // answers, one of the folders its owner registered for phones, "Files may
  // be changed" and the first message. No engine choice: a phone never pins
  // one. The desk sends the first message as the chat's first turn; the chat
  // screen opens on it.
  import { t } from '../i18n'
  import { APIRequestError } from '../lib/api/client'
  import { focusChatsAPI } from '../lib/api/focusChats'
  import { targetOf, type PairedDesktop } from '../lib/mobile/desktops'
  import { chatFailureOf, type ChatFailure } from '../lib/mobile/phoneChats'
  import type { RegisteredFolder, TaskAPI } from '../lib/mobile/taskApi'

  interface Props {
    api: TaskAPI
    online: PairedDesktop[]
    onOpen: (desktopID: string, sessionID: string) => void
  }

  let { api, online, onOpen }: Props = $props()

  const isAPIError = (err: unknown): err is APIRequestError => err instanceof APIRequestError

  let desktopID = $state('')
  let folders = $state<RegisteredFolder[] | null>(null)
  let folder = $state('')
  let edit = $state(false)
  let message = $state('')
  let loading = $state(false)
  let sending = $state(false)
  let failure = $state<ChatFailure | ''>('')
  let error = $state('')
  let readFor = ''

  const desktop = $derived(online.find((d) => d.id === desktopID) ?? null)

  async function pick(id: string) {
    desktopID = id
    folders = null
    folder = ''
    failure = ''
    const d = online.find((x) => x.id === id)
    if (!d) return
    readFor = id
    loading = true
    try {
      const answer = await api.folders(targetOf(d))
      if (readFor !== id) return
      folders = answer.folders.filter((x) => x.exists)
    } catch (err) {
      if (readFor === id) failure = chatFailureOf(err, isAPIError)
    } finally {
      if (readFor === id) loading = false
    }
  }

  $effect(() => {
    if (desktopID && !online.some((d) => d.id === desktopID)) desktopID = ''
    if (!desktopID && online.length === 1) void pick(online[0].id)
  })

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (sending || !desktop) return
    error = ''
    failure = ''
    if (!message.trim()) {
      error = $t.phone.chats.messageRequired
      return
    }
    sending = true
    try {
      const created = await focusChatsAPI(targetOf(desktop)).create({ cwd: folder, message: message.trim(), ...(folder && edit ? { edit: true } : {}) })
      message = ''
      onOpen(desktop.id, created.session_id)
    } catch (err) {
      failure = chatFailureOf(err, isAPIError)
    } finally {
      sending = false
    }
  }
</script>

<section class="new" aria-labelledby="phone-new-chat-title">
  <form onsubmit={submit}>
    <h1 id="phone-new-chat-title">{$t.phone.chats.newTitle}</h1>
    <p class="hint">{$t.phone.chats.newHint}</p>

    {#if online.length === 0}
      <p class="hint" data-testid="phone-chat-nodesk">{$t.mobileApp.newTask.noComputer}</p>
    {:else}
      <fieldset>
        <legend>{$t.mobileApp.newTask.computerLabel}</legend>
        {#each online as d, i (d.id)}
          <label class="choice">
            <input type="radio" name="chat-desktop" aria-labelledby="phone-chat-desk-{i}-name" checked={desktopID === d.id} onchange={() => void pick(d.id)} data-testid="phone-chat-desktop" />
            <span id="phone-chat-desk-{i}-name">{d.name}</span>
          </label>
        {/each}
      </fieldset>

      {#if desktop}
        {#if loading}
          <p class="hint">{$t.mobileApp.loadingFolders}</p>
        {:else if folders}
          <fieldset>
            <legend>{$t.mobileApp.folderLabel}</legend>
            <label class="choice">
              <input type="radio" name="chat-folder" aria-labelledby="phone-chat-folder-none-name" checked={folder === ''} onchange={() => { folder = ''; edit = false }} data-testid="phone-chat-folder-none" />
              <span class="folder"><strong id="phone-chat-folder-none-name">{$t.phone.chats.noFolder}</strong></span>
            </label>
            {#each folders as f, i (f.path)}
              <label class="choice">
                <input type="radio" name="chat-folder" aria-labelledby="phone-chat-folder-{i}-name" checked={folder === f.path} onchange={() => (folder = f.path)} data-testid="phone-chat-folder" />
                <span class="folder">
                  <strong id="phone-chat-folder-{i}-name">{f.name}</strong>
                  <small class="mono">{f.path}</small>
                </span>
              </label>
            {/each}
          </fieldset>
        {/if}

        <label class="choice">
          <input type="checkbox" bind:checked={edit} disabled={!folder} aria-labelledby="phone-chat-edit-name" data-testid="phone-chat-edit" />
          <span class="folder">
            <strong id="phone-chat-edit-name">{$t.phone.chats.edit}</strong>
            <small>{$t.phone.chats.editHint}</small>
          </span>
        </label>

        <label class="field">
          <span>{$t.phone.chats.message}</span>
          <textarea rows="4" placeholder={$t.phone.chats.messagePlaceholder} bind:value={message} disabled={sending} data-testid="phone-chat-message"></textarea>
        </label>
      {/if}

      {#if failure}<p class="error" role="alert" data-testid="phone-chat-new-failure">{$t.phone.chats.failures[failure]}</p>{/if}
      {#if error}<p class="error" role="alert">{error}</p>{/if}

      <button type="submit" class="btn btn-primary start" disabled={sending || !desktop} data-testid="phone-chat-start">
        {sending ? $t.phone.chats.starting : $t.phone.chats.start}
      </button>
    {/if}
  </form>
</section>

<style>
  .new,
  form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  h1 {
    margin: 0;
    font-size: var(--text-xl);
    font-family: var(--font-display);
  }
  textarea {
    width: 100%;
    box-sizing: border-box;
    padding: var(--space-3);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--surface);
    color: var(--text-primary);
    font: inherit;
    font-size: 16px;
  }
  fieldset {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    border: 0;
  }
  legend,
  .field > span {
    font-size: var(--text-sm);
    font-weight: 600;
    margin-bottom: var(--space-1);
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }
  .choice {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-height: 44px;
  }
  .folder {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .folder small {
    color: var(--text-tertiary);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .hint {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
    line-height: 1.5;
  }
  .error {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--error);
  }
  .start {
    min-height: 48px;
  }
</style>
