// The New task form's "More options" section (FocusNewTask.svelte): the
// folder, the goal and Start are always shown; the template, how much the
// task decides by itself, extra folders, worktree isolation and every
// opt-in fold under one section. These pure helpers decide when that
// section has to open by itself and remember the person's own choice.
// Nothing here changes what the form sends.

import type { FocusAutonomy } from './focus'

export interface NewTaskOptionsState {
  // The template the form preselected (the server's default for new tasks,
  // else dev) and the one chosen now.
  defaultTemplateId: string
  templateId: string
  autonomy: FocusAutonomy
  // Extra-folder rows, empty ones included: a row the person added is a
  // change even before it holds a path.
  extraDirs: number
  // Worktree isolation set away from the server's default for the folder
  // and template (isolateDefault).
  isolateChanged: boolean
  visualPlan: boolean
  // On by default: off is the change.
  screenChecks: boolean
  // Aside's regular (signed-in) window for those checks; off by default.
  // It counts only while it would be sent (screen checks on, e2e off).
  regularWindow: boolean
  e2e: boolean
  secondOpinion: boolean
  execTier: boolean
  harnessProposal: boolean
  verifyPromotion: boolean
}

// changedOptions counts the options that differ from what Start sends when
// the person touches nothing.
export function changedOptions(state: NewTaskOptionsState): number {
  return [
    state.templateId !== state.defaultTemplateId,
    state.autonomy !== 'auto',
    state.extraDirs > 0,
    state.isolateChanged,
    state.visualPlan,
    !state.screenChecks,
    state.regularWindow && state.screenChecks && !state.e2e,
    state.e2e,
    state.secondOpinion,
    state.execTier,
    state.harnessProposal,
    state.verifyPromotion,
  ].filter(Boolean).length
}

// optionsMustOpen is true when the section cannot stay folded: an option
// holds a value other than its default, or something inside it keeps Start
// disabled (a problem the person has to see to fix).
export function optionsMustOpen(state: NewTaskOptionsState, problem: boolean): boolean {
  return problem || changedOptions(state) > 0
}

// The person's own open/closed choice, per browser.
export const NEW_TASK_OPTIONS_KEY = 'tars.focus.newTask.options'

type KeyValueStore = Pick<Storage, 'getItem' | 'setItem'>

export function readOptionsOpen(storage: KeyValueStore | null | undefined): boolean {
  try {
    return storage?.getItem(NEW_TASK_OPTIONS_KEY) === 'open'
  } catch {
    return false
  }
}

export function writeOptionsOpen(storage: KeyValueStore | null | undefined, open: boolean): void {
  try {
    storage?.setItem(NEW_TASK_OPTIONS_KEY, open ? 'open' : 'closed')
  } catch {
    // Private mode or storage off: the section just starts folded next time.
  }
}
