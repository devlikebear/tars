import { APIRequestError, requestJSON } from './client.ts'
import type {
  FocusActionResult,
  FocusAnswerReport,
  FocusCleanupAction,
  FocusCleanupOutcome,
  FocusCleanupPlan,
  FocusCardState,
  FocusCriticalAction,
  FocusInstructWhen,
  FocusFindingInput,
  FocusGateAction,
  FocusListItem,
  FocusMemoryList,
  FocusPipeline,
  FocusPlan,
  FocusPRDraft,
  FocusQueue,
  FocusQueueAddResult,
  FocusQAResult,
  FocusStageId,
  FocusTemplate,
  FocusTemplateDraftRequest,
  FocusTemplateDraftResponse,
  FocusTemplateList,
  FocusTemplateProposalApplied,
  FocusTemplateProposal,
  FocusTemplateProposals,
  FocusTemplateVersion,
  FocusTemplateVersions,
  ReleaseTrain,
  SessionMessage,
} from '../types'

// --- Focus mode (docs/decisions/focus-mode.md) ---
//
// A pipeline is a sidecar of one chat session. Every mutating route answers
// {pipeline, next_prompt}; a conflict (a gate that is no longer open, a card
// already decided, a stage that moved on) is a 409 carrying the server's
// current pipeline, returned here as a result with `conflict: true` so the
// caller replaces its state instead of failing.

const base = '/v1/focus/pipelines'

export function focusPipelinePath(sessionId: string): string {
  return `${base}/${encodeURIComponent(sessionId)}`
}

const pipelinePath = focusPipelinePath

// getFocusQAHistory reads a pipeline's Q&A transcript through the pipeline
// (`?session=qa`): for a pipeline with bots, the server reads its private
// Q&A session, which the session routes do not show.
export function getFocusQAHistory(sessionId: string): Promise<SessionMessage[]> {
  return requestJSON<SessionMessage[]>(`${pipelinePath(sessionId)}/history?session=qa`)
}

// getFocusBotHistory reads one of a pipeline's bots' own conversation
// (`?bot=`): the server finds it by the pipeline and the bot, never by a
// session id the request names.
export function getFocusBotHistory(sessionId: string, bot: string): Promise<SessionMessage[]> {
  return requestJSON<SessionMessage[]>(`${pipelinePath(sessionId)}/history?bot=${encodeURIComponent(bot)}`)
}

// getFocusPipelineMemory reads the development memories the pipeline's
// first turn was given (its memory_used ids still stored).
export function getFocusPipelineMemory(sessionId: string): Promise<FocusMemoryList> {
  return requestJSON<FocusMemoryList>(`${pipelinePath(sessionId)}/memory`)
}

export function listFocusPipelines(archived = false): Promise<FocusListItem[]> {
  return requestJSON<FocusListItem[]>(archived ? `${base}?archived=1` : base)
}

// Archiving and deleting a task with what it left (focus_task_cleanup.go).
// The plan lists the worktree, branches, temporary folders and artifacts
// with warnings; acting sends its token. A 409 carries the current plan
// (code plan_changed or needs_force), thrown as APIRequestError with it in
// the payload.
export function getFocusCleanupPlan(sessionId: string, action: FocusCleanupAction): Promise<{ plan: FocusCleanupPlan }> {
  return requestJSON<{ plan: FocusCleanupPlan }>(`${pipelinePath(sessionId)}/cleanup-plan?action=${action}`)
}

export function focusCleanupAct(
  sessionId: string,
  action: FocusCleanupAction,
  body: { token: string; force?: boolean; leave_out?: string[] },
): Promise<FocusCleanupOutcome> {
  return requestJSON<FocusCleanupOutcome>(`${pipelinePath(sessionId)}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function focusUnarchive(sessionId: string): Promise<{ pipeline: FocusPipeline }> {
  return requestJSON<{ pipeline: FocusPipeline }>(`${pipelinePath(sessionId)}/unarchive`, { method: 'POST' })
}

export function getFocusPipeline(sessionId: string): Promise<FocusPipeline> {
  return requestJSON<FocusPipeline>(pipelinePath(sessionId))
}

// kind 'release' marks a pipeline started from the release train; kickoff
// is a first turn that says more than the goal (the merged list).
export type FocusCreateRequest = {
  goal: string
  cwd: string
  isolate?: boolean
  // More folders the session can reach besides cwd, which stays the only
  // active/isolated one.
  extra_dirs?: string[]
  title?: string
  kind?: 'release'
  kickoff?: string
  // Have the server send the first turn. The console never sets it: it sends
  // the first turn itself, with the goal field's attachments (focusStore
  // kickoff), and skips that for a pipeline whose pending_turn is set.
  start?: boolean
  // The pipeline's template (absent = development), and goal mode: the
  // server decides every gate and runs to the end.
  template?: string
  goal_mode?: boolean
  goal_max_pushes?: number
  // Goal mode from the moment the developer approves the plan.
  goal_mode_after_plan?: boolean
  // With goal mode: hold at a critical stop and go on once it is answered,
  // instead of ending goal mode.
  critical_stops?: boolean
  // Opt in to end-to-end goals run through computer use; off when absent.
  e2e?: boolean | 'auto'
  // With e2e 'auto': run Aside's delegated checks in the profile's regular,
  // signed-in window instead of an incognito one. Admin at the desk only.
  e2e_window?: 'regular'
  // Opt in to the second opinion review on a pinnable tier; off when absent.
  second_opinion?: { tier: string }
  // Opt in to a visual plan shown at the plan gate; off when absent.
  visual_plan?: 'wireframe' | 'diagram'
  // Opt in to a harness proposal once the pipeline finishes merged; off when absent.
  harness_proposal?: boolean
  // Opt in to verify promotion once the pipeline finishes merged; off when absent.
  verify_promotion?: boolean
  // Opt in to running build and fix turns on heavy|standard|light; off when absent.
  exec_tier?: string
  // The focus chat the task is made from ("Make a task"), and what the chat
  // settled, carried once on the first turn as a <from-chat> block.
  from_chat?: string
  from_chat_background?: string
  // A release's list and the cut-off it started from (the group's since).
  release_items?: string[]
  release_since?: string
}

// startFocusRelease creates a release pipeline; when the repository already
// runs one (409), it answers that release's session instead.
export async function startFocusRelease(request: FocusCreateRequest): Promise<{ session_id: string; existing: boolean }> {
  try {
    const created = await createFocusPipeline(request)
    return { session_id: created.session_id, existing: false }
  } catch (err) {
    const running = err instanceof APIRequestError && err.status === 409 ? (err.payload as { session_id?: string } | undefined)?.session_id : undefined
    if (running) return { session_id: running, existing: true }
    throw err
  }
}

// second_opinion_warning is 'same_model_as_chat' when the second opinion's
// tier resolves to the chat's own provider and model.
// exec_tier_warning is 'resume_provider' when the execution tier's
// provider cannot take turns from the chat's own (a resumed CLI session).
export function createFocusPipeline(request: FocusCreateRequest): Promise<{ session_id: string; pipeline: FocusPipeline; second_opinion_warning?: string; exec_tier_warning?: string }> {
  return requestJSON(base, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  })
}

function postAction(path: string, body: unknown): Promise<FocusActionResult> {
  return postFocusAction(requestJSON, path, body)
}

// FocusRequester sends one JSON request: this console's requestJSON, or the
// mobile app's call to a chosen desktop.
export type FocusRequester = <T>(path: string, init?: RequestInit) => Promise<T>

// postFocusAction sends a pipeline action through request and turns a 409
// that carries the server's pipeline into a conflict result.
export async function postFocusAction(request: FocusRequester, path: string, body: unknown): Promise<FocusActionResult> {
  try {
    return await request<FocusActionResult>(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  } catch (err) {
    const pipeline = (err instanceof APIRequestError ? (err.payload as { pipeline?: FocusPipeline } | undefined)?.pipeline : undefined)
    if (err instanceof APIRequestError && err.status === 409 && pipeline) {
      return { pipeline, next_prompt: '', conflict: true }
    }
    throw err
  }
}

export function focusGate(
  sessionId: string,
  gate: string,
  action: FocusGateAction,
  // card_id is the gate card on screen: a gate the server replaced since
  // (G4 reopened on a new head) refuses the action with 409.
  // fresh_conversation: on the blocked gate's retry, a bot whose own
  // conversation is gone starts over in a new one.
  options: { note?: string; edits?: FocusPlan; pr?: FocusPRDraft; card_id?: string; fresh_conversation?: boolean } = {},
): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/gates/${encodeURIComponent(gate)}`, { action, ...options })
}

export function focusCard(sessionId: string, cardId: string, state: FocusCardState, decision?: string): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/cards/${encodeURIComponent(cardId)}`, decision ? { state, decision } : { state })
}

// The developer's own finding: it joins the review triage or the pr_review
// fix round. 409 (no round would take it now) is a conflict result.
export function focusAddFinding(sessionId: string, finding: FocusFindingInput): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/findings`, finding)
}

export function focusAdvance(sessionId: string, stage: FocusStageId): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/advance`, { stage })
}

export function focusStop(sessionId: string): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/stop`, {})
}

// Picks a stopped pipeline up where it stopped: the gate the stop closed
// opens again, or a turn continues the stage. 409 when it is not stopped
// or a turn is running.
export function focusResume(sessionId: string): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/resume`, {})
}

// focusCritical answers the critical stop a pipeline is held at with one of
// the answers it lists; instruct carries the developer's words. 409 when
// it is not held (answered meanwhile).
export function focusCritical(sessionId: string, action: FocusCriticalAction, note?: string): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/critical`, note ? { action, note } : { action })
}

// focusInstruct gives the pipeline a note while a turn may be running:
// after_turn keeps it for the next turn, now stops the running turn first.
// Goal mode stays on either way. 409 once the pipeline is finished or the
// queue is full.
export function focusInstruct(sessionId: string, note: string, when: FocusInstructWhen, cardId?: string): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/instruct`, cardId ? { note, when, card_id: cardId } : { note, when })
}

// focusReopen takes a decided card's decision back. A refusal is an
// APIRequestError whose payload carries the reason code.
export function focusReopen(sessionId: string, cardId: string, note?: string): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/cards/${encodeURIComponent(cardId)}/reopen`, note ? { note } : {})
}

// focusCleanup finishes a stopped or finished pipeline's session worktree
// by hand: "keep" (the default) commits what it gathered to its branch and
// removes the folder, "discard" removes the folder and its branch. 409
// (conflict result) while the pipeline is still active or a gate is open.
export function focusCleanup(sessionId: string, action: 'keep' | 'discard' = 'keep'): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/cleanup`, { action })
}

export function listFocusTemplates(): Promise<FocusTemplateList> {
  return requestJSON<FocusTemplateList>('/v1/focus/templates')
}

// --- AI-assisted template editing (natural language → draft → save/delete) ---
//
// draftFocusTemplate only asks the server to propose a change; it writes
// nothing. saveFocusTemplate and deleteFocusTemplate need the admin token,
// like starting a pipeline in a folder.

function templatePath(id: string): string {
  return `/v1/focus/templates/${encodeURIComponent(id)}`
}

export function draftFocusTemplate(request: FocusTemplateDraftRequest): Promise<FocusTemplateDraftResponse> {
  return requestJSON<FocusTemplateDraftResponse>('/v1/focus/templates/draft', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  })
}

// confirmed is the draft whose bot changes the person has confirmed, if it
// had any.
export function saveFocusTemplate(
  template: FocusTemplate,
  originalId?: string,
  confirmed?: Pick<FocusTemplateDraftResponse, 'bot_changes' | 'base_version'>,
): Promise<FocusTemplate> {
  const bots = confirmed?.bot_changes?.length
    ? { bot_changes: confirmed.bot_changes, base_version: confirmed.base_version ?? '' }
    : {}
  return requestJSON<FocusTemplate>(templatePath(template.id), {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ template, ...(originalId ? { original_id: originalId } : {}), ...bots }),
  })
}

export function deleteFocusTemplate(id: string): Promise<{ deleted: boolean }> {
  return requestJSON<{ deleted: boolean }>(templatePath(id), { method: 'DELETE' })
}

// A template's versions, newest first, each with the numbers of the ended
// tasks that ran it.
export function getFocusTemplateVersions(id: string): Promise<FocusTemplateVersions> {
  return requestJSON<FocusTemplateVersions>(`${templatePath(id)}/versions`)
}

// restoreFocusTemplateVersion saves version n's content again as a new
// version (admin). confirmed carries the bot changes a 409 showed.
export function restoreFocusTemplateVersion(
  id: string,
  n: number,
  confirmed?: Pick<FocusTemplateDraftResponse, 'bot_changes' | 'base_version'>,
): Promise<{ template: FocusTemplate; version: FocusTemplateVersion }> {
  const bots = confirmed?.bot_changes?.length ? { bot_changes: confirmed.bot_changes, base_version: confirmed.base_version ?? '' } : {}
  return requestJSON(`${templatePath(id)}/versions/${encodeURIComponent(String(n))}/restore`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(bots),
  })
}

// --- Template proposals (focus-first 3b, focus_template_proposals.go) ---
// All admin: the server proposes edits to stage instructions from ended
// tasks' evidence, and a person applies, edits, dismisses or rolls back.

function proposalPath(id: string): string {
  return `/v1/focus/templates/proposals/${encodeURIComponent(id)}`
}

export function listFocusTemplateProposals(): Promise<FocusTemplateProposals> {
  return requestJSON<FocusTemplateProposals>('/v1/focus/templates/proposals')
}

// applyFocusTemplateProposal makes a new template version from the
// proposal. edits replaces the proposed text of the stages it names
// ("Edit and apply").
export function applyFocusTemplateProposal(
  id: string,
  edits?: { stage: string; field: string; text: string }[],
): Promise<FocusTemplateProposalApplied> {
  return requestJSON<FocusTemplateProposalApplied>(`${proposalPath(id)}/apply`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(edits?.length ? { edits } : {}),
  })
}

export function dismissFocusTemplateProposal(id: string): Promise<{ proposal: FocusTemplateProposal }> {
  return requestJSON(`${proposalPath(id)}/dismiss`, { method: 'POST' })
}

// rollbackFocusTemplateProposal restores the version before an applied
// proposal, as a new version.
export function rollbackFocusTemplateProposal(
  id: string,
): Promise<{ proposal: FocusTemplateProposal; template: FocusTemplate; version: FocusTemplateVersion }> {
  return requestJSON(`${proposalPath(id)}/rollback`, { method: 'POST' })
}

export function setFocusTemplateAutoApply(id: string, enabled: boolean): Promise<{ id: string; auto_apply: boolean }> {
  return requestJSON(`${templatePath(id)}/auto-apply`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  })
}

// setDefaultFocusTemplate names the template a new task starts from.
export function setDefaultFocusTemplate(id: string): Promise<{ default: string }> {
  return requestJSON('/v1/focus/template-default', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id }),
  })
}

// setFocusGoal turns a pipeline's goal mode on or off. Turning it on needs
// the admin token.
export function setFocusGoal(sessionId: string, enabled: boolean): Promise<FocusActionResult> {
  return postAction(`${pipelinePath(sessionId)}/goal`, { enabled })
}

// Where gates and cards were answered over the last `days` days: a paired
// phone, the desk, or goal mode (docs/decisions/mobile-remote.md phase 3).
export function getFocusAnswerReport(days = 30): Promise<{ days: number; report: FocusAnswerReport }> {
  return requestJSON(`/v1/focus/answer-report?days=${encodeURIComponent(String(days))}`)
}

export function getReleaseTrain(): Promise<ReleaseTrain> {
  return requestJSON<ReleaseTrain>('/v1/focus/release-train')
}

// askFocusQuestion asks the pipeline's Q&A session about one card (ADR §8).
// The answer streams on GET /v1/chat/stream?session_id=<qa_session_id>.
export function askFocusQuestion(sessionId: string, cardId: string, question: string): Promise<FocusQAResult> {
  return requestJSON<FocusQAResult>(`${pipelinePath(sessionId)}/qa`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ card_id: cardId, question }),
  })
}

// The engines a focus task may switch to (GET /v1/focus/readiness's
// engines; codex-cli today): ok, missing, signed_out or unknown.
export type FocusReadinessEngine = { id: string; state: string; version?: string }

export async function getFocusEngines(): Promise<FocusReadinessEngine[]> {
  const answer = await requestJSON<{ engines?: FocusReadinessEngine[] }>('/v1/focus/readiness')
  return Array.isArray(answer.engines) ? answer.engines : []
}

// The checks of GET /v1/focus/readiness (model, gh, tailscale). fresh asks
// the server to read them again now instead of answering from the last two
// minutes: the setup screen's "Check again".
export async function getFocusChecks(fresh = false): Promise<{ id: string; state: string }[]> {
  const answer = await requestJSON<{ checks?: { id: string; state: string }[] }>(`/v1/focus/readiness${fresh ? '?fresh=1' : ''}`)
  return Array.isArray(answer.checks) ? answer.checks : []
}

// --- The task queue (focus-first phase 6) ---

const queueBase = '/v1/focus/queue'

export function getFocusQueue(): Promise<FocusQueue> {
  return requestJSON<FocusQueue>(queueBase)
}

// addFocusQueue puts a task in the queue; with a slot free it starts at
// once and the answer carries its session, as createFocusPipeline's does.
export function addFocusQueue(request: FocusCreateRequest): Promise<FocusQueueAddResult> {
  return requestJSON(queueBase, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  })
}

export function moveFocusQueue(id: string, position: number): Promise<{ ok: boolean }> {
  return requestJSON(`${queueBase}/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ position }),
  })
}

export function cancelFocusQueue(id: string): Promise<{ ok: boolean }> {
  return requestJSON(`${queueBase}/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

// startFocusQueue starts a queued task now, past the limit once.
export function startFocusQueue(id: string): Promise<{ session_id: string }> {
  return requestJSON(`${queueBase}/${encodeURIComponent(id)}/start`, { method: 'POST' })
}

// The focus board's input (Focus v3 phase 4): whether it is on
// (focus.main_enabled) and the registered folders a draft may preselect.
// chat_id is the board's one chat (a folderless focus chat the server
// keeps, one per server), when it stands.
export type FocusBoardState = { enabled: boolean; folders?: { path: string; name: string; exists?: boolean }[]; chat_id?: string }

export function getFocusBoard(): Promise<FocusBoardState> {
  return requestJSON<FocusBoardState>('/v1/focus/board')
}

// createBoardTask starts a task drafted from the board's input. The server
// holds it in plan mode until its plan is approved, and the same
// request_id answers with the task the first click made (repeated).
export function createBoardTask(request: FocusCreateRequest & { request_id: string }): Promise<FocusQueueAddResult & { repeated?: boolean }> {
  return requestJSON('/v1/focus/board/tasks', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  })
}

// askBoardChat is where a question asked on the board goes: the server's
// board chat when it stands (created false: the caller streams the turn),
// else a new one whose first turn the server sends with message.
export function askBoardChat(message: string): Promise<{ session_id: string; created: boolean }> {
  return requestJSON('/v1/focus/board/chat', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ message }),
  })
}
