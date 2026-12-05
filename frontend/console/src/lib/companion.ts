import type { ActivityMap } from './sessionBoard'
import type { NotificationMessage } from './types'

export type CompanionVisibilityInput = {
  enabled?: boolean
  needsSetup?: boolean
  loginRequired?: boolean
  zenActive?: boolean
  // "Show all screens" off (focus mode only): CASE's lines and its Bridge lead into
  // the workbench's sessions, so CASE does not show.
  focusOnly?: boolean
}

export type CompanionLocale = 'en' | 'ko'

// CASE's face (#1190). Shape — eyes, mouth, eyebrows, pose — carries the
// expression; glow colour is a hint, never the only signal (DESIGN.md
// Motion). `companionExpression` below is the one place that turns state
// into one of these.
export type CompanionExpression =
  | 'neutral'
  | 'working'
  | 'alert'
  | 'happy'
  | 'upset'
  | 'wary'
  | 'sleepy'
  | 'greeting'

export const COMPANION_EXPRESSIONS: readonly CompanionExpression[] = [
  'neutral',
  'working',
  'alert',
  'happy',
  'upset',
  'wary',
  'sleepy',
  'greeting',
]

// What CASE's bubble shows: one line per thing waiting on the user. `path`
// is where clicking the line goes, via lib/router.ts.
export type CompanionLineKind = 'pending' | 'queued' | 'running' | 'failure'

export type CompanionLine = {
  key: string
  kind: CompanionLineKind
  label: string
  path: string
}

// A recent failure noticed from the SSE stream (cron, pulse, watchdog,
// ops error/critical events). Kept for 30 minutes, newest 5 at most.
export type CompanionFailure = {
  key: string
  sessionId?: string
  label: string
  at: number
}

export type CompanionSnapshot = {
  // Count badge shown on the bot: approvals waiting (chat + unattended) +
  // recent failures. Running turns are not counted — they are not waiting
  // on the user.
  badge: number
  lines: CompanionLine[]
}

// Optional inputs for the expressions that are not driven by `lines`
// (#1190 drew the four pictures; #1191's companionCueTick/companionCuesFor
// below fill these in from real events and timers). `companionExpression`
// only reads them when nothing in `lines` already says more — a real wait
// or failure always outranks a cue.
export type CompanionExpressionCues = {
  // A validated category "companion" SSE event's own expression (#1192),
  // outranking every cue below — it is an explicit server request, not a
  // cosmetic nudge.
  server?: CompanionExpression
  // A warning-severity event just arrived (not yet a failure).
  warning?: boolean
  // A turn just finished successfully.
  justFinished?: boolean
  // The user (or a notification) just arrived after being away.
  justArrived?: boolean
  // The console has been quiet for a while with nothing waiting.
  longQuiet?: boolean
}

export type CompanionLineText = {
  pending: (count: number, title: string) => string
  queued: (count: number, title: string) => string
  running: (title: string) => string
  failure: (label: string) => string
}

const failureWindowMs = 30 * 60 * 1000
const maxFailures = 5

// The session(s) the console currently has on screen — a single id (the
// chat route's own session), several (the focus pipeline screen: its own
// session plus its hidden Q&A session while the drawer has asked a
// question, tars#1247), or none. companionState/companionTurnsJustFinished/
// companionServerCueFromEvent below all take this instead of a single id so
// the focus pipeline screen gets the same "already visible there, do not
// duplicate it in the bubble" treatment the chat route always had.
export type CompanionViewedSessionIds = string | null | undefined | ReadonlySet<string> | readonly string[]

const EMPTY_VIEWED_SESSIONS: ReadonlySet<string> = new Set()

function viewedSessionIdSet(viewed: CompanionViewedSessionIds): ReadonlySet<string> {
  if (!viewed) return EMPTY_VIEWED_SESSIONS
  if (typeof viewed === 'string') return new Set([viewed])
  return viewed instanceof Set ? viewed : new Set(viewed)
}

export function shouldShowCompanion(input: CompanionVisibilityInput): boolean {
  return !!input.enabled && !input.needsSetup && !input.loginRequired && !input.zenActive && !input.focusOnly
}

export function companionEnabledFromConfigValues(values?: Record<string, unknown>): boolean {
  if (!values) return false
  return values.companion_enabled === true
}

export function normalizeCompanionLocale(locale?: string | null): CompanionLocale {
  return (locale || '').trim().toLowerCase().startsWith('ko') ? 'ko' : 'en'
}

// companionState turns a chat-activity snapshot and recent failures into
// CASE's badge count and bubble lines. Pure: no fetch, no LLM call. Order:
// approvals waiting (pending, then queued), then recent failures, then
// running turns. A failure is listed ahead of a running turn on purpose —
// of the two, it is the more urgent signal.
//
// `viewedSessionIds` are the session(s) the console currently has on
// screen (undefined/null/empty when none is, e.g. the board) — the chat
// route's own session, or the focus pipeline screen's session plus its
// Q&A session (tars#1247). Their pending approval and running turn are
// left out of lines and the badge: that session's own approval card is
// already visible in its thread (or the pipeline deck/Q&A drawer), and its
// running turn is already visible as the streaming reply (or the
// pipeline's own progress line), so CASE would otherwise duplicate what
// the user is already looking at (and, worse, cover the very panel they
// are using — #1194). Queued (unattended) approvals have no card in any
// thread, so they still show for a viewed session too; leaving changes
// which sessions' lines come back.
export function companionState(
  activity: ActivityMap,
  failures: CompanionFailure[],
  now: number,
  text: CompanionLineText,
  viewedSessionIds?: CompanionViewedSessionIds,
): CompanionSnapshot {
  const viewed = viewedSessionIdSet(viewedSessionIds)
  const entries = Object.entries(activity).sort(([a], [b]) => a.localeCompare(b))
  const visibleEntries = entries.filter(([sessionId]) => !viewed.has(sessionId))
  const lines: CompanionLine[] = []

  for (const [sessionId, state] of visibleEntries) {
    if (state.pending > 0) {
      lines.push({
        key: `pending:${sessionId}`,
        kind: 'pending',
        label: text.pending(state.pending, state.title),
        path: `/console/chat/${sessionId}`,
      })
    }
  }
  for (const [sessionId, state] of entries) {
    if (state.queued > 0) {
      lines.push({
        key: `queued:${sessionId}`,
        kind: 'queued',
        label: text.queued(state.queued, state.title),
        path: '/console/ops',
      })
    }
  }
  const activeFailures = pruneFailures(failures, now)
  for (const failure of activeFailures) {
    lines.push({
      key: failure.key,
      kind: 'failure',
      label: text.failure(failure.label),
      path: failure.sessionId ? `/console/chat/${failure.sessionId}` : '/console/ops',
    })
  }
  for (const [sessionId, state] of visibleEntries) {
    if (state.running) {
      lines.push({
        key: `running:${sessionId}`,
        kind: 'running',
        label: text.running(state.title),
        path: `/console/chat/${sessionId}`,
      })
    }
  }

  const pendingTotal = visibleEntries.reduce((sum, [, s]) => sum + s.pending, 0)
  const queuedTotal = entries.reduce((sum, [, s]) => sum + s.queued, 0)
  const badge = pendingTotal + queuedTotal + activeFailures.length

  return { badge, lines }
}

// companionExpression turns CASE's snapshot (and the optional cues #1191/
// #1192 fill in from real events) into one of the eight expressions
// (#1190). What the snapshot's `lines` already say always outranks a cue:
// a real failure or wait is never overridden by a server-requested face or
// "just said hello". Order within `lines`: failure > pending/queued
// approval > running turn — the same urgency order `companionState` lists
// them in. Order within `cues`: server > warning > justFinished >
// justArrived > longQuiet.
export function companionExpression(
  snapshot: Pick<CompanionSnapshot, 'lines'>,
  cues?: CompanionExpressionCues,
): CompanionExpression {
  if (snapshot.lines.some((line) => line.kind === 'failure')) return 'upset'
  if (snapshot.lines.some((line) => line.kind === 'pending' || line.kind === 'queued')) return 'alert'
  if (snapshot.lines.some((line) => line.kind === 'running')) return 'working'
  if (cues?.server) return cues.server
  if (cues?.warning) return 'wary'
  if (cues?.justFinished) return 'happy'
  if (cues?.justArrived) return 'greeting'
  if (cues?.longQuiet) return 'sleepy'
  return 'neutral'
}

// --- Cues (#1191): the timers/events that fill in CompanionExpressionCues.
// Everything below is a pure function of an explicit `now` (and, for
// idle/gaze, an injected random source) — no Date.now(), no Math.random,
// no DOM. CompanionPet.svelte is the only impure shell that calls these on
// a real clock and real events.

// 'server' (#1192) is the one cue that is not a fixed Go-to-expression
// mapping: a category "companion" SSE event names its own expression (and
// optionally a bubble line + session_id), carried on CompanionCueState.server
// rather than inferred from the cue kind the way warning→wary etc. are in
// companionExpression.
export type CompanionCueKind = 'server' | 'warning' | 'justFinished' | 'justArrived'

// What a validated companion event (companionServerCueFromEvent) hands to
// companionCueTick: the expression to show, and — when the event carried a
// non-empty line that was not about the session currently on screen — the
// bubble line and where clicking it goes.
export type CompanionServerCue = {
  expression: CompanionExpression
  line?: string
  sessionId?: string
  // Case-companion phase 3: an arrival greet's brief lines, and a
  // check-in's answer buttons with the entry they answer. Only ever set
  // alongside `line` — they belong to the bubble line they came with.
  brief?: CompanionBriefLine[]
  actions?: CompanionCheckInAction[]
  entryId?: string
}

// One brief line: "what changed while you were away" (case-companion phase
// 3), the morning brief after it, or an evening recap's lines (tars#1001).
// The server wrote the words in both console languages; the console only
// picks one (companionBriefText) and never builds a line itself.
export type CompanionBriefLine = {
  kind: (typeof COMPANION_BRIEF_KINDS)[number]
  severity: 'block' | 'info'
  text: { en: string; ko: string }
  href: string
}

export type CompanionCheckInAction = 'ok' | 'snooze' | 'quiet_today'

// Three arrival lines and three morning-brief lines at most (tars#1001).
export const COMPANION_BRIEF_MAX = 6
const COMPANION_BRIEF_KINDS = [
  'waiting',
  'failed',
  'finished',
  'recovered',
  'advanced',
  'schedule',
  'yesterday',
  'open',
  'done',
] as const
const COMPANION_CHECK_IN_ACTIONS: readonly CompanionCheckInAction[] = ['ok', 'snooze', 'quiet_today']

// companionBriefFromWire keeps the brief lines that are well formed: a known
// kind, block or info, both languages' words, and a console path (never an
// outside link). A malformed line is dropped on its own, not the event —
// the greeting itself is still worth showing. At most COMPANION_BRIEF_MAX.
export function companionBriefFromWire(raw: unknown): CompanionBriefLine[] {
  if (!Array.isArray(raw)) return []
  const out: CompanionBriefLine[] = []
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const { kind, severity, text, href } = item as Record<string, unknown>
    if (typeof kind !== 'string' || !(COMPANION_BRIEF_KINDS as readonly string[]).includes(kind)) continue
    if (severity !== 'block' && severity !== 'info') continue
    if (typeof href !== 'string' || !/^\/console\/[A-Za-z0-9/_.-]*$/.test(href)) continue
    const words = (text && typeof text === 'object' ? text : {}) as Record<string, unknown>
    const en = typeof words.en === 'string' ? clipText(words.en, COMPANION_SERVER_LINE_MAX_LEN) : ''
    const ko = typeof words.ko === 'string' ? clipText(words.ko, COMPANION_SERVER_LINE_MAX_LEN) : ''
    if (!en || !ko) continue
    out.push({ kind: kind as CompanionBriefLine['kind'], severity, text: { en, ko }, href })
    if (out.length === COMPANION_BRIEF_MAX) break
  }
  return out
}

// companionBriefText is a brief line's words in the console's language.
export function companionBriefText(line: CompanionBriefLine, locale?: string | null): string {
  return normalizeCompanionLocale(locale) === 'ko' ? line.text.ko : line.text.en
}

// companionCheckInActionsFromWire keeps the known answer buttons, in the
// fixed order the bubble shows them; none without an entry id to answer.
export function companionCheckInActionsFromWire(raw: unknown, entryId: unknown): CompanionCheckInAction[] {
  if (!Array.isArray(raw) || typeof entryId !== 'string' || !entryId.trim()) return []
  return COMPANION_CHECK_IN_ACTIONS.filter((action) => raw.includes(action))
}

export type CompanionCueState = {
  cue: CompanionCueKind | null
  expiresAt: number | null
  // Only set while cue === 'server'.
  server?: CompanionServerCue
}

export const COMPANION_CUE_NONE: CompanionCueState = { cue: null, expiresAt: null }

// How long each transient cue holds the expression before fading back to
// whatever `snapshot.lines` or the next cue says. 'server' is not here: a
// body_only companion event (no line) holds for COMPANION_SERVER_CUE_NO_LINE_MS,
// while one with a line holds for up to COMPANION_SERVER_CUE_LINE_MS or until
// the user dismisses it (companionCueDismissServer) or a newer line
// replaces it (companionCueTick) — whichever is first. A later body_only
// event never cuts a still-showing line short (companionCueTick).
export const COMPANION_CUE_DURATIONS_MS: Record<Exclude<CompanionCueKind, 'server'>, number> = {
  warning: 5_000,
  justFinished: 5_000,
  justArrived: 6_000,
}

export const COMPANION_SERVER_CUE_NO_LINE_MS = 6_000
export const COMPANION_SERVER_CUE_LINE_MS = 5 * 60 * 1000

// Same order companionExpression checks them in: a higher-priority signal
// firing while a lower one is still showing replaces it; a same-or-lower
// one does not interrupt an unexpired cue. 'server' outranks the rest —
// it is an explicit request from the server, not a cosmetic nudge. Within
// 'server' itself, companionCueTick adds one more rule this table does
// not capture: a still-showing *line* only yields to a newer line, never
// to a later body_only event (#1192 review) — otherwise an unread
// companion message could vanish before its hold/dismiss/click.
const cuePriority: Record<CompanionCueKind, number> = {
  server: 4,
  warning: 3,
  justFinished: 2,
  justArrived: 1,
}

// companionCueTick advances the cue state machine by one step. `signals`
// are edges — "this just happened on this tick" — not level state; the
// caller (companionTurnsJustFinished, companionWarningFromEvent,
// companionServerCueFromEvent, the mount/visibility handling in the
// component) computes those edges.
export function companionCueTick(
  state: CompanionCueState,
  now: number,
  signals: { warning?: boolean; justFinished?: boolean; justArrived?: boolean; server?: CompanionServerCue | null },
): CompanionCueState {
  let next = state
  if (next.expiresAt !== null && now >= next.expiresAt) next = COMPANION_CUE_NONE

  const fired = (Object.keys(cuePriority) as CompanionCueKind[]).filter((kind) =>
    kind === 'server' ? !!signals.server : signals[kind],
  )
  if (fired.length > 0) {
    const best = fired.reduce((a, b) => (cuePriority[b] > cuePriority[a] ? b : a))
    const currentPriority = next.cue ? cuePriority[next.cue] : 0
    if (cuePriority[best] >= currentPriority) {
      if (best === 'server' && signals.server) {
        // A still-showing line holds until the user dismisses it, it
        // expires, or a *newer line* replaces it — a later body_only
        // companion event (same 'server' priority) must not silently
        // erase an unread line before any of those happen. A new event
        // that itself has a line is a legitimate update and still
        // replaces (including replacing another line).
        const showingLine = next.cue === 'server' && !!next.server?.line
        const newHasLine = !!signals.server.line
        if (!showingLine || newHasLine) {
          const duration = newHasLine ? COMPANION_SERVER_CUE_LINE_MS : COMPANION_SERVER_CUE_NO_LINE_MS
          next = { cue: 'server', expiresAt: now + duration, server: signals.server }
        }
      } else {
        next = { cue: best, expiresAt: now + COMPANION_CUE_DURATIONS_MS[best as Exclude<CompanionCueKind, 'server'>] }
      }
    }
  }
  return next
}

// companionCueDismissServer clears an active server cue early — the user
// closed the bubble, or clicked the server line to navigate — rather than
// waiting for COMPANION_SERVER_CUE_LINE_MS/COMPANION_SERVER_CUE_NO_LINE_MS
// to pass. A no-op when the active cue is not 'server' (closing the bubble
// while e.g. 'warning' is showing must not cut that cue short).
export function companionCueDismissServer(state: CompanionCueState): CompanionCueState {
  if (state.cue !== 'server') return state
  return COMPANION_CUE_NONE
}

// companionTurnsJustFinished is true when some session's running turn (not
// one in `viewedSessionIds` — that session's own thread/screen already
// shows it ending, nor `extraExcludedSessionId` — the main session while
// CASE's own bubble turn on it is in flight, tars#1236 requirement 6: the
// bubble already shows that turn ending) has disappeared from `activity`
// between two snapshots without landing in `failedSessionIds` — i.e. it
// finished, not failed.
export function companionTurnsJustFinished(
  prevActivity: ActivityMap,
  activity: ActivityMap,
  viewedSessionIds: CompanionViewedSessionIds,
  failedSessionIds: ReadonlySet<string>,
  extraExcludedSessionId?: string | null,
): boolean {
  const viewed = viewedSessionIdSet(viewedSessionIds)
  for (const [sessionId, prevState] of Object.entries(prevActivity)) {
    if (!prevState.running) continue
    if (viewed.has(sessionId)) continue
    if (sessionId === extraExcludedSessionId) continue
    if (activity[sessionId]?.running) continue
    if (failedSessionIds.has(sessionId)) continue
    return true
  }
  return false
}

// companionWarningFromEvent turns a qualifying SSE notification (severity
// warn — not yet a failure) into a cue-tick edge. Anything else (info,
// error, critical, a coalesced replay with no new occurrence, or a
// category "companion" event — #1192 routes those through
// companionServerCueFromEvent instead, never through this generic warning
// path) is not a new warning signal.
export function companionWarningFromEvent(event: NotificationMessage): boolean {
  if (!event || event.type === 'keepalive') return false
  if (isCompanionEvent(event)) return false
  return (event.severity || '').trim().toLowerCase() === 'warn'
}

export const COMPANION_JUST_ARRIVED_HIDDEN_MS = 10 * 60 * 1000
export const COMPANION_LONG_QUIET_MS = 5 * 60 * 1000

// companionJustArrived is true once a tab hidden for at least ten minutes
// becomes visible again — not for a quick tab switch. The very first
// render (the console just opened) is always a arrival too, but that needs
// no computation: the component fires the signal once on mount.
export function companionJustArrived(hiddenForMs: number, thresholdMs = COMPANION_JUST_ARRIVED_HIDDEN_MS): boolean {
  return hiddenForMs >= thresholdMs
}

// companionIsLongQuiet is level state, not an edge: true for as long as
// there has been no input — a click, a keystroke, the pointer moving, a
// scroll — for five minutes, and nothing is waiting (a waiting line means
// CASE has something more important to show than "asleep"). The component
// clears it immediately on the next input event rather than waiting for
// this to be recomputed.
export function companionIsLongQuiet(
  now: number,
  lastInputAt: number,
  hasWaitingLines: boolean,
  thresholdMs = COMPANION_LONG_QUIET_MS,
): boolean {
  if (hasWaitingLines) return false
  return now - lastInputAt >= thresholdMs
}

export const COMPANION_INPUT_THROTTLE_MS = 1_000

// companionShouldRecordInput decides whether an input event is worth
// writing `lastInputAt` for. "Input" for longQuiet/sleepy purposes is any
// sign of a present reader, not only clicks and keystrokes — a pointer
// drifting across the screen or a scroll both count, same as the pointer/
// key input companionIsLongQuiet's doc comment already describes. Those
// two fire far more than once a second, so every event writing reactive
// state would be wasteful; at most one write per `throttleMs` is enough
// granularity for a five-minute threshold. The first input after a long
// quiet stretch always passes (now - lastInputAt is large), which is what
// wakes a sleeping CASE immediately rather than on the next throttle tick.
export function companionShouldRecordInput(
  lastInputAt: number,
  now: number,
  throttleMs = COMPANION_INPUT_THROTTLE_MS,
): boolean {
  return now - lastInputAt >= throttleMs
}

// companionCuesFor assembles the CompanionExpressionCues companionExpression
// reads: one of the four transient, edge-triggered cues (mutually
// exclusive by construction — companionCueTick holds at most one at a
// time) plus the level-triggered longQuiet.
export function companionCuesFor(cueState: CompanionCueState, longQuiet: boolean): CompanionExpressionCues {
  return {
    server: cueState.cue === 'server' ? cueState.server?.expression : undefined,
    warning: cueState.cue === 'warning',
    justFinished: cueState.cue === 'justFinished',
    justArrived: cueState.cue === 'justArrived',
    longQuiet,
  }
}

// --- Actions (#1191): a one-shot animation class that plays once when the
// expression changes to one of these, and does not replay while that same
// expression holds.
export type CompanionAction = 'bounce' | 'nod' | 'shake' | 'tilt' | 'wave'

const actionForExpression: Partial<Record<CompanionExpression, CompanionAction>> = {
  alert: 'bounce',
  happy: 'nod',
  upset: 'shake',
  wary: 'tilt',
  greeting: 'wave',
}

// companionActionFor returns the action to play for a transition into
// `expression`, or null when there is none (neutral/working/sleepy have no
// one-shot action — working and sleepy are continuous CSS states instead)
// or the expression did not actually change (no replay while it holds).
export function companionActionFor(
  previousExpression: CompanionExpression | null,
  expression: CompanionExpression,
): CompanionAction | null {
  if (previousExpression === expression) return null
  return actionForExpression[expression] ?? null
}

// --- Idle play (#1191): a short, decorative-only look/yawn/wink while
// CASE is neutral, idle, and its bubble is closed. Never changes the
// expression or the badge — it is cosmetic.
export type CompanionIdleKind = 'look' | 'yawn' | 'wink' | 'scan'

const COMPANION_IDLE_KINDS: readonly CompanionIdleKind[] = ['look', 'yawn', 'wink', 'scan']
const COMPANION_IDLE_MIN_DELAY_MS = 60_000
const COMPANION_IDLE_MAX_DELAY_MS = 180_000

export type CompanionIdlePlay = { delayMs: number; kind: CompanionIdleKind }

// companionNextIdle picks the next idle play's delay (60s–180s) and kind
// (look/yawn/wink/scan), both from an injected `random` (`() => number` in
// [0, 1), i.e. `Math.random` in the component, a fixed sequence in tests)
// so the schedule is deterministic under test.
export function companionNextIdle(random: () => number): CompanionIdlePlay {
  const span = COMPANION_IDLE_MAX_DELAY_MS - COMPANION_IDLE_MIN_DELAY_MS
  const delayMs = COMPANION_IDLE_MIN_DELAY_MS + Math.floor(random() * span)
  const kindIndex = Math.min(COMPANION_IDLE_KINDS.length - 1, Math.floor(random() * COMPANION_IDLE_KINDS.length))
  return { delayMs, kind: COMPANION_IDLE_KINDS[kindIndex] }
}

// companionIdleEligible: idle play only happens when CASE has nothing to
// say — neutral expression, no waiting/running lines, bubble closed.
export function companionIdleEligible(expression: CompanionExpression, lineCount: number, bubbleOpen: boolean): boolean {
  return expression === 'neutral' && lineCount === 0 && !bubbleOpen
}

// --- Talking (case-companion phase 1.5, F1): while CASE's own bubble
// question streams, its `working` face (companionAskExpressionOverride)
// becomes "thinking" until the first text arrives, then "speaking". An
// answer forwarded into the main session's own thread never fills
// `answer` here, so in-thread counts as speaking from the start. Only on
// `working`: a failure or approval wait that outranks the override keeps
// its own face, with no overlay on top.
export type CompanionTalk = 'thinking' | 'speaking'

export function companionTalk(
  expression: CompanionExpression,
  asking: boolean,
  answer: string,
  inThread: boolean,
): CompanionTalk | null {
  if (!asking || expression !== 'working') return null
  return inThread || answer.length > 0 ? 'speaking' : 'thinking'
}

// --- Sleep (case-companion phase 1.5, F2): the user can switch CASE off
// for an hour or until the next alert. Per-viewer convenience, kept in
// localStorage (COMPANION_SLEEP_STORAGE_KEY); a new approval wait or
// failure always wakes it (companionShouldOpen in the component), and so
// does clicking it.
export type CompanionSleepMode = 'hour' | 'next-alert'
export type CompanionSleep = { mode: CompanionSleepMode; until: number | null }

export const COMPANION_SLEEP_STORAGE_KEY = 'tars.case.sleep'
export const COMPANION_SLEEP_HOUR_MS = 60 * 60 * 1000

export function companionSleepFor(mode: CompanionSleepMode, now: number): CompanionSleep {
  return { mode, until: mode === 'hour' ? now + COMPANION_SLEEP_HOUR_MS : null }
}

// companionSleepActive: an hour's sleep ends by itself; "until the next
// alert" only ends when something wakes it.
export function companionSleepActive(sleep: CompanionSleep | null, now: number): boolean {
  if (!sleep) return false
  if (sleep.mode === 'hour') return sleep.until !== null && now < sleep.until
  return true
}

// companionSleepFromStorage reads what companionSleepToStorage wrote, and
// drops anything malformed or already over — storage is whatever another
// build or the user left there.
export function companionSleepFromStorage(raw: string | null, now: number): CompanionSleep | null {
  if (!raw) return null
  let value: unknown
  try {
    value = JSON.parse(raw)
  } catch {
    return null
  }
  if (!value || typeof value !== 'object') return null
  const { mode, until } = value as { mode?: unknown; until?: unknown }
  if (mode === 'next-alert') return { mode, until: null }
  if (mode === 'hour' && typeof until === 'number' && Number.isFinite(until)) {
    const sleep: CompanionSleep = { mode, until }
    return companionSleepActive(sleep, now) ? sleep : null
  }
  return null
}

export function companionSleepToStorage(sleep: CompanionSleep | null): string | null {
  return sleep ? JSON.stringify(sleep) : null
}

// --- Gaze (#1191): the eyes lean a few px toward a nearby pointer.
export const COMPANION_GAZE_RADIUS_PX = 200
export const COMPANION_GAZE_MAX_OFFSET_PX = 3

// Expressions whose eyes are not pupil-shaped (a curve, a flat line, a
// star) — leaning them toward the pointer would not read as a gaze, so
// gaze offset never applies here.
export const COMPANION_GAZE_EXCLUDED_EXPRESSIONS: readonly CompanionExpression[] = [
  'happy',
  'upset',
  'sleepy',
  'greeting',
]

export type CompanionGazeOffset = { x: number; y: number }

// companionGazeApplies is false for the four expressions above; true for
// the rest (neutral, working, alert, wary all keep eye shapes a small
// lean still reads on).
export function companionGazeApplies(expression: CompanionExpression): boolean {
  return !COMPANION_GAZE_EXCLUDED_EXPRESSIONS.includes(expression)
}

// companionGazeOffset computes how far the eyes lean toward `pointer` from
// CASE's `center`: 0 past `radius` px away, scaling linearly up to
// `maxOffset` px at the radius's edge. Pure geometry — no DOM, no clamping
// surprises: the result is always within [-maxOffset, maxOffset] on both
// axes.
export function companionGazeOffset(
  center: { x: number; y: number },
  pointer: { x: number; y: number },
  radius = COMPANION_GAZE_RADIUS_PX,
  maxOffset = COMPANION_GAZE_MAX_OFFSET_PX,
): CompanionGazeOffset {
  const dx = pointer.x - center.x
  const dy = pointer.y - center.y
  const dist = Math.hypot(dx, dy)
  if (dist > radius || radius <= 0) return { x: 0, y: 0 }
  const scale = maxOffset / radius
  const clamp = (v: number) => Math.max(-maxOffset, Math.min(maxOffset, v))
  return { x: clamp(dx * scale), y: clamp(dy * scale) }
}

// pruneFailures drops anything older than 30 minutes, de-duplicates by
// key — a replayed SSE event (a reconnect, or /v1/events/history replay)
// must not render as two bubble lines for the same failure, which would
// also break Svelte's keyed each — and keeps only the newest 5, so the
// bubble never grows into a log. A duplicate key keeps its latest
// occurrence's content and moves to that occurrence's position, so the
// newest-5 cut still means newest.
export function pruneFailures(failures: CompanionFailure[], now: number): CompanionFailure[] {
  const fresh = failures.filter((failure) => now - failure.at <= failureWindowMs)
  const byKey = new Map<string, CompanionFailure>()
  for (const failure of fresh) {
    byKey.delete(failure.key)
    byKey.set(failure.key, failure)
  }
  return Array.from(byKey.values()).slice(-maxFailures)
}

// companionFailedSessionIds is the set of sessions a recent failure
// belongs to. companionTurnsJustFinished uses it so a turn that
// disappeared from `activity` because it failed is never read as "just
// finished" — that is upset, not happy.
export function companionFailedSessionIds(failures: CompanionFailure[], now: number): Set<string> {
  const ids = new Set<string>()
  for (const failure of pruneFailures(failures, now)) {
    if (failure.sessionId) ids.add(failure.sessionId)
  }
  return ids
}

// companionFailureFromEvent turns a qualifying SSE notification (severity
// error/critical) into a failure line. Everything else (info, warn,
// success, embodiment, or a category "companion" event — #1192 routes
// those through companionServerCueFromEvent instead, regardless of the
// severity it happens to carry) is not a failure and returns null.
export function companionFailureFromEvent(event: NotificationMessage, now: number): CompanionFailure | null {
  if (!event || event.type === 'keepalive') return null
  if (isCompanionEvent(event)) return null
  const severity = (event.severity || '').trim().toLowerCase()
  if (severity !== 'error' && severity !== 'critical') return null
  const title = clipText(event.title || event.category || 'failure', 70)
  const sessionId = event.session_id ? event.session_id.trim() : ''
  return {
    key: `failure:${event.id ?? `${event.category}:${event.timestamp}:${title}`}`,
    sessionId: sessionId || undefined,
    label: title,
    at: now,
  }
}

// companionWaitingKeys is the set of line keys that count as "something is
// waiting" (approvals and failures, not running turns) — the input to
// companionShouldOpen on the next tick.
export function companionWaitingKeys(lines: CompanionLine[]): Set<string> {
  return new Set(lines.filter((line) => line.kind !== 'running').map((line) => line.key))
}

// companionShouldOpen is true only when a line not present before is a new
// approval wait or a new failure: running turns and turns finishing never
// reopen the bubble by themselves. `primed` must be false for the very
// first evaluation after the component mounts, so whatever was already
// waiting when CASE first renders (e.g. the page was just reloaded) is
// treated as already-there, not new, and does not pop the bubble open.
export function companionShouldOpen(primed: boolean, prevWaitingKeys: ReadonlySet<string>, lines: CompanionLine[]): boolean {
  if (!primed) return false
  return lines.some((line) => line.kind !== 'running' && !prevWaitingKeys.has(line.key))
}

// companionShouldAutoClose is true once a bubble that opened itself has
// nothing left to show it for (its last approval wait, failure or server
// line is gone — answered, navigated to, dismissed, or expired). A bubble
// the user opened by hand (`autoOpened: false`) is never closed by this:
// only the thing that opened it on its own closes it on its own.
// `hasServerLine` (#1192) keeps a self-opened bubble up while a companion
// event's line is still showing, even once every approval/failure line it
// may have opened alongside has cleared.
export function companionShouldAutoClose(autoOpened: boolean, lines: CompanionLine[], hasServerLine = false): boolean {
  return autoOpened && companionWaitingKeys(lines).size === 0 && !hasServerLine
}

// --- Server-driven cue (#1192): the wire format a category "companion"
// SSE event uses (internal/tarsserver notificationEvent.Expression) and
// the pure validation that turns one into a CompanionServerCue, or null
// when the whole event should be ignored.

const COMPANION_EVENT_CATEGORY = 'companion'
const COMPANION_SERVER_LINE_MAX_LEN = 140
// A reconnect or a slow consumer must not play a stale companion event
// minutes after the fact — there is no /v1/events/history replay for this
// category (the server never persists it), but this still guards a
// buffered/delayed delivery.
export const COMPANION_SERVER_EVENT_MAX_AGE_MS = 60_000

function isCompanionEvent(event: NotificationMessage): boolean {
  return (event.category || '').trim().toLowerCase() === COMPANION_EVENT_CATEGORY
}

// companionServerCueFromEvent validates a category "companion" SSE event
// and turns it into a CompanionServerCue, or null to ignore the whole
// event. Ignored: anything not category "companion", an expression not in
// COMPANION_EXPRESSIONS, a coalesced replay, a missing/unparseable
// timestamp, or one older than COMPANION_SERVER_EVENT_MAX_AGE_MS.
//
// A non-empty `message` becomes the bubble line (plain text only — never
// rendered as HTML — and clipped like every other label here) unless
// `session_id` names a session already on screen (`viewedSessionIds`):
// that session's own thread/screen already shows the message, so only the
// expression carries over, same as companionState already leaves out a
// viewed session's own pending/running lines. An empty `message` (the
// body_only case) always returns expression-only, regardless of
// session_id.
export function companionServerCueFromEvent(
  event: NotificationMessage,
  now: number,
  viewedSessionIds?: CompanionViewedSessionIds,
): CompanionServerCue | null {
  if (!event || event.type === 'keepalive') return null
  if (!isCompanionEvent(event)) return null
  if (event.coalesced) return null
  const expression = (event.expression || '').trim()
  if (!COMPANION_EXPRESSIONS.includes(expression as CompanionExpression)) return null
  const at = Date.parse(event.timestamp)
  if (!Number.isFinite(at)) return null
  if (now - at > COMPANION_SERVER_EVENT_MAX_AGE_MS) return null

  const resolved = expression as CompanionExpression
  const rawLine = (event.message || '').trim()
  if (!rawLine) return { expression: resolved }

  const sessionId = (event.session_id || '').trim() || undefined
  if (sessionId && viewedSessionIdSet(viewedSessionIds).has(sessionId)) return { expression: resolved }

  const line = clipText(rawLine, COMPANION_SERVER_LINE_MAX_LEN)
  const cue: CompanionServerCue = sessionId ? { expression: resolved, line, sessionId } : { expression: resolved, line }
  const brief = companionBriefFromWire(event.brief)
  if (brief.length > 0) cue.brief = brief
  const actions = companionCheckInActionsFromWire(event.actions, event.entry_id)
  if (actions.length > 0) {
    cue.actions = actions
    cue.entryId = (event.entry_id || '').trim()
  }
  return cue
}

// CompanionAskContext is what a question typed into CASE's bubble becomes
// (tars#1236): `prompt` is sent as the chat message (the user's own
// words, so the main session's transcript shows exactly what they typed),
// `context` is guidance for the model only, sent as `console_context` (see
// lib/consoleContext.ts) — the companion tone, the console area, and no
// tools unless asked. The turn runs on the main session, not a new one;
// see lib/companionAsk.ts for the request/tier logic built on top of this.
export interface CompanionAskContext {
  prompt: string
  context: string
}

export function companionAskContext(raw: string, routeView?: string, locale?: string | null): CompanionAskContext {
  const lang = normalizeCompanionLocale(locale)
  const prompt = clipText(raw.trim(), 600)
  const route = (routeView || 'unknown').trim()
  const context = lang === 'ko'
    ? [
        '이 메시지는 콘솔의 컴패니언에게 건넨 말이야. TARS 콘솔 안의 컴패니언처럼 답해줘.',
        `현재 콘솔 영역: ${companionAreaLabel(routeView, lang)} (${route}).`,
        '짧게 답하고, 실용적인 다음 행동 하나만 제안해. 내가 명시적으로 요청하지 않으면 도구를 실행하지 마.',
      ]
    : [
        'This message was said to the companion in the Console. Act as the TARS companion inside the Console.',
        `Current console area: ${companionAreaLabel(routeView, lang)} (${route}).`,
        'Answer briefly, give one practical next action, and do not run tools unless I explicitly ask.',
      ]
  return { prompt, context: context.join('\n') }
}

function companionAreaLabel(routeView?: string, locale: CompanionLocale = 'en'): string {
  const labels: Record<CompanionLocale, Record<string, string>> = {
    en: {
      chat: 'this chat',
      pulse: 'Pulse',
      reflection: 'Reflection',
      agentruntime: 'Agent Runtime',
      tasks: 'Plans',
      config: 'Settings',
      logs: 'Logs',
      analytics: 'Analytics',
      memory: 'Memory',
      home: 'Mission Control',
      default: 'the Console',
    },
    ko: {
      chat: '이 채팅',
      pulse: '펄스',
      reflection: '리플렉션',
      agentruntime: '에이전트 런타임',
      tasks: '계획',
      config: '설정',
      logs: '로그',
      analytics: '분석',
      memory: '메모리',
      home: '미션 컨트롤',
      default: '콘솔',
    },
  }
  return labels[locale][routeView || 'default'] || labels[locale].default
}

function clipText(value: string, max: number): string {
  const text = value.replace(/\s+/g, ' ').trim()
  if (text.length <= max) return text
  return `${text.slice(0, Math.max(0, max - 3)).trim()}...`
}
