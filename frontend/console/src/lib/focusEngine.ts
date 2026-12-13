// The engine a focus task runs on (focus v3): what the engine panel, the
// default engines in settings and the new task show. The server decides
// what may run; these only word it.
import type { FocusEngine, FocusEngineReservation, FocusPipeline } from './types'
import type { FocusEngineTranslations } from '../i18n/sections/focusEngine.ts'

// engineName is an engine's name for a person: its label, else its ref.
export function engineName(engines: FocusEngine[], ref: string): string {
  const e = engines.find((x) => x.ref === ref)
  return e?.label?.trim() || ref
}

// engineOption is one choice of a select: unselectable engines stay in
// the list, disabled, with why.
export type EngineOption = { ref: string; text: string; disabled: boolean }

export function engineOptions(engines: FocusEngine[], text: Pick<FocusEngineTranslations, 'reasons'>): EngineOption[] {
  return engines.map((e) => {
    const name = e.label?.trim() ? `${e.label.trim()} · ${e.model}` : e.ref
    const why = e.selectable ? '' : text.reasons[e.reason ?? ''] ?? e.reason ?? ''
    return { ref: e.ref, text: why ? `${name} (${why})` : name, disabled: !e.selectable }
  })
}

// currentEngine is the engine a task runs on now, '' on Auto.
export function currentEngine(p: FocusPipeline | null | undefined): string {
  return p?.engine?.ref ?? ''
}

// engineGen is the task's engine generation, which a reservation names.
export function engineGen(p: FocusPipeline | null | undefined): number {
  return p?.engine?.gen ?? 0
}

// reservationLine says what became of a reservation, '' for none.
export function reservationLine(r: FocusEngineReservation | undefined, from: string, to: string, text: FocusEngineTranslations): string {
  if (!r) return ''
  const limit = r.reason === 'usage_limit'
  switch (r.state) {
    case 'reserved':
      return text.state.reserved(from, to)
    case 'applying':
      return limit ? text.limit.applied(to) : text.state.applying(to)
    case 'applied':
      return limit ? text.limit.applied(to) : text.state.applied(to)
    case 'cancelled':
      return text.state.cancelled
    case 'ended':
      return text.state.ended
    case 'failed':
      return text.state.failed(to)
  }
  return ''
}

// reserveErrorText words a refused reservation by its code.
export function reserveErrorText(status: number, code: string | undefined, message: string, text: FocusEngineTranslations): string {
  if (status === 403) return text.errors.forbidden as string
  const known = code ? text.errors[code] : undefined
  if (typeof known === 'string') return known
  return (text.errors.failed as (m: string) => string)(message)
}

// consentOf is a consent_required refusal's content, or null.
export type EngineConsent = { toVendor: string; sends: string[] }

export function consentOf(status: number, payload: Record<string, unknown> | undefined): EngineConsent | null {
  if (status !== 409 || payload?.code !== 'consent_required') return null
  const sends = Array.isArray(payload.sends) ? payload.sends.filter((s): s is string => typeof s === 'string') : []
  return { toVendor: typeof payload.to_vendor === 'string' ? payload.to_vendor : '', sends }
}

// vendorName is a company's name, else its id.
export function vendorName(vendor: string, text: Pick<FocusEngineTranslations, 'vendors'>): string {
  return text.vendors[vendor] ?? vendor
}

// newRequestId names one window's reservation.
export function newRequestId(): string {
  const c = globalThis.crypto as Crypto | undefined
  if (c?.randomUUID) return c.randomUUID()
  return `r-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

// defaultsUpdate is the config write for the role defaults: 'auto' or ''
// leaves a role on the tiers.
export function defaultsUpdate(dev: string, chat: string, limitHandoff?: boolean): Record<string, string | boolean> {
  const v = (s: string) => (s === 'auto' ? '' : s.trim())
  const out: Record<string, string | boolean> = { focus_engine_dev: v(dev), focus_engine_chat: v(chat) }
  if (limitHandoff !== undefined) out.focus_limit_handoff_enabled = limitHandoff
  return out
}

// limitNoteText says why a usage limit is waited out instead of handed
// over (the server's goal_mode.limit_note), '' for none or an unknown one.
export function limitNoteText(note: string | undefined, text: Pick<FocusEngineTranslations, 'limit'>): string {
  return note ? text.limit.notes[note] ?? '' : ''
}

// engineRequest is the new task's engine field: nothing when it is the
// default the server would take anyway, 'auto' when the person picked
// Auto over a default.
export function engineRequest(picked: string, defaultRef: string): { engine?: string } {
  if (picked === (defaultRef || 'auto')) return {}
  return { engine: picked }
}

// messageEngine is the engine a person's message in the task goes to when
// it is no longer the one the task's own session started on: the second
// engine while it works on its stage, else a later generation's. '' when
// nothing moved — the server routes a typed turn the same way.
export function messageEngine(p: FocusPipeline | null | undefined): string {
  if (!p) return ''
  const sw = p.engine_switched
  if (sw && sw.stage === p.current && !p.finished_at) return sw.to_ref || sw.to_tier || ''
  return (p.engine?.gen ?? 0) > 0 ? p.engine?.ref ?? '' : ''
}
