// A Telegram alert links to /console/focus/<session> whatever the console
// shows (docs/decisions/mobile-remote.md §7). Without expert mode there is
// no focus screen, so the console finds the vibe project that run belongs
// to and opens it. Reading the projects needs a sign-in, so the link keeps
// its address until there is one (App.svelte).
//
// The project's address then carries the run as ?session=, which is all
// the app's own link needs: the offer to open it in the app survives a
// reload and an expired sign-in (devicePairing.ts handoffSessionOf).
import { listEasyBoard } from './api/easy.ts'
import { requestJSON } from './api/client.ts'
import { focusPipelinePath } from './api/focus.ts'
import { easyProjectPath, type EasyProject } from './easy.ts'
import { easyProjectsPath, type EasyListPage, type EasyListQuery } from './easyBoard.ts'

// runLinkSession is the run a link names when the console has to find its
// project: a run's focus address, without expert mode, on a server that is
// set up. '' for every other address.
export function runLinkSession(expert: boolean, needsSetup: boolean, route: { view: string; sessionId?: string }): string {
  return !expert && !needsSetup && route.view === 'focus' ? route.sessionId ?? '' : ''
}

export type RunLinkReads = {
  board(query: EasyListQuery): Promise<Pick<EasyListPage, 'projects' | 'archived'>>
  // The folders a run's session works in.
  folders(session: string): Promise<string[]>
}

const serverReads: RunLinkReads = {
  board: listEasyBoard,
  async folders(session) {
    const s = await requestJSON<{ current_dir?: string; work_dirs?: string[] }>(`${focusPipelinePath(session)}/session`)
    return [s.current_dir ?? '', ...(s.work_dirs ?? [])].filter(Boolean)
  },
}

const namesRun = (p: EasyProject, session: string) => p.session_id === session || !!p.changes?.some((c) => c.session_id === session)

async function findProject(session: string, reads: RunLinkReads): Promise<EasyProject | undefined> {
  const active = await reads.board({})
  const onBoard = active.projects.find((p) => namesRun(p, session))
  if (onBoard) return onBoard
  const archived = active.archived > 0 ? (await reads.board({ archived: true })).projects : []
  const putAway = archived.find((p) => namesRun(p, session))
  if (putAway) return putAway
  const projects = [...active.projects, ...archived]
  if (projects.length === 0) return undefined
  // A change replaces the first run in the record, so that run is known
  // only by the folder it worked in (easyproject.WorksOn does the same).
  const folders = await reads.folders(session)
  return projects.find((p) => folders.includes(p.folder))
}

// A desk that does not answer must not hold the page.
const readTimeoutMs = 8000

// runLinkAddress is where a run's link leads in vibe mode: its project, or
// My projects (what waits on the person comes first there) when the run has
// none or the projects cannot be read. It never fails.
export async function runLinkAddress(session: string, reads: RunLinkReads = serverReads, timeoutMs = readTimeoutMs): Promise<string> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const tooLong = new Promise<undefined>((resolve) => {
    timer = setTimeout(() => resolve(undefined), timeoutMs)
  })
  const project = await Promise.race([findProject(session, reads).catch(() => undefined), tooLong])
  clearTimeout(timer)
  // The app looks a project up by the runs its record names, so a run only
  // its folder placed is handed over as the project's current one.
  const run = project && !namesRun(project, session) ? project.session_id || session : session
  return `${project ? easyProjectPath(project.id) : easyProjectsPath}?session=${encodeURIComponent(run)}`
}
