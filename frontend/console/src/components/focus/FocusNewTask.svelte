<script lang="ts">
  // "New task" on the focus home: a folder (recent ones, or a path the
  // server checks as it will on create — the same picker as New chat in a
  // folder), a one-line goal, and, in a git repository, isolation in a
  // worktree. A template picks the pipeline's stages (development unless
  // another is chosen), and how much the task decides by itself (goal mode).
  // End-to-end goals and the second opinion review (another tier reviews
  // the first round of each review stage) are opt-in, off by default.
  // Creating it starts a session with a pipeline; the pipeline screen then
  // sends the goal as the first turn. Only the folder, the goal and Start
  // are always shown: everything else folds under "More options", whose
  // header says what Start does with the defaults. It opens by itself when
  // an option holds another value or keeps Start disabled, and remembers
  // the person's own choice per browser.
  import { onDestroy, onMount, tick, untrack } from 'svelte'
  import { t } from '../../i18n'
  import { botRefusal, templateTeam } from '../../lib/focusBots'
  import { APIRequestError, addFocusQueue, checkSessionFolder, createBoardTask, createFocusPipeline, listAgentRuntimeSubagents, listFocusEngines, listFocusTemplates, listRecentSessionFolders, type SessionFolder } from '../../lib/api'
  import { engineOptions, engineRequest } from '../../lib/focusEngine'
  import { autonomyRequest, e2eRequest, defaultVisualPlan, isolateDefault, isolateOffHint, isolateRequest, visualPlanAutonomy, FOCUS_AUTONOMY_LEVELS, FOCUS_VISUAL_PLANS, defaultExecTier, defaultSecondOpinionTier, execTierChoices, secondOpinionTierChoices, stageLabel, templateText, type ExecTierChoice, type FocusAutonomy, type FocusVisualPlan, type SecondOpinionTierChoice } from '../../lib/focus'
  import { shortCwdLabel } from '../../lib/sessionLabels'
  import { clipboardImageFiles, filesToAttachments } from '../../lib/chatAttachments'
  import { stashKickoffAttachments } from '../../lib/focusKickoff'
  import { freeSlots } from '../../lib/focusQueue'
  import { changedOptions, optionsMustOpen, readOptionsOpen, writeOptionsOpen } from '../../lib/focusNewTaskOptions'
  import type { FocusEngine, FocusQueue as FocusQueueState, FocusTemplate } from '../../lib/types'
  import FolderPickerDialog from '../FolderPickerDialog.svelte'
  import type { FocusTaskFromChat } from '../../lib/focusChat'
  import type { BoardDraft } from '../../lib/focusMain'

  interface Props {
    active?: boolean
    onCreated: (sessionId: string) => void
    onCancel: () => void
    // The desk's task queue (focus-first phase 6). With it the task goes
    // through the queue: it starts now when a running slot is free and
    // waits its turn when none is. Without it (an older desk) the task is
    // created at once, as before.
    queue?: FocusQueueState | null
    onQueued?: () => void
    // "Make a task" from a focus chat (docs/plans/focus-chat W4): the
    // chat's folder, the drafted goal and background, filled in for the
    // person to edit before they start it.
    fromChat?: FocusTaskFromChat | null
    // A task drafted from the board's input (Focus v3 phase 4): the goal,
    // a folder only when the registered folders leave no doubt (else their
    // candidates), and the request id Start sends. The server holds such a
    // task in plan mode until its plan is approved, so how much it decides
    // by itself is fixed: goal mode after the plan.
    boardDraft?: BoardDraft | null
  }

  let { active = true, onCreated, onCancel, queue = null, onQueued, fromChat = null, boardDraft = null }: Props = $props()

  let free = $derived(queue ? freeSlots(queue) : 0)
  let queueing = $derived(!!queue && free === 0)

  type Check =
    | { state: 'idle' }
    | { state: 'checking' }
    | { state: 'ok'; folder: SessionFolder }
    | { state: 'error'; message: string }

  let recent = $state<SessionFolder[]>([])
  let path = $state('')
  let folderInput: HTMLInputElement | undefined = $state()
  $effect(() => {
    if (active && !fromChat && !boardDraft?.cwd) folderInput?.focus()
  })
  let goal = $state('')
  let background = $state('')
  let backgroundOpen = $state(true)
  // Worktree isolation follows the server's default for the folder and
  // template (isolateDefault) until the person changes the checkbox; only
  // then does the request carry isolate (isolateRequest).
  let isolateTouched = $state(false)
  let isolatePicked = $state(false)
  let templates = $state<FocusTemplate[]>([])
  let templatesSkipped = $state(0)
  let templateId = $state('dev')
  // How much the task decides by itself. The default runs it to the end
  // (focus-first-autonomy.md, A8): goal mode from the plan gate on, calling
  // the developer only for a critical stop.
  // The sheet is remounted for each board draft ({#key} on the board), so
  // its first value is the one that holds.
  let autonomy = $state<FocusAutonomy>(untrack(() => boardDraft) ? 'plan' : 'auto')
  // The visual plan is opt-in per task: the plan carries screen sketches
  // or a diagram, shown at the plan gate. Its kind follows the template
  // until the developer picks one; turning it on moves "run to the end"
  // to "I approve the plan" (autonomyMoved), so the picture is seen first.
  let visualPlan = $state(false)
  let visualPlanPicked = $state<FocusVisualPlan | null>(null)
  let autonomyMoved = $state(false)
  // End-to-end goals (computer_use or @Browser) are opt-in per task.
  let e2e = $state(false)
  // Delegated web screen checks: on by default. The server turns them on only
  // when the template touches a web UI and a checker is installed ("auto").
  let screenChecks = $state(true)
  // Aside's regular (signed-in) window for those checks: off by default,
  // the incognito window is.
  let regularWindow = $state(false)
  // The second opinion review is opt-in per task, on a tier picked here.
  let secondOpinion = $state(false)
  let harnessProposal = $state(false)
  let verifyPromotion = $state(false)
  let secondOpinionTier = $state('')
  let secondOpinionChoices = $state<SecondOpinionTierChoice[]>([])
  let secondOpinionLoaded = $state(false)
  let secondOpinionRequested = false
  let secondOpinionChoice = $derived(secondOpinionChoices.find((c) => c.name === secondOpinionTier) ?? null)
  // Build and fix turns on another tier (#1293), opt-in per task; the tiers
  // load with the second opinion's, the first time either box is ticked.
  let execTierOn = $state(false)
  // The task's engine (focus v3): Auto (the tiers) or a registered engine,
  // the development default picked first. An older server lists none and
  // the field is not shown.
  let engines = $state<FocusEngine[]>([])
  let engineDefault = $state('')
  let enginePicked = $state('auto')
  let execTier = $state('')
  let execChoices = $state<ExecTierChoice[]>([])
  let execChoice = $derived(execChoices.find((c) => c.name === execTier) ?? null)
  let check = $state<Check>({ state: 'idle' })
  let busy = $state(false)
  let error = $state('')
  let timer: ReturnType<typeof setTimeout> | null = null
  let checkSeq = 0
  // The folder picker dialog (#picker), opened by "Browse…" next to the
  // folder field — the same server-backed browser as the Files panel's "+",
  // shared via FolderPickerDialog. Each extra-folder row has its own
  // Browse… too; the target says which field the open dialog fills.
  type BrowseTarget = { kind: 'primary' } | { kind: 'extra'; id: number }
  let browseTarget = $state<BrowseTarget | null>(null)
  let browseOpener: HTMLElement | null = null

  // Extra folders (beyond the primary one above): each row checks itself
  // live, same as the primary field, but an empty row is just not sent —
  // only a non-empty path has to resolve before Start is enabled. Capped
  // at maxExtraDirs so the total (primary + extras) stays within the
  // server's limit.
  const maxExtraDirs = 7
  type ExtraRow = { id: number; path: string; check: Check }
  let extraDirs = $state<ExtraRow[]>([])
  let nextExtraId = 0
  const extraTimers = new Map<number, ReturnType<typeof setTimeout>>()
  const extraCheckSeq = new Map<number, number>()

  // Images pasted into the goal field (#1159): held here until start()
  // converts them and hands them to the pipeline's first turn — the
  // session the server will attach them to doesn't exist yet.
  let images = $state<File[]>([])
  let imagePreviews = $state(new Map<string, string>())

  // A per-File identity, not a name/size/lastModified string: two paste
  // events in the same millisecond can otherwise produce two
  // clipboard-<ts>.<ext> Files with identical name, size and lastModified,
  // colliding on one key (one blob URL overwriting the other, and a keyed
  // {#each} seeing a duplicate key). A WeakMap keyed on the File object
  // itself can't collide this way, however fast two pastes land.
  let imageIds = new WeakMap<File, string>()
  let nextImageId = 0

  function imageKey(file: File): string {
    let id = imageIds.get(file)
    if (id === undefined) {
      id = `img-${nextImageId++}`
      imageIds.set(file, id)
    }
    return id
  }

  function addImages(files: File[]) {
    for (const file of files) {
      images = [...images, file]
      imagePreviews = new Map([...imagePreviews, [imageKey(file), URL.createObjectURL(file)]])
    }
  }

  function removeImage(index: number) {
    const file = images[index]
    const key = imageKey(file)
    const preview = imagePreviews.get(key)
    if (preview) URL.revokeObjectURL(preview)
    imagePreviews.delete(key)
    imagePreviews = new Map(imagePreviews)
    images = images.filter((_, i) => i !== index)
  }

  function onGoalPaste(e: ClipboardEvent) {
    if (!e.clipboardData) return
    const files = clipboardImageFiles(e.clipboardData.items, images.length)
    if (files.length === 0) return
    e.preventDefault()
    addImages(files)
  }

  // The goal field is a multi-line textarea, so plain Enter inserts a
  // newline (its native behavior, not form submission). ⌘/Ctrl+Enter
  // starts the task instead, same as the Start button.
  function onGoalKeydown(e: KeyboardEvent) {
    if (e.key !== 'Enter' || !(e.metaKey || e.ctrlKey)) return
    e.preventDefault()
    if (canStart) void start()
  }

  let folder = $derived(check.state === 'ok' ? check.folder : null)
  // Every extra row with a non-empty path must resolve to 'ok' (an empty
  // row is just not sent, so it never blocks Start).
  let extraDirsValid = $derived(extraDirs.every((row) => row.path.trim() === '' || row.check.state === 'ok'))

  // The tiers load the first time the box is ticked.
  $effect(() => {
    if ((!secondOpinion && !execTierOn) || secondOpinionRequested) return
    secondOpinionRequested = true
    void listAgentRuntimeSubagents()
      .then((resp) => {
        secondOpinionChoices = secondOpinionTierChoices(resp.tiers ?? [], resp.default_tier ?? '')
        if (!secondOpinionTier) secondOpinionTier = defaultSecondOpinionTier(secondOpinionChoices)
        execChoices = execTierChoices(resp.tiers ?? [], resp.default_tier ?? '')
        if (!execTier) execTier = defaultExecTier(execChoices)
      })
      .catch(() => {
        secondOpinionChoices = []
        execChoices = []
      })
      .finally(() => {
        secondOpinionLoaded = true
      })
  })
  let template = $derived(templates.find((item) => item.id === templateId) ?? null)
  let visualPlanKind = $derived(visualPlanPicked ?? defaultVisualPlan(template))
  let isolateDefaultValue = $derived(isolateDefault(folder, template))
  let isolate = $derived(isolateTouched ? isolatePicked : isolateDefaultValue)

  function toggleVisualPlan() {
    const next = visualPlanAutonomy(visualPlan, autonomy, autonomyMoved)
    autonomy = next.level
    autonomyMoved = next.moved
  }

  // A template that names bots: its team, and images its first message
  // cannot take yet (they stay in the form).
  let team = $derived(template ? templateTeam(template, (id) => stageLabel({ template: template!.builtin ? template!.id : undefined, stages: template!.stages }, id, $t.focus), $t.focus.bots) : [])
  let botImages = $derived(team.length > 0 && images.length > 0)
  let canStart = $derived(!!folder && !!goal.trim() && extraDirsValid && !busy && !botImages && (!secondOpinion || !!secondOpinionChoice) && (!execTierOn || !!execChoice))

  const storage = typeof localStorage === 'undefined' ? null : localStorage
  // The template preselected on mount (the server's default for new tasks).
  let defaultTemplateId = $state('dev')
  let optionsOpen = $state(readOptionsOpen(storage))
  let optionsState = $derived({
    defaultTemplateId,
    templateId,
    autonomy,
    extraDirs: extraDirs.length,
    isolateChanged: !!folder?.repo_root && isolate !== isolateDefaultValue,
    visualPlan,
    screenChecks,
    regularWindow,
    e2e,
    secondOpinion,
    execTier: execTierOn,
    harnessProposal,
    verifyPromotion,
  })
  let optionsChanged = $derived(changedOptions(optionsState))
  // Something inside the section that keeps Start disabled.
  let optionsProblem = $derived(
    botImages ||
      extraDirs.some((row) => row.check.state === 'error') ||
      (secondOpinionLoaded && ((secondOpinion && !secondOpinionChoice) || (execTierOn && !execChoice))),
  )
  let optionsForced = $derived(optionsMustOpen(optionsState, optionsProblem))
  $effect(() => {
    if (optionsForced) untrack(() => { optionsOpen = true })
  })
  let summaryTemplate = $derived(template ? templateName(template) : (templateText(templateId, $t.focus.templates)?.name ?? templateId))

  function toggleOptions() {
    optionsOpen = !optionsOpen
    writeOptionsOpen(storage, optionsOpen)
  }

  // A built-in template is shown in the console's language; a workspace
  // one as written.
  function templateName(item: FocusTemplate): string {
    return (item.builtin && templateText(item.id, $t.focus.templates)?.name) || item.name
  }

  function templateDescription(item: FocusTemplate): string {
    return (item.builtin && templateText(item.id, $t.focus.templates)?.description) || item.description || ''
  }

  function templateStages(item: FocusTemplate): string {
    return item.stages.map((s) => stageLabel({ template: item.builtin ? item.id : undefined, stages: item.stages }, s.id, $t.focus)).join(' → ')
  }

  onMount(async () => {
    if (boardDraft) {
      goal = boardDraft.goal
      if (boardDraft.cwd) {
        path = boardDraft.cwd
        void runCheck(boardDraft.cwd)
      }
    }
    if (fromChat) {
      goal = fromChat.goal
      background = fromChat.background
      backgroundOpen = !!fromChat.background
      if (fromChat.cwd) {
        path = fromChat.cwd
        void runCheck(fromChat.cwd)
      }
    }
    void listRecentSessionFolders().then((list) => { recent = list }).catch(() => { recent = [] })
    void listFocusEngines().then((list) => {
      engines = list.engines ?? []
      engineDefault = list.defaults?.dev ?? ''
      enginePicked = engineDefault || 'auto'
    }).catch(() => { engines = [] })
    try {
      const listed = await listFocusTemplates()
      templates = listed.templates
      templatesSkipped = listed.diagnostics.length
      // Preselect the template chosen for new tasks (a built-in's copy,
      // focus-first 3b), when it is listed.
      if (listed.default && listed.templates.some((item) => item.id === listed.default)) {
        templateId = listed.default
        defaultTemplateId = listed.default
      }
    } catch {
      // An older server: only the development pipeline.
      templates = []
    }
  })

  onDestroy(() => {
    if (timer) clearTimeout(timer)
    for (const t of extraTimers.values()) clearTimeout(t)
    for (const url of imagePreviews.values()) URL.revokeObjectURL(url)
  })

  function checkError(err: unknown): string {
    if (err instanceof APIRequestError && err.status === 404) return $t.focus.newTask.notFound
    if (err instanceof APIRequestError && err.status === 400) return $t.focus.newTask.notAFolder
    return err instanceof Error ? err.message : String(err)
  }

  async function runCheck(value: string) {
    const seq = ++checkSeq
    check = { state: 'checking' }
    try {
      const found = await checkSessionFolder(value)
      if (seq !== checkSeq) return
      check = { state: 'ok', folder: found }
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
  }

  function openBrowser(target: BrowseTarget, e: MouseEvent) {
    browseOpener = e.currentTarget as HTMLElement
    browseTarget = target
  }

  // Focus goes back to the button that opened the dialog, so a keyboard
  // user lands where they were instead of at the top of the page.
  function closeBrowser() {
    browseTarget = null
    const opener = browseOpener
    browseOpener = null
    void tick().then(() => opener?.focus())
  }

  // The dialog opens at the folder its field already holds, else at the
  // primary folder, else (undefined) at the server's home folder.
  function browseStartPath(): string | undefined {
    const target = browseTarget
    if (target?.kind === 'extra') {
      const row = extraDirs.find((item) => item.id === target.id)
      if (row?.check.state === 'ok') return row.check.folder.path
    }
    return folder?.path
  }

  // The dialog hands back an absolute, server-verified folder path — run the
  // same check a typed path gets, right away rather than debounced.
  function onBrowsePicked(picked: string) {
    const target = browseTarget
    closeBrowser()
    if (!target) return
    if (target.kind === 'extra') {
      const pending = extraTimers.get(target.id)
      if (pending) clearTimeout(pending)
      extraDirs = extraDirs.map((row) => (row.id === target.id ? { ...row, path: picked } : row))
      void runExtraCheck(target.id, picked)
      return
    }
    if (timer) clearTimeout(timer)
    error = ''
    path = picked
    void runCheck(picked)
  }

  // On the window, not the modal: opening a folder replaces the list, which
  // drops focus to <body>, and a keydown there never reaches the modal. A
  // field inside the dialog that uses Escape itself stops the event first.
  function onBrowserKeydown(e: KeyboardEvent) {
    if (!browseTarget || e.key !== 'Escape') return
    e.preventDefault()
    closeBrowser()
  }

  let browserModalEl: HTMLDivElement | undefined = $state()

  $effect(() => {
    if (browseTarget) void tick().then(() => browserModalEl?.focus())
  })

  function addExtraRow(initialPath = '', initialCheck: Check = { state: 'idle' }) {
    if (extraDirs.length >= maxExtraDirs) return
    extraDirs = [...extraDirs, { id: nextExtraId++, path: initialPath, check: initialCheck }]
  }

  // A recent folder is already a checked SessionFolder, so the row starts
  // 'ok' instead of re-running the live check.
  function addExtraFromRecent(item: SessionFolder) {
    if (folder?.path === item.path || extraDirs.some((row) => row.path === item.path)) return
    addExtraRow(item.path, { state: 'ok', folder: item })
  }

  function removeExtraRow(id: number) {
    const t = extraTimers.get(id)
    if (t) clearTimeout(t)
    extraTimers.delete(id)
    extraCheckSeq.delete(id)
    extraDirs = extraDirs.filter((row) => row.id !== id)
  }

  function setExtraCheck(id: number, next: Check) {
    extraDirs = extraDirs.map((row) => (row.id === id ? { ...row, check: next } : row))
  }

  async function runExtraCheck(id: number, value: string) {
    const seq = (extraCheckSeq.get(id) ?? 0) + 1
    extraCheckSeq.set(id, seq)
    setExtraCheck(id, { state: 'checking' })
    try {
      const found = await checkSessionFolder(value)
      if (extraCheckSeq.get(id) !== seq) return
      setExtraCheck(id, { state: 'ok', folder: found })
    } catch (err) {
      if (extraCheckSeq.get(id) === seq) setExtraCheck(id, { state: 'error', message: checkError(err) })
    }
  }

  function onExtraPathInput(id: number, value: string) {
    const existing = extraTimers.get(id)
    if (existing) clearTimeout(existing)
    extraCheckSeq.set(id, (extraCheckSeq.get(id) ?? 0) + 1)
    const trimmed = value.trim()
    if (!trimmed) {
      setExtraCheck(id, { state: 'idle' })
      return
    }
    setExtraCheck(id, { state: 'checking' })
    extraTimers.set(id, setTimeout(() => void runExtraCheck(id, trimmed), 250))
  }

  async function start() {
    if (!canStart || !folder) return
    busy = true
    error = ''
    try {
      // Converted before the session exists: a conversion failure (a Blob
      // read error) must not leave an orphaned pipeline on the server with
      // no way back to it.
      const attachments = images.length > 0 ? await filesToAttachments(images) : null
      const extraPaths = extraDirs
        .map((row) => row.path.trim())
        .filter((p) => p !== '')
      const request = {
        goal: goal.trim(),
        cwd: folder.path,
        // Left out unless the person changed it: the server decides.
        ...isolateRequest(isolateTouched, isolate, folder),
        ...(extraPaths.length > 0 ? { extra_dirs: extraPaths } : {}),
        // Always named: a server with a chosen default would otherwise start
        // the task from that one, not from the template shown here.
        ...(template ? { template: template.id } : {}),
        ...autonomyRequest(autonomy),
        ...(visualPlan ? { visual_plan: visualPlanKind } : {}),
        ...e2eRequest(e2e, screenChecks, regularWindow),
        ...(secondOpinion && secondOpinionChoice ? { second_opinion: { tier: secondOpinionChoice.name } } : {}),
        ...(harnessProposal ? { harness_proposal: true } : {}),
        ...(verifyPromotion ? { verify_promotion: true } : {}),
        ...(execTierOn && execChoice ? { exec_tier: execChoice.name } : {}),
        // A task with bots runs on its bots' engines; an execution tier
        // keeps it on the tiers.
        ...(!execTierOn && team.length === 0 && engines.length > 0 ? engineRequest(enginePicked, engineDefault) : {}),
        ...(fromChat ? { from_chat: fromChat.sessionId, ...(background.trim() ? { from_chat_background: background.trim() } : {}) } : {}),
      }
      if (boardDraft) {
        // The board's own route: held in plan mode until the plan is
        // approved; through the queue when the desk has one; the same
        // request id opens the same task on a second click.
        const made = await createBoardTask({ ...request, request_id: boardDraft.requestId })
        if (made.queued || !made.session_id) {
          onQueued?.()
          return
        }
        if (attachments && !made.repeated) stashKickoffAttachments(made.session_id, attachments)
        onCreated(made.session_id)
        return
      }
      if (queue) {
        // The server decides: started now (this console sends the first
        // turn, images included) or queued (the server sends it later).
        const added = await addFocusQueue(request)
        if (added.queued || !added.session_id) {
          onQueued?.()
          return
        }
        if (attachments) stashKickoffAttachments(added.session_id, attachments)
        onCreated(added.session_id)
        return
      }
      const created = await createFocusPipeline(request)
      if (attachments) stashKickoffAttachments(created.session_id, attachments)
      onCreated(created.session_id)
    } catch (err) {
      const refusal = err instanceof APIRequestError ? botRefusal(err.payload?.code, $t.focus.bots) : ''
      error = refusal || $t.focus.newTask.failed(err instanceof Error ? err.message : String(err))
    } finally {
      busy = false
    }
  }
</script>

<form class="new-task" aria-label={$t.focus.newTask.title} data-testid="focus-new-task" onsubmit={(e) => { e.preventDefault(); void start() }}>
  <h3>{$t.focus.newTask.title}</h3>
  {#if boardDraft}
    <p class="status" data-testid="focus-new-from-board">{$t.focusMain.draftNote}</p>
    {#if boardDraft.candidates.length > 0}
      <div class="field">
        <span class="label">{$t.focusMain.candidates}</span>
        <div class="recent">
          {#each boardDraft.candidates as item (item.path)}
            <span class="folder-chip">
              <button type="button" class="folder" class:selected={path === item.path} title={item.path} onclick={() => { path = item.path; onPathInput() }} data-testid="focus-new-board-candidate">
                <span class="mono" data-content>{shortCwdLabel(item.path)}</span>
              </button>
            </span>
          {/each}
        </div>
      </div>
    {/if}
  {/if}
  {#if fromChat}
    <p class="from-chat">
      <span class="badge badge-default" data-testid="focus-new-from-chat" data-content>{$t.focusChat.task.fromChat(fromChat.title)}</span>
    </p>
    {#if fromChat.fallback}
      <p class="status" data-testid="focus-new-from-chat-fallback">{$t.focusChat.task.fallback}</p>
    {/if}
  {/if}

  {#if recent.length > 0}
    <div class="field">
      <span class="label">{$t.focus.newTask.recent}</span>
      <div class="recent">
        {#each recent as item (item.path)}
          <span class="folder-chip">
            <button type="button" class="folder" class:selected={folder?.path === item.path} title={item.path} onclick={() => pick(item)}>
              <span class="mono" data-content>{shortCwdLabel(item.path)}</span>
              {#if item.repo_root}<span class="tag">git</span>{/if}
            </button>
            <button
              type="button"
              class="folder-add"
              title={$t.focus.newTask.addExtraFolderTitle}
              aria-label={$t.focus.newTask.addExtraFolderTitle}
              disabled={extraDirs.length >= maxExtraDirs}
              onclick={() => addExtraFromRecent(item)}
              data-testid="focus-new-recent-add-extra"
            >+</button>
          </span>
        {/each}
      </div>
    </div>
  {/if}

  <div class="field">
    <label class="label" for="focus-new-folder">{$t.focus.newTask.folder}</label>
    <div class="folder-row">
      <input bind:this={folderInput} id="focus-new-folder" class="mono" type="text" bind:value={path} oninput={onPathInput} placeholder={$t.focus.newTask.folderPlaceholder} data-testid="focus-new-folder" autocomplete="off" />
      <button type="button" class="btn btn-secondary btn-sm" title={$t.focus.newTask.browseTitle} onclick={(e) => openBrowser({ kind: 'primary' }, e)} data-testid="focus-new-folder-browse">{$t.focus.newTask.browse}</button>
    </div>
    <p class="status" class:error={check.state === 'error'} data-testid="focus-new-folder-status">
      {#if check.state === 'checking'}{$t.focus.newTask.checking}
      {:else if check.state === 'error'}{check.message}
      {:else if folder}{folder.repo_root ? $t.focus.newTask.inRepo : $t.focus.newTask.notRepo}
      {/if}
    </p>
  </div>

  <div class="field">
    <label class="label" for="focus-new-goal">{$t.focus.newTask.goal}</label>
    <textarea id="focus-new-goal" rows="4" bind:value={goal} onpaste={onGoalPaste} onkeydown={onGoalKeydown} placeholder={$t.focus.newTask.goalPlaceholder} data-testid="focus-new-goal"></textarea>
    {#if images.length > 0}
      <div class="images" data-testid="focus-new-images">
        {#each images as file, i (imageKey(file))}
          <div class="image-card" data-testid="focus-new-image">
            <img class="image-thumb" src={imagePreviews.get(imageKey(file))} alt={file.name} />
            <button type="button" class="image-remove" aria-label={$t.focus.newTask.removeImage} title={$t.focus.newTask.removeImage} data-testid="focus-new-image-remove" onclick={() => removeImage(i)}>&times;</button>
          </div>
        {/each}
      </div>
    {/if}
  </div>

  {#if fromChat}
    <details class="field background" bind:open={backgroundOpen}>
      <summary class="label">{$t.focusChat.task.background}</summary>
      <p class="status">{$t.focusChat.task.backgroundHint}</p>
      <textarea rows="5" bind:value={background} maxlength="2000" aria-label={$t.focusChat.task.background} data-testid="focus-new-background"></textarea>
    </details>
  {/if}

  <button type="button" class="options-toggle" aria-expanded={optionsOpen} aria-controls="focus-new-options" onclick={toggleOptions} data-testid="focus-new-options-toggle">
    <span aria-hidden="true">{optionsOpen ? '▾' : '▸'}</span>
    <span>{$t.focus.newTask.options}</span>
    <span class="options-summary" data-testid="focus-new-options-summary">{$t.focus.newTask.optionsSummary(summaryTemplate, $t.focus.newTask.autonomy[autonomy], optionsChanged)}</span>
  </button>

  {#if optionsOpen}
    <div class="options" id="focus-new-options" data-testid="focus-new-options">
      <div class="field">
        <span class="label">{$t.focus.newTask.extraFolders}</span>
        <p class="status">{$t.focus.newTask.extraFoldersHint}</p>
        {#each extraDirs as row (row.id)}
          <div class="extra-row">
            <input
              class="mono"
              type="text"
              bind:value={row.path}
              oninput={() => onExtraPathInput(row.id, row.path)}
              placeholder={$t.focus.newTask.folderPlaceholder}
              data-testid="focus-new-extra-folder"
              autocomplete="off"
            />
            <button type="button" class="btn btn-ghost btn-sm" title={$t.focus.newTask.browseTitle} onclick={(e) => openBrowser({ kind: 'extra', id: row.id }, e)} data-testid="focus-new-extra-browse">{$t.focus.newTask.browse}</button>
            <button type="button" class="btn btn-ghost icon" aria-label={$t.focus.newTask.removeFolder} title={$t.focus.newTask.removeFolder} onclick={() => removeExtraRow(row.id)} data-testid="focus-new-extra-remove">&times;</button>
          </div>
          <p class="status" class:error={row.check.state === 'error'} data-testid="focus-new-extra-status">
            {#if row.check.state === 'checking'}{$t.focus.newTask.checking}
            {:else if row.check.state === 'error'}{row.check.message}
            {:else if row.check.state === 'ok'}{row.check.folder.repo_root ? $t.focus.newTask.inRepo : $t.focus.newTask.notRepo}
            {/if}
          </p>
        {/each}
        <div class="actions">
          <button type="button" class="btn btn-ghost" disabled={extraDirs.length >= maxExtraDirs} onclick={() => addExtraRow()} data-testid="focus-new-extra-add">{$t.focus.newTask.addFolder}</button>
          {#if extraDirs.length >= maxExtraDirs}<span class="status" data-testid="focus-new-extra-limit">{$t.focus.newTask.tooManyFolders}</span>{/if}
        </div>
      </div>

      {#if templates.length > 1}
        <div class="field">
          <label class="label" for="focus-new-template">{$t.focus.newTask.template}</label>
          <select id="focus-new-template" bind:value={templateId} data-testid="focus-new-template">
            {#each templates as item (item.id)}
              <option value={item.id}>{templateName(item)}{item.builtin ? '' : ` · ${$t.focus.newTask.templateCustom}`}</option>
            {/each}
          </select>
          {#if template}
            <p class="status" data-testid="focus-new-template-stages">
              {#if templateDescription(template)}<span data-content>{templateDescription(template)}</span> · {/if}{$t.focus.newTask.templateStages(templateStages(template))}
            </p>
          {/if}
          {#if team.length > 0}
            <p class="status" data-testid="focus-new-team">{$t.focus.bots.team(team.join(' · '))}</p>
          {/if}
          {#if botImages}
            <p class="status error" data-testid="focus-new-bot-images">{$t.focus.bots.noImages}</p>
          {/if}
          {#if templatesSkipped > 0}<p class="status error">{$t.focus.newTask.templateSkipped(templatesSkipped)}</p>{/if}
        </div>
      {/if}

      {#if folder?.repo_root}
        <label class="check">
          <input
            type="checkbox"
            checked={isolate}
            onchange={(e) => {
              isolateTouched = true
              isolatePicked = e.currentTarget.checked
            }}
            data-testid="focus-new-isolate"
          />
          {$t.focus.newTask.isolate}
        </label>
        {#if !isolate}
          <p class="status" data-testid="focus-new-isolate-off">{isolateOffHint(template, $t.focus.newTask)}</p>
        {/if}
      {/if}

      <div class="field" role="radiogroup" aria-label={$t.focus.newTask.autonomy.label}>
        <span class="label">{$t.focus.newTask.autonomy.label}</span>
        {#each FOCUS_AUTONOMY_LEVELS as level (level)}
          <label class="check">
            <input type="radio" name="focus-new-autonomy" value={level} bind:group={autonomy} disabled={!!boardDraft} onchange={() => { autonomyMoved = false }} data-testid={`focus-new-autonomy-${level}`} />
            {$t.focus.newTask.autonomy[level]}
          </label>
        {/each}
        <p class="status" data-testid="focus-new-autonomy-hint">{boardDraft ? $t.focusMain.autonomyFixed : $t.focus.newTask.autonomy.hint[autonomy]}</p>
      </div>

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={visualPlan} onchange={toggleVisualPlan} data-testid="focus-new-visual-plan" />
          {$t.focus.newTask.visualPlan}
        </label>
        {#if visualPlan}
          <div class="sub" role="radiogroup" aria-label={$t.focus.newTask.visualPlan}>
            {#each FOCUS_VISUAL_PLANS as kind (kind)}
              <label class="check">
                <input type="radio" name="focus-new-visual-plan-kind" value={kind} checked={visualPlanKind === kind} onchange={() => { visualPlanPicked = kind }} data-testid={`focus-new-visual-plan-${kind}`} />
                {$t.focus.newTask.visualPlanKind[kind]}
              </label>
            {/each}
          </div>
          <p class="status" data-testid="focus-new-visual-plan-hint">{$t.focus.newTask.visualPlanHint}</p>
          {#if autonomyMoved}
            <p class="status" data-testid="focus-new-visual-plan-moved">{$t.focus.newTask.visualPlanMoved}</p>
          {:else if autonomy === 'auto'}
            <p class="status warn" data-testid="focus-new-visual-plan-auto">{$t.focus.newTask.visualPlanAuto}</p>
          {/if}
        {/if}
      </div>

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={screenChecks} disabled={e2e} data-testid="focus-new-screen-checks" />
          {$t.focus.newTask.screenChecks}
        </label>
        {#if screenChecks && !e2e}
          <p class="status" data-testid="focus-new-screen-checks-hint">{$t.focus.newTask.screenChecksHint}</p>
          <label class="check">
            <input type="checkbox" bind:checked={regularWindow} data-testid="focus-new-regular-window" />
            {$t.focus.newTask.regularWindow}
          </label>
          {#if regularWindow}<p class="status warn" data-testid="focus-new-regular-window-warn">{$t.focus.newTask.regularWindowWarn}</p>{/if}
        {/if}
      </div>

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={e2e} data-testid="focus-new-e2e" />
          {$t.focus.newTask.e2e}
        </label>
        {#if e2e}<p class="status" data-testid="focus-new-e2e-hint">{$t.focus.newTask.e2eHint}</p>{/if}
      </div>

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={secondOpinion} data-testid="focus-new-second-opinion" />
          {$t.focus.newTask.secondOpinion}
        </label>
        {#if secondOpinion}
          <p class="status" data-testid="focus-new-second-opinion-hint">{$t.focus.newTask.secondOpinionHint}</p>
          {#if secondOpinionChoices.length > 0}
            <label class="label" for="focus-new-second-opinion-tier">{$t.focus.newTask.secondOpinionTier}</label>
            <select id="focus-new-second-opinion-tier" bind:value={secondOpinionTier} data-testid="focus-new-second-opinion-tier">
              {#each secondOpinionChoices as choice (choice.name)}
                <option value={choice.name}>{$t.focus.newTask.secondOpinionTierOption(choice.name, choice.provider, choice.model)}</option>
              {/each}
            </select>
            {#if secondOpinionChoice?.sameAsChat}<p class="status warn" data-testid="focus-new-second-opinion-same">{$t.focus.newTask.secondOpinionSameModel}</p>{/if}
          {:else if secondOpinionLoaded}
            <p class="status error" data-testid="focus-new-second-opinion-none">{$t.focus.newTask.secondOpinionNoTiers}</p>
          {/if}
        {/if}
      </div>

      {#if engines.length > 0 && team.length === 0}
        <div class="field">
          <label class="label" for="focus-new-engine">{$t.focusEngine.newTask.label}</label>
          <select id="focus-new-engine" bind:value={enginePicked} disabled={execTierOn} data-testid="focus-new-engine">
            <option value="auto">{$t.focusEngine.auto}{engineDefault ? '' : ` ${$t.focusEngine.newTask.defaultMark}`}</option>
            {#each engineOptions(engines, $t.focusEngine) as o (o.ref)}
              <option value={o.ref} disabled={o.disabled}>{o.text}{o.ref === engineDefault ? ` ${$t.focusEngine.newTask.defaultMark}` : ''}</option>
            {/each}
          </select>
          <p class="status" data-testid="focus-new-engine-hint">{execTierOn ? $t.focusEngine.newTask.tierKeeps : $t.focusEngine.newTask.hint}</p>
        </div>
      {/if}

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={execTierOn} data-testid="focus-new-exec-tier" />
          {$t.focus.newTask.execTier}
        </label>
        {#if execTierOn}
          <p class="status" data-testid="focus-new-exec-tier-hint">{$t.focus.newTask.execTierHint}</p>
          {#if execChoices.length > 0}
            <label class="label" for="focus-new-exec-tier-select">{$t.focus.newTask.execTierLabel}</label>
            <select id="focus-new-exec-tier-select" bind:value={execTier} data-testid="focus-new-exec-tier-select">
              {#each execChoices as choice (choice.name)}
                <option value={choice.name}>{$t.focus.newTask.secondOpinionTierOption(choice.name, choice.provider, choice.model)}</option>
              {/each}
            </select>
            {#if execChoice?.resumeRisk}<p class="status warn" data-testid="focus-new-exec-tier-risk">{$t.focus.newTask.execTierResumeRisk}</p>{/if}
          {:else if secondOpinionLoaded}
            <p class="status error" data-testid="focus-new-exec-tier-none">{$t.focus.newTask.execTierNoTiers}</p>
          {/if}
        {/if}
      </div>

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={harnessProposal} data-testid="focus-new-harness" />
          {$t.focus.newTask.harnessProposal}
        </label>
        {#if harnessProposal}<p class="status" data-testid="focus-new-harness-hint">{$t.focus.newTask.harnessProposalHint}</p>{/if}
      </div>

      <div class="field">
        <label class="check">
          <input type="checkbox" bind:checked={verifyPromotion} data-testid="focus-new-promotion" />
          {$t.focus.newTask.verifyPromotion}
        </label>
        {#if verifyPromotion}<p class="status" data-testid="focus-new-promotion-hint">{$t.focus.newTask.verifyPromotionHint}</p>{/if}
      </div>
    </div>
  {/if}

  {#if error}<p class="status error">{error}</p>{/if}

  {#if queue}
    <p class="status" data-testid="focus-new-slots">{queueing ? $t.focus.newTask.slotsFull(queue.max_running) : $t.focus.newTask.slotFree(free)}</p>
    {#if queueing && images.length > 0}<p class="status" data-testid="focus-new-queue-images">{$t.focus.newTask.queueImages}</p>{/if}
  {/if}

  <div class="actions">
    <button type="submit" class="btn btn-primary" disabled={!canStart} data-testid="focus-new-start">{busy ? $t.focus.newTask.starting : queueing ? $t.focus.newTask.queueAdd : $t.focus.newTask.start}</button>
    <button type="button" class="btn btn-ghost" onclick={onCancel} data-testid="focus-new-cancel">{$t.focus.newTask.cancel}</button>
  </div>
</form>

<svelte:window onkeydown={onBrowserKeydown} />

{#if browseTarget}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="browse-backdrop" onclick={closeBrowser}>
    <div
      class="browse-modal"
      role="dialog"
      aria-modal="true"
      aria-label={$t.focus.newTask.browseTitle}
      tabindex="-1"
      data-testid="focus-new-folder-dialog"
      bind:this={browserModalEl}
      onclick={(e) => e.stopPropagation()}
    >
      <FolderPickerDialog initialPath={browseStartPath()} onSelect={onBrowsePicked} onCancel={closeBrowser} />
    </div>
  </div>
{/if}

<style>
  .new-task {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    padding: clamp(16px, 3vw, 28px);
    background: linear-gradient(120deg, #b8abff09, transparent 55%), var(--surface);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-lg);
  }

  h3 {
    margin: 0;
    font-size: var(--text-xl);
  }

  .field > .label {
    font-family: var(--font-body);
    text-transform: none;
    letter-spacing: 0;
    color: var(--text-secondary);
    font-size: var(--text-sm);
    margin-bottom: 4px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .folder-row {
    display: flex;
    gap: var(--space-2);
    align-items: stretch;
  }

  .folder-row input[type='text'] {
    flex: 1;
    min-width: 0;
  }

  input[type='text'],
  textarea {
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

  input[type='text']:focus,
  textarea:focus,
  select:focus {
    outline: none;
    border-color: var(--primary);
  }

  select {
    padding: var(--space-2) var(--space-3);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font-size: var(--text-base);
  }

  .recent {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .folder {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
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

  .folder-chip {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
  }

  .folder-add {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    height: 20px;
    padding: 0;
    background: transparent;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    color: var(--text-tertiary);
    cursor: pointer;
    line-height: 1;
  }

  .folder-add:hover {
    color: var(--text-primary);
    border-color: var(--primary);
  }

  .folder-add:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .extra-row {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .extra-row input {
    flex: 1;
  }

  .btn.icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    padding: 0;
    line-height: 1;
  }

  .tag {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-tertiary);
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

  .status.warn {
    color: var(--warning);
  }

  .images {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-top: var(--space-1);
  }

  .image-card {
    position: relative;
    width: 48px;
    height: 48px;
    flex-shrink: 0;
  }

  .image-thumb {
    width: 48px;
    height: 48px;
    object-fit: cover;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-subtle);
  }

  .image-remove {
    position: absolute;
    top: -6px;
    right: -6px;
    background: var(--surface-base);
    border: 1px solid var(--border-subtle);
    border-radius: 50%;
    color: var(--text-ghost);
    cursor: pointer;
    font-size: 12px;
    width: 18px;
    height: 18px;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0;
    line-height: 1;
  }

  .image-remove:hover {
    color: var(--error);
    border-color: var(--error);
  }

  button[type='submit'] { min-height: 42px; padding-inline: 20px; }
  .options-toggle {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
    align-self: flex-start;
    min-height: 32px;
    padding: 6px 10px;
    border-radius: var(--radius-md);
    background: none;
    border: none;
    color: var(--text-secondary);
    font-size: var(--text-sm);
    text-align: left;
    cursor: pointer;
  }

  .options-toggle:hover {
    background: var(--surface-hover);
    color: var(--text-primary);
  }

  .options-summary {
    color: var(--text-tertiary);
  }

  .options {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding-left: var(--space-4);
    border-left: 1px solid var(--border-subtle);
  }

  .sub {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    padding-left: var(--space-5);
  }

  .check {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-sm);
  }

  .actions {
    display: flex;
    gap: var(--space-2);
  }
</style>
