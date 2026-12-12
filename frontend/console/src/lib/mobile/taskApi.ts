// The calls behind the phone's Tasks tab and its + New sheet, aimed at one
// desktop with the phone's token. Every route here is in the desk's phone
// table (serverauth focusEndpointRules).
import { APIRequestError, requestJSONAt, type APITarget } from '../api/client.ts'
import type { FocusCriticalAction, FocusListItem, FocusTemplate } from '../types.ts'
import type { FocusVisualPlan } from '../focus.ts'
import type { BoardActivity } from '../focusBoard.ts'

export type FocusBoardActivity = BoardActivity

export type RegisteredFolder = { path: string; name: string; exists: boolean }

// DeskFolders is the desk's answer to GET /v1/focus/folders: its folders
// registered for phones, and whether it takes goal mode from a phone's
// create (focus-first D10). An older desk does not say so, and refuses it.
// visualPlan says the desk draws a visual plan when asked; an older desk
// would take the task and draw nothing, so the phone does not offer it.
export type DeskFolders = { folders: RegisteredFolder[]; goalMode: boolean; visualPlan: boolean }

// goal_mode asks the desk to finish the task by itself (D10). The desk
// forces critical stops on for it; the phone sends nothing else.
// from_chat names the focus chat a task is made from, and
// from_chat_background what it settled (sent once with the first turn).
export type NewTaskRequest = { goal: string; cwd: string; extra_dirs?: string[]; template?: string; goal_mode?: boolean; visual_plan?: FocusVisualPlan; from_chat?: string; from_chat_background?: string }

// newTaskRequest is the body the + New sheet sends: the first folder is the
// task's own, the rest are extra, an empty template is the desk's default,
// and goal mode and a visual plan are sent only when asked for.
export function newTaskRequest(goal: string, dirs: string[], template: string, goalMode: boolean, visualPlan: FocusVisualPlan | '' = ''): NewTaskRequest {
  const [cwd = '', ...extra] = dirs
  const request: NewTaskRequest = { goal: goal.trim(), cwd }
  if (extra.length > 0) request.extra_dirs = extra
  if (template) request.template = template
  if (goalMode) request.goal_mode = true
  if (visualPlan) request.visual_plan = visualPlan
  return request
}

// visualPlanGoalMode is the goal mode switch after the visual plan is turned
// on or off. Turning it on turns goal mode off: goal mode would approve the
// plan before anyone saw the picture, and a phone has no "after the plan"
// level. Turning it off turns goal mode back on only when the visual plan
// was what turned it off (moved); a switch the person set stays.
export function visualPlanGoalMode(on: boolean, goalMode: boolean, moved: boolean): { goalMode: boolean; moved: boolean } {
  if (on) return goalMode ? { goalMode: false, moved: true } : { goalMode, moved: false }
  return moved && !goalMode ? { goalMode: true, moved: false } : { goalMode, moved: false }
}

// refusesGoalMode says that err is a desk's refusal of goal mode itself, as
// a desk from before D10 answers it ("goal mode needs the admin token"),
// not of the folder or anything else.
export function refusesGoalMode(err: unknown): boolean {
  return err instanceof APIRequestError && err.status === 403 && /goal mode/i.test(err.message)
}

export type CreatedTask = { session_id: string; waitsForApproval: boolean }

// createTask sends request; when it asks for goal mode and the desk refuses
// goal mode, it sends the same task again without it, and says the task now
// waits at the desk for approval of its plan. Any other failure is thrown.
export async function createTask(api: Pick<TaskAPI, 'create'>, target: APITarget, request: NewTaskRequest): Promise<CreatedTask> {
  try {
    const created = await api.create(target, request)
    return { session_id: created.session_id, waitsForApproval: !request.goal_mode }
  } catch (err) {
    if (!request.goal_mode || !refusesGoalMode(err)) throw err
    const without: NewTaskRequest = { ...request }
    delete without.goal_mode
    const created = await api.create(target, without)
    return { session_id: created.session_id, waitsForApproval: true }
  }
}

export type TaskAPI = {
  pipelines(target: APITarget): Promise<FocusListItem[]>
  activity(target: APITarget): Promise<FocusBoardActivity>
  critical(target: APITarget, sessionID: string, action: FocusCriticalAction, note?: string): Promise<void>
  folders(target: APITarget): Promise<DeskFolders>
  templates(target: APITarget): Promise<FocusTemplate[]>
  create(target: APITarget, request: NewTaskRequest): Promise<{ session_id: string }>
}

// readTimeoutMs bounds a read: one slow desk shows as not answering instead
// of holding the whole list.
const readTimeoutMs = 8000

const post = (body: unknown): RequestInit => ({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })

export const taskAPI: TaskAPI = {
  pipelines: (target) => requestJSONAt<FocusListItem[]>(target, '/v1/focus/pipelines', { signal: AbortSignal.timeout(readTimeoutMs) }),
  activity: (target) => requestJSONAt<FocusBoardActivity>(target, '/v1/chat/activity', { signal: AbortSignal.timeout(readTimeoutMs) }),
  async critical(target, sessionID, action, note) {
    await requestJSONAt(target, `/v1/focus/pipelines/${encodeURIComponent(sessionID)}/critical`, post(note ? { action, note } : { action }))
  },
  async folders(target) {
    const answer = await requestJSONAt<{ folders?: RegisteredFolder[]; goal_mode?: boolean; visual_plan?: boolean }>(target, '/v1/focus/folders', { signal: AbortSignal.timeout(readTimeoutMs) })
    return { folders: answer.folders ?? [], goalMode: answer.goal_mode === true, visualPlan: answer.visual_plan === true }
  },
  async templates(target) {
    const answer = await requestJSONAt<{ templates?: FocusTemplate[] }>(target, '/v1/focus/templates', { signal: AbortSignal.timeout(readTimeoutMs) })
    return answer.templates ?? []
  },
  create: (target, request) => requestJSONAt<{ session_id: string }>(target, '/v1/focus/pipelines', post(request)),
}
