<script lang="ts">
  // The + New tab as a task sender (focus-first phase 2, W10): the goal, a
  // computer that answers, the folders its owner registered for phones, and
  // a template, and — on a desk that takes it (focus-first D10) — whether
  // the task finishes by itself in goal mode, on by default. The desk then
  // stops only for a critical stop; otherwise it waits at its plan gate. A
  // desk from before D10 refuses goal mode: the task is sent again without
  // it and the person is told it waits for approval. With no computer that
  // answers, the same goal is kept on this phone and sent from the list
  // below once one does. A desk that draws a visual plan also offers one: a
  // wireframe or a diagram at the plan gate, which turns goal mode off so
  // the person sees the picture before anything is built.
  import { t } from '../i18n'
  import { FOCUS_VISUAL_PLANS, defaultVisualPlan, templateText, type FocusVisualPlan } from '../lib/focus'
  import { blocksTasks, readinessLine, readinessProblems, targetOf, type PairedDesktop, type ReadinessCheck } from '../lib/mobile/desktops'
  import type { IdeaStore } from '../lib/mobile/ideaStore.svelte'
  import { ideaTitle, sortedIdeas, type Idea } from '../lib/mobile/ideas'
  import { APIRequestError } from '../lib/api/client'
  import { createTask, newTaskRequest, visualPlanGoalMode, type RegisteredFolder, type TaskAPI } from '../lib/mobile/taskApi'
  import type { FocusTemplate } from '../lib/types'
  import ConfirmSheet from './ConfirmSheet.svelte'

  interface Props {
    api: TaskAPI
    ideas: IdeaStore
    // The desktops that answer now, and what each lacks to run a task.
    online: PairedDesktop[]
    readiness: Record<string, ReadinessCheck[]>
    onOpen: (desktopID: string, sessionID: string) => void
    onNotice: (text: string) => void
  }

  let { api, ideas, online, readiness, onOpen, onNotice }: Props = $props()

  // The repository's own cap on a session's folders (cwd + extra_dirs).
  const maxFolders = 8

  type Failure = 'folder' | 'unavailable' | 'unpaired' | 'unreachable' | 'failed'

  let goal = $state('')
  // The saved idea the goal came from, if any.
  let fromIdea = $state('')
  let desktopID = $state('')
  let folders = $state<RegisteredFolder[] | null>(null)
  let templates = $state<FocusTemplate[]>([])
  let loadingOptions = $state(false)
  let optionsFailure = $state<Failure | null>(null)
  let dirs = $state<string[]>([])
  let template = $state('')
  // Whether the picked desk takes goal mode from a phone, and the switch.
  let deskGoalMode = $state(false)
  let goalMode = $state(true)
  // Whether the picked desk draws a visual plan, the switch, the kind the
  // person picked (else the template's), and whether the switch is what
  // turned goal mode off.
  let deskVisualPlan = $state(false)
  let visualPlan = $state(false)
  let visualPlanPicked = $state<FocusVisualPlan | null>(null)
  let goalModeMoved = $state(false)
  let sending = $state(false)
  let error = $state('')
  let readFor = ''

  const desktop = $derived(online.find((d) => d.id === desktopID) ?? null)
  const problems = $derived(readinessProblems(readiness[desktopID]))
  const blocked = $derived(blocksTasks(readiness[desktopID]))
  const saved = $derived(sortedIdeas(ideas.ideas))
  // An empty template is the desk's own default, dev.
  const visualPlanKind = $derived(visualPlanPicked ?? defaultVisualPlan(templates.find((x) => x.id === (template || 'dev')) ?? null))

  function toggleVisualPlan(on: boolean) {
    visualPlan = on
    const next = visualPlanGoalMode(on, goalMode, goalModeMoved)
    goalMode = next.goalMode
    goalModeMoved = next.moved
  }

  function failureOf(err: unknown): Failure {
    if (!(err instanceof APIRequestError)) return 'unreachable'
    if (err.status === 401) return 'unpaired'
    if (err.status === 403) return 'folder'
    if (err.status === 503) return 'unavailable'
    return 'failed'
  }

  async function pick(id: string) {
    desktopID = id
    dirs = []
    template = ''
    folders = null
    deskGoalMode = false
    goalMode = true
    deskVisualPlan = false
    visualPlan = false
    visualPlanPicked = null
    goalModeMoved = false
    optionsFailure = null
    const d = online.find((x) => x.id === id)
    if (!d) return
    readFor = id
    loadingOptions = true
    try {
      const target = targetOf(d)
      const [f, tpl] = await Promise.all([api.folders(target), api.templates(target).catch(() => [] as FocusTemplate[])])
      if (readFor !== id) return
      folders = f.folders.filter((x) => x.exists)
      deskGoalMode = f.goalMode
      deskVisualPlan = f.visualPlan
      templates = tpl
      if (folders.length === 1) dirs = [folders[0].path]
    } catch (err) {
      if (readFor === id) optionsFailure = failureOf(err)
    } finally {
      if (readFor === id) loadingOptions = false
    }
  }

  // One computer: nothing to choose. The one chosen goes away: choose again.
  $effect(() => {
    if (desktopID && !online.some((d) => d.id === desktopID)) desktopID = ''
    if (!desktopID && online.length === 1) void pick(online[0].id)
  })

  function toggleDir(path: string, checked: boolean) {
    if (checked) {
      if (dirs.includes(path) || dirs.length >= maxFolders) return
      dirs = [...dirs, path]
    } else {
      dirs = dirs.filter((d) => d !== path)
    }
  }

  function templateName(tpl: FocusTemplate): string {
    return (tpl.builtin ? templateText(tpl.id, $t.focus.templates)?.name : '') || tpl.name || tpl.id
  }

  async function keep() {
    error = ''
    if (!goal.trim()) {
      error = $t.mobileApp.newTask.goalRequired
      return
    }
    if (!fromIdea) await ideas.add(goal)
    goal = ''
    fromIdea = ''
    onNotice($t.mobileApp.newTask.saved)
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    if (sending) return
    error = ''
    if (!goal.trim()) {
      error = $t.mobileApp.newTask.goalRequired
      return
    }
    if (!desktop) {
      await keep()
      return
    }
    if (dirs.length === 0) {
      error = $t.mobileApp.newTask.folderRequired
      return
    }
    sending = true
    try {
      const askGoal = deskGoalMode && goalMode
      const created = await createTask(api, targetOf(desktop), newTaskRequest(goal, dirs, template, askGoal, deskVisualPlan && visualPlan ? visualPlanKind : ''))
      if (fromIdea) await ideas.markSent(fromIdea, desktop, created.session_id, goal)
      goal = ''
      fromIdea = ''
      // Asked to finish by itself, but this desk is too old to take it.
      if (askGoal && created.waitsForApproval) onNotice($t.mobileApp.newTask.waitsForApproval)
      onOpen(desktop.id, created.session_id)
    } catch (err) {
      error = $t.mobileApp.sendFailures[failureOf(err)]
    } finally {
      sending = false
    }
  }

  function use(item: Idea) {
    goal = item.text
    fromIdea = item.id
    window.scrollTo(0, 0)
  }

  let removing = $state<Idea | null>(null)
  async function remove() {
    const item = removing
    removing = null
    if (item) await ideas.remove(item.id)
  }
</script>

<section class="new" aria-labelledby="phone-new-task-title">
  <form onsubmit={submit}>
    <h1 id="phone-new-task-title">{$t.mobileApp.newTask.title}</h1>
    <p class="hint">{deskGoalMode && goalMode ? $t.mobileApp.newTask.hintGoalMode : $t.mobileApp.newTask.hint}</p>
    <label class="sr-only" for="phone-task-goal">{$t.mobileApp.goalLabel}</label>
    <textarea id="phone-task-goal" rows="4" data-testid="phone-task-goal" placeholder={$t.mobileApp.newTask.goalPlaceholder} bind:value={goal} disabled={sending}></textarea>

    {#if online.length === 0}
      <p class="hint" data-testid="phone-task-nodesk">{$t.mobileApp.newTask.noComputer}</p>
    {:else}
      <fieldset>
        <legend>{$t.mobileApp.newTask.computerLabel}</legend>
        <!-- Each control is named by its own visible text (aria-labelledby):
             iOS otherwise read the radio's value (a URL) and "on" for a
             checkbox. -->
        {#each online as d, i (d.id)}
          <label class="choice">
            <input type="radio" id="phone-task-desk-{i}" name="desktop" aria-labelledby="phone-task-desk-{i}-name" checked={desktopID === d.id} onchange={() => void pick(d.id)} data-testid="phone-task-desktop" />
            <span id="phone-task-desk-{i}-name">{d.name}</span>
          </label>
        {/each}
      </fieldset>

      {#if desktop && problems.length > 0}
        <div class="readiness" class:blocked data-testid="phone-task-readiness">
          {#if blocked}<strong>{$t.mobileApp.notReadyToSend}</strong>{/if}
          {#each problems as check (check.id)}
            <span>{readinessLine(check, $t.mobileApp.readiness)}</span>
          {/each}
        </div>
      {/if}

      {#if desktop}
        {#if loadingOptions}
          <p class="hint">{$t.mobileApp.loadingFolders}</p>
        {:else if optionsFailure}
          <p class="error" role="alert">{$t.mobileApp.sendFailures[optionsFailure]}</p>
        {:else if folders}
          <fieldset>
            <legend>{$t.mobileApp.folderLabel}</legend>
            <p class="hint">{$t.mobileApp.folderHint}</p>
            {#if folders.length === 0}<p class="hint" data-testid="phone-task-nofolder">{$t.mobileApp.noFolders}</p>{/if}
            {#each folders as folder, i (folder.path)}
              {@const at = dirs.indexOf(folder.path)}
              <label class="choice">
                <input type="checkbox" id="phone-task-folder-{i}" aria-labelledby="phone-task-folder-{i}-name" checked={at >= 0} disabled={at < 0 && dirs.length >= maxFolders} onchange={(e) => toggleDir(folder.path, (e.currentTarget as HTMLInputElement).checked)} data-testid="phone-task-folder" />
                <span class="folder">
                  <strong id="phone-task-folder-{i}-name">{folder.name}{#if at === 0} · {$t.mobileApp.folderPrimary}{/if}</strong>
                  <small class="mono">{folder.path}</small>
                </span>
              </label>
            {/each}
          </fieldset>
          {#if templates.length > 0}
            <label class="field">
              <span>{$t.mobileApp.templateLabel}</span>
              <select bind:value={template} data-testid="phone-task-template">
                <!-- An empty template is the desk's own default, dev. -->
                <option value="">{templateName(templates.find((x) => x.id === 'dev') ?? templates[0])}</option>
                {#each templates.filter((x) => x.id !== 'dev') as tpl (tpl.id)}
                  <option value={tpl.id}>{templateName(tpl)}</option>
                {/each}
              </select>
            </label>
          {/if}
          {#if deskVisualPlan}
            <div class="goal-mode">
              <label class="choice">
                <input type="checkbox" role="switch" id="phone-task-visual-plan" aria-labelledby="phone-task-visual-plan-label" checked={visualPlan} onchange={(e) => toggleVisualPlan((e.currentTarget as HTMLInputElement).checked)} disabled={sending} data-testid="phone-task-visual-plan" />
                <span id="phone-task-visual-plan-label">{$t.mobileApp.newTask.visualPlan}</span>
              </label>
              {#if visualPlan}
                <div class="kinds" role="radiogroup" aria-labelledby="phone-task-visual-plan-label">
                  {#each FOCUS_VISUAL_PLANS as kind (kind)}
                    <label class="choice">
                      <input type="radio" name="visual-plan-kind" id="phone-task-visual-plan-{kind}" aria-labelledby="phone-task-visual-plan-{kind}-label" checked={visualPlanKind === kind} onchange={() => (visualPlanPicked = kind)} disabled={sending} data-testid="phone-task-visual-plan-{kind}" />
                      <span id="phone-task-visual-plan-{kind}-label">{$t.mobileApp.newTask.visualPlanKind[kind]}</span>
                    </label>
                  {/each}
                </div>
                {#if deskGoalMode && goalMode}
                  <p class="hint warn" data-testid="phone-task-visual-plan-auto">{$t.mobileApp.newTask.visualPlanAuto}</p>
                {:else if goalModeMoved}
                  <p class="hint" data-testid="phone-task-visual-plan-moved">{$t.mobileApp.newTask.visualPlanMoved}</p>
                {/if}
              {:else}
                <p class="hint">{$t.mobileApp.newTask.visualPlanHint}</p>
              {/if}
            </div>
          {/if}
          {#if deskGoalMode}
            <div class="goal-mode">
              <label class="choice">
                <input type="checkbox" role="switch" id="phone-task-goal-mode" aria-labelledby="phone-task-goal-mode-label" checked={goalMode} onchange={(e) => { goalMode = (e.currentTarget as HTMLInputElement).checked; goalModeMoved = false }} disabled={sending} data-testid="phone-task-goal-mode" />
                <span id="phone-task-goal-mode-label">{$t.mobileApp.newTask.goalMode}</span>
              </label>
              <p class="hint">{$t.mobileApp.newTask.goalModeHint}</p>
            </div>
          {/if}
        {/if}
      {/if}
    {/if}

    {#if error}<p class="error" role="alert" data-testid="phone-task-error">{error}</p>{/if}

    <div class="actions">
      {#if desktop}
        <button type="submit" class="btn btn-primary" disabled={sending || blocked || dirs.length === 0} data-testid="phone-task-send">{sending ? $t.mobileApp.sending : $t.mobileApp.send}</button>
      {/if}
      <button type="button" class="btn {desktop ? 'btn-ghost' : 'btn-primary'}" disabled={sending} onclick={() => void keep()} data-testid="phone-task-keep">{$t.mobileApp.newTask.saveForLater}</button>
    </div>
  </form>

  {#if saved.length > 0}
    <div class="saved" data-testid="phone-task-saved">
      <h2>{$t.mobileApp.newTask.savedTitle}</h2>
      {#each saved as item (item.id)}
        <div class="idea" data-testid="phone-task-idea">
          <span class="idea-title" data-content>{ideaTitle(item)}</span>
          {#if item.sent}
            <span class="hint">{$t.mobileApp.sentTo(item.sent.desktopName, '')}</span>
            {#if item.sent.sessionID && online.some((d) => d.id === item.sent?.desktopID)}
              <button type="button" class="btn btn-ghost btn-sm" onclick={() => item.sent?.sessionID && onOpen(item.sent.desktopID, item.sent.sessionID)}>{$t.mobileApp.newTask.openTask}</button>
            {/if}
          {:else}
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => use(item)} data-testid="phone-task-idea-use">{$t.mobileApp.sendIdea}</button>
          {/if}
          <button type="button" class="btn btn-ghost btn-sm" onclick={() => (removing = item)}>{$t.mobileApp.deleteIdea}</button>
        </div>
      {/each}
    </div>
  {/if}
</section>

{#if removing}
  <ConfirmSheet question={$t.mobileApp.confirmDeleteIdea} confirmLabel={$t.mobileApp.deleteIdea} onConfirm={() => void remove()} onCancel={() => (removing = null)} />
{/if}

<style>
  .new,
  form,
  .saved {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  h1 {
    margin: 0;
    font-size: var(--text-xl);
    font-family: var(--font-display);
  }
  h2 {
    margin: var(--space-2) 0 0;
    font-size: var(--text-xs);
    font-weight: 600;
    color: var(--text-tertiary);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  textarea,
  select {
    width: 100%;
    box-sizing: border-box;
    padding: var(--space-3);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--surface);
    color: var(--text-primary);
    font: inherit;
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
  .goal-mode {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }
  .kinds {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--space-4);
    padding-left: var(--space-4);
  }
  .hint.warn {
    color: var(--warning);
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
  .readiness {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    font-size: var(--text-sm);
    color: var(--warning);
  }
  .readiness.blocked {
    color: var(--error);
  }
  .error {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--error);
  }
  .actions {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .actions .btn {
    min-height: 48px;
  }
  .idea {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
  }
  .idea-title {
    flex: 1 1 100%;
    font-weight: 600;
  }
</style>
