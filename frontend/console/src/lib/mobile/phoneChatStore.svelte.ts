// One focus chat on one paired desk, as the phone's chat screen holds it
// (docs/plans/focus-chat W5): the chat, its history, the running turn's feed,
// permission questions answered once / for this chat / deny (C8), "seen"
// while the screen shows, and the chat's own settings. A message typed while
// a reply is being written waits for it, as on the desk. A message the desk
// did not take (no answer) is kept in the Keychain and sent again only when
// the person says so. The network and storage come in through the
// constructor so tests run it under Node.
import { APIRequestError, type APITarget } from '../api/client.ts'
import type { FocusChat, FocusChatPatch, FocusChatsAPI, FocusTaskDraft } from '../api/focusChats.ts'
import type { ChatApproval } from '../chatApproval.ts'
import { withdrawPendingApprovals } from '../chatApproval.ts'
import type { ChatMessage } from '../chatMessages.ts'
import { foldDraftHistory, plainApprovals, takeQueued, type TaskDraftLabels } from '../focusChat.ts'
import { planSendNow, sendNowOutcome } from '../sendNow.ts'
import { applySideEvent, historyMessages } from '../sideSession.ts'
import { targetOf, type PairedDesktop } from './desktops.ts'
import type { RemoteChatAPI } from './remoteChat.ts'
import { chatFailureOf, unsentKey, type ChatFailure } from './phoneChats.ts'
import type { SecureStore } from './secureStore.ts'

export type PhoneChatDeps = {
  chats: (target: APITarget) => Pick<FocusChatsAPI, 'get' | 'history' | 'patch' | 'seen' | 'draftTask'>
  turns: Pick<RemoteChatAPI, 'send' | 'attach' | 'cancel' | 'cancelResult' | 'answerPermission'>
  storage: SecureStore
  labels: () => TaskDraftLabels
}

const isAPIError = (err: unknown): err is APIRequestError => err instanceof APIRequestError

export class PhoneChatStore {
  chat = $state<FocusChat | null>(null)
  messages = $state<ChatMessage[]>([])
  running = $state(false)
  loading = $state(false)
  missing = $state(false)
  // Why the last read or send failed ('' none), and a refused send's note.
  failure = $state<ChatFailure | ''>('')
  busy = $state(false)
  queue = $state<string[]>([])
  // A message the desk did not take, kept until sent again or dropped.
  unsent = $state('')
  drafting = $state(false)

  #deps: PhoneChatDeps
  #desktop: PairedDesktop | null = null
  #sessionID = ''
  #controller: AbortController | null = null
  #token = 0
  // #settling is true while a finished turn reloads the history: a send
  // started then would have its new messages replaced by that older read,
  // so the queue waits for #ended to send it.
  #settling = false

  constructor(deps: PhoneChatDeps) {
    this.#deps = deps
  }

  get sessionID(): string {
    return this.#sessionID
  }

  #api() {
    return this.#deps.chats(targetOf(this.#desktop!))
  }

  async open(desktop: PairedDesktop, sessionID: string): Promise<void> {
    const token = ++this.#token
    this.#controller?.abort()
    this.#controller = null
    this.#desktop = desktop
    this.#sessionID = sessionID
    this.running = false
    this.missing = false
    this.failure = ''
    this.messages = []
    this.chat = null
    this.loading = true
    try {
      this.unsent = (await this.#deps.storage.get(unsentKey(desktop.id, sessionID))) ?? ''
      await Promise.all([this.reloadChat(token), this.#loadHistory(token)])
      if (token === this.#token && !this.missing) void this.follow()
    } finally {
      if (token === this.#token) this.loading = false
    }
  }

  close(): void {
    this.#token++
    this.#controller?.abort()
    this.#controller = null
    this.#desktop = null
  }

  async reloadChat(token = this.#token): Promise<void> {
    if (!this.#desktop) return
    try {
      const chat = await this.#api().get(this.#sessionID)
      if (token === this.#token) this.chat = chat
    } catch (err) {
      if (token !== this.#token) return
      if (isAPIError(err) && err.status === 404) this.missing = true
      else this.failure = chatFailureOf(err, isAPIError)
    }
  }

  async #loadHistory(token: number): Promise<void> {
    if (!this.#desktop) return
    try {
      const history = await this.#api().history(this.#sessionID)
      if (token === this.#token) this.messages = plainApprovals(historyMessages(foldDraftHistory(history, this.#deps.labels())))
    } catch (err) {
      if (token === this.#token && isAPIError(err) && err.status === 404) this.missing = true
    }
  }

  // seen tells the desk the replies were read; the screen calls it while
  // it shows and the chat is unread.
  async seen(): Promise<void> {
    if (!this.#desktop || !this.chat?.unread) return
    const token = this.#token
    try {
      const chat = await this.#api().seen(this.#sessionID)
      if (token === this.#token) this.chat = chat
    } catch {
      // The dot stays until the next look.
    }
  }

  // follow attaches to a turn running in the chat (the desk's first turn,
  // one sent from the desk, or the draft turn).
  async follow(): Promise<void> {
    if (!this.#desktop || this.running) return
    const token = this.#token
    const ac = new AbortController()
    this.#controller = ac
    const replyId = `phone-reply-${Date.now()}`
    let attached = false
    try {
      attached = await this.#deps.turns.attach(targetOf(this.#desktop), this.#sessionID, (event) => {
        if (token !== this.#token) return
        this.running = true
        this.messages = plainApprovals(applySideEvent(this.messages, event, replyId))
      }, ac.signal)
    } catch {
      // Aborted, or the turn ended as it attached.
    } finally {
      if (this.#controller === ac) this.#controller = null
      if (token === this.#token && (attached || this.running)) await this.#ended(token)
    }
  }

  async #ended(token: number): Promise<void> {
    this.running = false
    this.#settling = true
    this.messages = withdrawPendingApprovals(this.messages)
    try {
      await Promise.all([this.#loadHistory(token), this.reloadChat(token)])
    } finally {
      this.#settling = false
    }
    if (token === this.#token) void this.#sendQueued()
  }

  async #sendQueued(): Promise<void> {
    if (this.running || this.queue.length === 0) return
    const { message, rest } = takeQueued(this.queue)
    this.queue = rest
    if (message) await this.send(message)
  }

  async send(text: string): Promise<void> {
    const trimmed = text.trim()
    if (!trimmed || !this.#desktop) return
    if (this.running) {
      this.queue = [...this.queue, trimmed]
      return
    }
    const token = this.#token
    const desktop = this.#desktop
    const target = targetOf(desktop)
    this.failure = ''
    this.busy = false
    if (this.chat?.archived) {
      // Sending brings an archived chat back (W7).
      this.chat = await this.#api().patch(this.#sessionID, { archived: false }).catch(() => this.chat)
    }
    this.running = true
    const userId = `phone-user-${Date.now()}`
    this.messages = [...this.messages, { id: userId, role: 'user', text: trimmed }]
    const replyId = `phone-reply-${Date.now()}`
    const ac = new AbortController()
    this.#controller = ac
    let refused = false
    let lost = false
    try {
      await this.#deps.turns.send(target, this.#sessionID, trimmed, (event) => {
        if (token !== this.#token) return
        this.messages = plainApprovals(applySideEvent(this.messages, event, replyId))
      }, ac.signal)
    } catch (err) {
      if (isAPIError(err) && err.status === 409) {
        // Another turn holds the chat: the words wait for it.
        refused = true
        this.busy = true
        this.queue = [...this.queue, trimmed]
      } else if (!(err instanceof DOMException && err.name === 'AbortError')) {
        this.failure = chatFailureOf(err, isAPIError)
        lost = !isAPIError(err)
      }
      if (refused || lost) this.messages = this.messages.filter((m) => m.id !== userId)
      if (lost) {
        // The desk never took it: keep it on the phone for "Send again".
        this.unsent = trimmed
        await this.#deps.storage.set(unsentKey(desktop.id, this.#sessionID), trimmed)
      }
    } finally {
      if (this.#controller === ac) this.#controller = null
      if (token === this.#token) {
        if (refused || lost) {
          this.running = false
          if (refused) void this.follow()
        } else {
          await this.#ended(token)
        }
      }
    }
  }

  async resend(): Promise<void> {
    const text = this.unsent
    if (!text || !this.#desktop || this.running) return
    await this.dropUnsent()
    await this.send(text)
  }

  async dropUnsent(): Promise<void> {
    if (!this.#desktop) return
    this.unsent = ''
    await this.#deps.storage.remove(unsentKey(this.#desktop.id, this.#sessionID))
  }

  async cancel(): Promise<void> {
    if (!this.#desktop) return
    await this.#deps.turns.cancel(targetOf(this.#desktop), this.#sessionID).catch(() => false)
  }

  // sendNow sends what was typed (with anything already queued) without
  // waiting for the reply being written: the words join the queue, the turn
  // is cancelled, and the queue goes out as the turn lets go of the chat.
  // When the desk does not confirm that, the words stay queued and go as
  // they do after any turn.
  async sendNow(text: string): Promise<void> {
    if (!this.#desktop) return
    const { message } = planSendNow(this.queue, text)
    if (!message) return
    if (!this.running) {
      this.queue = []
      await this.send(message)
      return
    }
    this.queue = [message]
    const target = targetOf(this.#desktop)
    const turns = this.#deps.turns
    const result = turns.cancelResult
      ? await turns.cancelResult(target, this.#sessionID)
      : await turns.cancel(target, this.#sessionID).then((cancelled) => ({ cancelled, ended: cancelled }), () => ({ cancelled: false, ended: false }))
    // The stream that was running sends the queue when it ends; this covers
    // a turn that had already ended without anyone left to send it.
    // While the ended turn still reloads the history, #ended sends it after.
    if (sendNowOutcome(result) === 'send' && !this.running && !this.#settling) await this.#sendQueued()
  }

  // answerPermission is the call ChatApprovalCard makes: once, for this
  // chat, or deny (C8) — never allow_always, never a mode.
  async answerPermission(approval: ChatApproval, decision: string): Promise<void> {
    if (!this.#desktop) throw new Error('no desk')
    if (decision !== 'allow_once' && decision !== 'allow_session' && decision !== 'deny') throw new Error('not offered on a phone')
    await this.#deps.turns.answerPermission(targetOf(this.#desktop), approval.requestId, approval.sessionId, decision)
  }

  updateApproval(next: ChatApproval): void {
    this.messages = this.messages.map((m) => (m.approval?.requestId === next.requestId ? { ...m, approval: next } : m))
  }

  async patch(patch: FocusChatPatch): Promise<boolean> {
    if (!this.#desktop) return false
    try {
      this.chat = await this.#api().patch(this.#sessionID, patch)
      return true
    } catch (err) {
      this.failure = chatFailureOf(err, isAPIError)
      return false
    }
  }

  // draftTask asks the chat to write the task it settled; null when it
  // could not (busy: a reply is being written).
  async draftTask(): Promise<{ draft: FocusTaskDraft } | { error: ChatFailure | 'busy' }> {
    if (!this.#desktop || this.drafting) return { error: 'failed' }
    if (this.running) return { error: 'busy' }
    const token = this.#token
    this.drafting = true
    try {
      return { draft: await this.#api().draftTask(this.#sessionID) }
    } catch (err) {
      return { error: isAPIError(err) && err.status === 409 ? 'busy' : chatFailureOf(err, isAPIError) }
    } finally {
      this.drafting = false
      if (token === this.#token) await Promise.all([this.#loadHistory(token), this.reloadChat(token)])
    }
  }
}
