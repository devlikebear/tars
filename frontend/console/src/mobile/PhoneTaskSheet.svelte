<script lang="ts">
  // "Make a task" on the phone (docs/plans/focus-chat W4 on the phone): the
  // task the chat drafted, in a sheet — the goal, the background folded, the
  // kind of work and, on a desk that takes it (D10), "Finish by itself". It
  // starts in the chat's own folder, which must be registered for phones;
  // a chat started in no folder picks one of those here. A desk that draws
  // a visual plan offers one, as the + New tab does: turning it on turns
  // "Finish by itself" off, so the plan is seen before anything is built.
  // Nothing starts until the person presses Start.
  import { t } from '../i18n'
  import { FOCUS_VISUAL_PLANS, defaultVisualPlan, templateText, type FocusVisualPlan } from '../lib/focus'
  import { APIRequestError } from '../lib/api/client'
  import type { FocusTaskDraft } from '../lib/api/focusChats'
  import { createTask, newTaskRequest, visualPlanGoalMode, type RegisteredFolder, type TaskAPI } from '../lib/mobile/taskApi'
  import { chatFailureOf, type ChatFailure } from '../lib/mobile/phoneChats'
  import { targetOf, type PairedDesktop } from '../lib/mobile/desktops'
  import type { FocusTemplate } from '../lib/types'
  import { onMount } from 'svelte'

  interface Props {
    api: TaskAPI
    desktop: PairedDesktop
    chatID: string
    chatTitle: string
    cwd: string
    draft: FocusTaskDraft
    onStarted: (sessionID: string, waitsForApproval: boolean) => void
    onCancel: () => void
  }

  let { api, desktop, chatID, chatTitle, cwd, draft, onStarted, onCancel }: Props = $props()

  // svelte-ignore state_referenced_locally
  let goal = $state(draft.goal)
  // svelte-ignore state_referenced_locally
  let background = $state(draft.background)
  let templates = $state<FocusTemplate[]>([])
  let template = $state('')
  let deskGoalMode = $state(false)
  let goalMode = $state(true)
  let deskVisualPlan = $state(false)
  let visualPlan = $state(false)
  let visualPlanPicked = $state<FocusVisualPlan | null>(null)
  // Whether the visual plan is what turned "Finish by itself" off.
  let goalModeMoved = $state(false)
  // An empty template is the desk's own default, dev.
  const visualPlanKind = $derived(visualPlanPicked ?? defaultVisualPlan(templates.find((x) => x.id === (template || 'dev')) ?? null))

  function toggleVisualPlan(on: boolean) {
    visualPlan = on
    const next = visualPlanGoalMode(on, goalMode, goalModeMoved)
    goalMode = next.goalMode
    goalModeMoved = next.moved
  }
  let folderOpen = $state<boolean | null>(null)
  let choices = $state<RegisteredFolder[]>([])
  // svelte-ignore state_referenced_locally
  let folder = $state(cwd)
  let sending = $state(false)
  let failure = $state<ChatFailure | ''>('')

  const isAPIError = (err: unknown): err is APIRequestError => err instanceof APIRequestError

  onMount(async () => {
    const target = targetOf(desktop)
    try {
      const [f, tpl] = await Promise.all([api.folders(target), api.templates(target).catch(() => [] as FocusTemplate[])])
      choices = f.folders.filter((x) => x.exists)
      folderOpen = cwd ? choices.some((x) => x.path === cwd) : choices.length > 0
      if (!cwd && choices.length === 1) folder = choices[0].path
      deskGoalMode = f.goalMode
      deskVisualPlan = f.visualPlan
      templates = tpl
    } catch (err) {
      failure = chatFailureOf(err, isAPIError)
      folderOpen = false
    }
  })

  function templateName(tpl: FocusTemplate): string {
    return (tpl.builtin ? templateText(tpl.id, $t.focus.templates)?.name : '') || tpl.name || tpl.id
  }

  async function start(event: SubmitEvent) {
    event.preventDefault()
    if (sending || !folderOpen || !folder || !goal.trim()) return
    sending = true
    failure = ''
    try {
      const request = newTaskRequest(goal, [folder], template, deskGoalMode && goalMode, deskVisualPlan && visualPlan ? visualPlanKind : '')
      request.from_chat = chatID
      if (background.trim()) request.from_chat_background = background.trim()
      const created = await createTask(api, targetOf(desktop), request)
      onStarted(created.session_id, deskGoalMode && goalMode && created.waitsForApproval)
    } catch (err) {
      failure = chatFailureOf(err, isAPIError)
    } finally {
      sending = false
    }
  }
</script>

<div class="sheet-backdrop" role="presentation">
  <form class="sheet" aria-label={$t.phone.chats.task.title} onsubmit={start} data-testid="phone-chat-task-sheet">
    <h2>{$t.phone.chats.task.title}</h2>
    <span class="from" data-content>{$t.phone.chats.task.fromChat(chatTitle)}</span>
    {#if draft.fallback}
      <p class="hint" data-testid="phone-chat-task-fallback">{$t.phone.chats.task.fallback}</p>
    {/if}
    <label class="field">
      <span>{$t.phone.chats.task.goal}</span>
      <textarea rows="3" bind:value={goal} disabled={sending} data-testid="phone-chat-task-goal"></textarea>
    </label>
    <details>
      <summary>{$t.phone.chats.task.background}</summary>
      <p class="hint">{$t.phone.chats.task.backgroundHint}</p>
      <textarea rows="4" maxlength="2000" bind:value={background} aria-label={$t.phone.chats.task.background} disabled={sending} data-testid="phone-chat-task-background"></textarea>
    </details>
    {#if !cwd && choices.length > 0}
      <label class="field">
        <span>{$t.phone.chats.task.folder}</span>
        <select bind:value={folder} disabled={sending} data-testid="phone-chat-task-folder">
          {#if choices.length > 1}<option value="" disabled>{$t.phone.chats.task.pickFolder}</option>{/if}
          {#each choices as f (f.path)}
            <option value={f.path}>{f.name}</option>
          {/each}
        </select>
      </label>
    {/if}
    {#if templates.length > 0}
      <label class="field">
        <span>{$t.phone.chats.task.template}</span>
        <select bind:value={template} disabled={sending} data-testid="phone-chat-task-template">
          <option value="">{templateText('dev', $t.focus.templates)?.name ?? 'dev'}</option>
          {#each templates.filter((x) => x.id !== 'dev') as tpl (tpl.id)}
            <option value={tpl.id}>{templateName(tpl)}</option>
          {/each}
        </select>
      </label>
    {/if}
    {#if deskVisualPlan && folderOpen}
      <label class="choice">
        <input type="checkbox" checked={visualPlan} onchange={(e) => toggleVisualPlan((e.currentTarget as HTMLInputElement).checked)} disabled={sending} data-testid="phone-chat-task-visual-plan" />
        <span>
          <strong>{$t.phone.chats.task.visualPlan}</strong>
          <small>
            {#if visualPlan && deskGoalMode && goalMode}{$t.phone.chats.task.visualPlanAuto}
            {:else if visualPlan && goalModeMoved}{$t.phone.chats.task.visualPlanMoved}
            {:else}{$t.phone.chats.task.visualPlanHint}{/if}
          </small>
        </span>
      </label>
      {#if visualPlan}
        <div class="kinds" role="radiogroup" aria-label={$t.phone.chats.task.visualPlan}>
          {#each FOCUS_VISUAL_PLANS as kind (kind)}
            <label>
              <input type="radio" name="chat-task-visual-plan" checked={visualPlanKind === kind} onchange={() => (visualPlanPicked = kind)} disabled={sending} data-testid="phone-chat-task-visual-plan-{kind}" />
              {$t.phone.chats.task.visualPlanKind[kind]}
            </label>
          {/each}
        </div>
      {/if}
    {/if}
    {#if deskGoalMode && folderOpen}
      <label class="choice">
        <input type="checkbox" checked={goalMode} onchange={(e) => { goalMode = (e.currentTarget as HTMLInputElement).checked; goalModeMoved = false }} disabled={sending} data-testid="phone-chat-task-goal-mode" />
        <span><strong>{$t.phone.chats.task.goalMode}</strong><small>{$t.phone.chats.task.goalModeHint}</small></span>
      </label>
    {/if}
    {#if folderOpen === false && !failure}
      <p class="error" role="alert" data-testid="phone-chat-task-folder-closed">{$t.phone.chats.task.folderClosed}</p>
    {/if}
    {#if failure}
      <p class="error" role="alert" data-testid="phone-chat-task-failure">{$t.phone.chats.failures[failure]}</p>
    {/if}
    <div class="actions">
      <button type="button" class="btn btn-ghost" onclick={onCancel} disabled={sending} data-testid="phone-chat-task-cancel">{$t.phone.chats.task.cancel}</button>
      <button type="submit" class="btn btn-primary" disabled={sending || !folderOpen || !folder || !goal.trim()} data-testid="phone-chat-task-start">
        {sending ? $t.phone.chats.task.starting : $t.phone.chats.task.start}
      </button>
    </div>
  </form>
</div>

<style>
  .sheet-backdrop {
    position: fixed;
    inset: 0;
    z-index: 30;
    display: flex;
    align-items: flex-end;
    background: rgb(0 0 0 / 0.5);
  }
  .sheet {
    width: 100%;
    max-height: 90dvh;
    overflow-y: auto;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-4) var(--space-4) calc(env(safe-area-inset-bottom) + var(--space-4));
    border-radius: var(--radius-lg) var(--radius-lg) 0 0;
    background: var(--surface);
  }
  h2 {
    margin: 0;
    font-size: var(--text-lg);
  }
  .from {
    align-self: flex-start;
    padding: 2px var(--space-2);
    border-radius: var(--radius-sm);
    background: var(--surface-inset);
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }
  .field,
  details {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    font-size: var(--text-sm);
  }
  summary {
    font-size: var(--text-sm);
    color: var(--text-secondary);
  }
  textarea,
  select {
    width: 100%;
    box-sizing: border-box;
    font-size: 16px;
  }
  .choice {
    display: flex;
    gap: var(--space-2);
    align-items: flex-start;
    font-size: var(--text-sm);
  }
  .choice span {
    display: flex;
    flex-direction: column;
  }
  .kinds {
    display: flex;
    gap: var(--space-4);
    padding-left: var(--space-5);
    font-size: var(--text-sm);
  }
  .kinds label {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 36px;
  }
  .choice small,
  .hint {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-secondary);
  }
  .error {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--error);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }
  .actions .btn {
    min-height: 44px;
  }
</style>
