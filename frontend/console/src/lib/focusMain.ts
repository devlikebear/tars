// The focus board's input (Focus v3 phase 4, docs/plans/focus-main): one
// line above the board. What a line asks for is decided here by fixed rules
// — never by a model, never with a guess about which task a word means:
//
//   - a bare "yes" or "stop" controls nothing: it points at the buttons of
//     the tasks that run or wait (start, approve, stop and resume are those
//     buttons, which name their task);
//   - a status question is answered from the board's own facts (the task
//     list and /v1/chat/activity), no model;
//   - a request to change code opens a draft in the New task sheet, which
//     the person starts (the server holds it in plan mode until they
//     approve its plan);
//   - a plain question goes to one focus chat with no folder;
//   - anything else asks the person which of the last two it is.
//
// The rules only read the text; the server checks every folder and request
// again when the person acts.
import { focusBoard, type BoardActivity, type BoardRow } from './focusBoard.ts'
import type { FocusListItem } from './types.ts'

export type BoardIntent = 'control' | 'status' | 'task' | 'question' | 'ambiguous'

export type BoardRoute = {
  intent: BoardIntent
  // The tasks the text names by their title (session ids), for status.
  tasks: string[]
}

// A folder the owner registered (GET /v1/focus/folders).
export type BoardFolder = { path: string; name: string; exists?: boolean }

const controlWords = new Set([
  '응', '어', '네', '넹', '예', '그래', '좋아', '오케이', 'ㅇㅇ', 'ㅇㅋ', '해', '해줘', '진행', '진행해', '진행해줘', '고', '가자',
  '승인', '승인해', '승인해줘', '계속', '계속해', '계속해줘', '재개', '재개해', '재개해줘', '시작', '시작해', '시작해줘',
  '멈춰', '멈춰줘', '멈춰요', '그만', '그만해', '중단', '중단해', '중단해줘', '중지', '중지해', '중지해줘', '취소', '취소해', '취소해줘',
  'ok', 'okay', 'yes', 'y', 'yep', 'sure', 'go', 'go ahead', 'do it', 'approve', 'approve it', 'continue', 'resume', 'start',
  'stop', 'stop it', 'cancel', 'cancel it', 'halt', 'abort', 'pause',
])

const demonstratives = /^(그거|이거|저거|그것|이것|저것|그걸|이걸|저걸|it|that|this)\s+/

const statusPhrases = [
  '어디까지', '진행 상황', '진행상황', '진행 상태', '상태 알려', '상태는', '상태가', '어떻게 됐', '어떻게 되고', '어떻게 돼', '끝났', '다 됐', '다됐',
  '뭐 하고', '뭐하고', '뭐가 돌', '돌고 있', '기다리는', '대기 중', '대기중', '현황',
  'status', 'progress', 'how far', "what's running", 'what is running', 'is it done', 'done yet', 'where are we', 'waiting on me', "how's it going",
]

const taskPhrases = [
  '하자', '해보자', '만들어', '고쳐', '수정해', '추가해', '구현해', '리팩터링', '리팩토링', '바꿔', '개선해', '작성해', '정리해', '지워', '삭제해',
  '업데이트해', '옮겨', '분리해', '테스트 추가',
  "let's", 'lets ', 'fix ', 'add ', 'implement', 'refactor', 'build ', 'create ', 'write ', 'update ', 'remove ', 'rename ', 'migrate ',
]

const questionPhrases = [
  '뭐', '왜', '어떻게', '언제', '누구', '어디', '알려', '설명', '어때', '인가', '일까', '나요', '까요', '니?',
  'what', 'why', 'how', 'when', 'who', 'where', 'explain', 'tell me', 'is there', 'are there', 'can you', 'could you',
]

function normalize(text: string): string {
  return text.toLowerCase().replace(/\s+/g, ' ').trim()
}

// controlWord reports whether the whole line is one control word ("응",
// "그거 멈춰 줘", "stop it"), punctuation and politeness aside.
export function controlWord(text: string): boolean {
  let s = normalize(text).replace(/[.!?~,…]+/g, ' ').trim()
  s = s.replace(demonstratives, '')
  s = s.replace(/\s*(please|요|주세요)$/u, '').trim()
  const joined = s.replace(/\s+/g, '')
  return controlWords.has(s) || controlWords.has(joined)
}

function hasAny(text: string, phrases: string[]): boolean {
  return phrases.some((p) => text.includes(p))
}

// Words too common to name a task by ("the" is in most English titles).
const commonWords = new Set([
  'the', 'and', 'for', 'with', 'from', 'into', 'this', 'that', 'these', 'those', 'what', 'how', 'is', 'are', 'was', 'it', 'its', 'to', 'of', 'in', 'on', 'at', 'by', 'an', 'or', 'be',
  'task', 'tasks', 'far', 'going', 'status', 'progress', 'done', 'yet', 'where', 'we',
  '작업', '그거', '이거', '저거', '지금', '어디까지', '상태', '진행',
])

function nameWords(text: string): string[] {
  return normalize(text).split(/[^\p{L}\p{N}_-]+/u).filter((w) => [...w].length >= 2 && !commonWords.has(w))
}

// namedTasks are the tasks whose title shares a word of two letters or
// more with the text, common words aside.
export function namedTasks(text: string, items: FocusListItem[]): string[] {
  const words = new Set(nameWords(text))
  if (words.size === 0) return []
  const hits: string[] = []
  for (const item of items) {
    const titleWords = nameWords(item.title || item.goal || '')
    // A Korean particle sticks to the word it follows ("리팩터링이"): a
    // text word that starts with a title word names it too.
    if (titleWords.some((w) => words.has(w) || [...words].some((x) => x.startsWith(w)))) hits.push(item.session_id)
  }
  return hits
}

// routeBoardInput decides what a line asks for. Control first (a bare
// "yes" must never read as anything else), then status, a request for
// work, a question, and the rest is the person's to say.
export function routeBoardInput(text: string, items: FocusListItem[]): BoardRoute {
  const s = normalize(text)
  if (!s) return { intent: 'ambiguous', tasks: [] }
  if (controlWord(s)) return { intent: 'control', tasks: [] }
  if (hasAny(s, statusPhrases)) return { intent: 'status', tasks: namedTasks(s, items) }
  // "How do I fix this?" asks; "fix this" asks for work.
  if (s.endsWith('?') && hasAny(s, questionPhrases)) return { intent: 'question', tasks: [] }
  if (hasAny(` ${s} `, taskPhrases)) return { intent: 'task', tasks: [] }
  if (s.endsWith('?') || hasAny(s, questionPhrases)) return { intent: 'question', tasks: [] }
  return { intent: 'ambiguous', tasks: [] }
}

// The board's facts a status answer reads.
export type BoardStatus = {
  // The named tasks when the text named exactly one, else every task that
  // runs, waits or works, most urgent first.
  rows: BoardRow[]
  named: boolean
  running: number
  waiting: number
  working: number
}

const activeGroups = ['waiting', 'running', 'facts', 'working', 'stopped'] as const

// boardStatus answers a status question from the board's facts alone.
export function boardStatus(route: BoardRoute, items: FocusListItem[], activity: BoardActivity | null | undefined, now: Date): BoardStatus {
  const board = focusBoard(items, activity, now)
  const active = activeGroups.flatMap((g) => board[g])
  const counts = { running: board.running.length, waiting: board.waiting.length, working: board.working.length + board.facts.length }
  if (route.tasks.length === 1) {
    const row = [...active, ...board.done, ...board.earlier].find((r) => r.item.session_id === route.tasks[0])
    if (row) return { rows: [row], named: true, ...counts }
  }
  return { rows: active.slice(0, 5), named: false, ...counts }
}

// controlTargets are the tasks a "yes" or "stop" could have meant: the ones
// that wait on the person or run, each to be opened and answered with its
// own buttons.
export function controlTargets(items: FocusListItem[], activity: BoardActivity | null | undefined, now: Date): BoardRow[] {
  const board = focusBoard(items, activity, now)
  return [...board.waiting, ...board.running, ...board.working, ...board.facts].slice(0, 5)
}

// BoardFolderPick is what the draft's folder field starts with: a folder
// only when the registered folders leave no doubt, else the candidates.
export type BoardFolderPick = { cwd: string; candidates: BoardFolder[] }

// boardFolder picks the draft's folder: the one registered folder whose
// name the text says, or the only registered folder there is. Two folders
// with the said name (myworks/tars, archive/tars) leave the choice to the
// person, as does a text that names none of several.
export function boardFolder(text: string, folders: BoardFolder[]): BoardFolderPick {
  const usable = folders.filter((f) => f.exists !== false && f.path)
  const s = normalize(text)
  const named = usable.filter((f) => {
    const name = normalize(f.name || '')
    return [...name].length >= 2 && s.includes(name)
  })
  if (named.length === 1) return { cwd: named[0].path, candidates: [] }
  if (named.length > 1) return { cwd: '', candidates: named }
  if (usable.length === 1) return { cwd: usable[0].path, candidates: [] }
  return { cwd: '', candidates: usable }
}

// newBoardRequestID names one proposal: Start sends it with the task, so a
// second click (or a second tab with the same draft) opens the same task.
export function newBoardRequestID(random: () => number = Math.random, now: () => number = Date.now): string {
  const r = Math.floor(random() * 0xffffffff).toString(36)
  return `b-${now().toString(36)}-${r}`
}

// BoardDraft is what "Open draft" hands the New task sheet.
export type BoardDraft = {
  goal: string
  cwd: string
  candidates: BoardFolder[]
  requestId: string
}

// Where a browser kept the board's chat before the server kept it (one per
// server, GET /v1/focus/board chat_id): only cleared now. Per tab, the last
// line and what it led to.
export const BOARD_CHAT_KEY = 'tars.focus.main.chat'
export const BOARD_LAST_KEY = 'tars.focus.main.last'

export type BoardLast = {
  line: string
  intent: BoardIntent
  tasks?: string[]
  draft?: BoardDraft
  answer?: string
}

type KeyValueStore = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

const intents: BoardIntent[] = ['control', 'status', 'task', 'question', 'ambiguous']

// readBoardLast reads the tab's last exchange; anything unreadable is none.
export function readBoardLast(store: KeyValueStore | null | undefined): BoardLast | null {
  try {
    const raw = store?.getItem(BOARD_LAST_KEY)
    if (!raw) return null
    const v = JSON.parse(raw) as BoardLast
    if (typeof v?.line !== 'string' || !intents.includes(v.intent)) return null
    if (v.draft && (typeof v.draft.goal !== 'string' || typeof v.draft.requestId !== 'string' || !Array.isArray(v.draft.candidates))) return null
    return v
  } catch {
    return null
  }
}

export function writeBoardLast(store: KeyValueStore | null | undefined, last: BoardLast | null) {
  try {
    if (last) store?.setItem(BOARD_LAST_KEY, JSON.stringify(last))
    else store?.removeItem(BOARD_LAST_KEY)
  } catch {
    // Not kept: a reload shows the board without it.
  }
}
