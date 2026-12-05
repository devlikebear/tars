// What the focus template screen says about a template's versions
// (GET /v1/focus/templates/{id}/versions, focuspipeline/template_versions.go
// and template_evidence.go). Pure: the strings come in as a parameter.
import type { FocusTemplateVersion, FocusTemplateVersionStats } from './types'
import type { focusEn } from '../i18n/sections/focus'

export type FocusTemplateVersionStrings = (typeof focusEn)['templateEditor']['versions']

// The row's name: "v3" for a recorded version; for a built-in template the
// build it ran in; for tasks from before versions, that.
export function versionLabel(v: FocusTemplateVersion, builtin: boolean, s: FocusTemplateVersionStrings): string {
  if (v.n > 0) return s.badge(v.n)
  if (builtin) return v.current ? s.thisBuild : s.earlierBuild
  return s.beforeVersions
}

// Why the version was made, and when (date only).
export function versionOrigin(v: FocusTemplateVersion, s: FocusTemplateVersionStrings): string {
  let why = ''
  switch (v.reason) {
    case 'saved':
      why = s.saved
      break
    case 'found':
      why = s.found
      break
    case 'restored':
      why = v.restored_from ? s.restoredFrom(v.restored_from) : s.saved
      break
    case 'proposal':
      why = s.proposal
      break
  }
  const day = v.at ? v.at.slice(0, 10) : ''
  return [day, why].filter(Boolean).join(' · ')
}

// The numbers of the ended tasks that ran the version, in one line.
export function versionStatsText(stats: FocusTemplateVersionStats | undefined, s: FocusTemplateVersionStrings): string {
  if (!stats || stats.tasks === 0) return s.noTasks
  const parts = [s.tasks(stats.tasks), s.meanRetries(stats.mean_retries.toFixed(1))]
  if (stats.criticals > 0) parts.push(s.criticals(stats.criticals))
  const ends = s.ends(stats.merged, stats.stopped, stats.goal_ended)
  if (ends) parts.push(ends)
  return parts.join(' · ')
}

// Only a recorded version of a user template that is not the current
// content can be gone back to.
export function canRestoreVersion(v: FocusTemplateVersion, builtin: boolean): boolean {
  return !builtin && v.n > 0 && !v.current
}
