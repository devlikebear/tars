// The Tasks tab's chats as runes state: each desk that answers is asked for
// its focus chats, active and archived, the way TaskStore asks for its
// pipelines. A desk that does not answer leaves the group (its name is
// already under the list). The network comes in through the constructor.
import type { APITarget } from '../api/client.ts'
import type { FocusChatsAPI } from '../api/focusChats.ts'
import { targetOf, type PairedDesktop } from './desktops.ts'
import { phoneChats, type DeskChats, type PhoneChat } from './phoneChats.ts'

export class ChatListStore {
  byDesk = $state<Record<string, DeskChats>>({})
  failed = $state<string[]>([])
  loaded = $state(false)

  grouped = $derived(phoneChats(Object.values(this.byDesk)))
  active = $derived<PhoneChat[]>(this.grouped.active)
  archived = $derived<PhoneChat[]>(this.grouped.archived)

  #api: (target: APITarget) => Pick<FocusChatsAPI, 'list'>
  #reads = new Map<string, number>()
  #seq = 0

  constructor(deps: { api: (target: APITarget) => Pick<FocusChatsAPI, 'list'> }) {
    this.#api = deps.api
  }

  async refresh(online: PairedDesktop[]): Promise<void> {
    const ids = new Set(online.map((d) => d.id))
    this.byDesk = Object.fromEntries(Object.entries(this.byDesk).filter(([id]) => ids.has(id)))
    this.failed = this.failed.filter((id) => ids.has(id))
    try {
      await Promise.all(online.map((d) => this.refreshDesktop(d)))
    } finally {
      this.loaded = true
    }
  }

  async refreshDesktop(desktop: PairedDesktop): Promise<void> {
    const seq = ++this.#seq
    this.#reads.set(desktop.id, seq)
    const api = this.#api(targetOf(desktop))
    try {
      // A desk from before focus chats answers 403/404: no chats there.
      const [chats, archived] = await Promise.all([api.list(false), api.list(true)])
      if (this.#reads.get(desktop.id) !== seq) return
      this.byDesk = { ...this.byDesk, [desktop.id]: { desktopID: desktop.id, desktopName: desktop.name, chats, archived } }
      this.failed = this.failed.filter((id) => id !== desktop.id)
    } catch {
      if (this.#reads.get(desktop.id) !== seq) return
      const { [desktop.id]: _gone, ...rest } = this.byDesk
      this.byDesk = rest
      if (!this.failed.includes(desktop.id)) this.failed = [...this.failed, desktop.id]
    }
  }
}
