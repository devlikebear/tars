// consoleMode holds whether "Show all screens" is on (console_expert_mode
// from /v1/healthz, read by App.svelte before the first screen is drawn).
// Focus mode's screens read it to leave out every link into the workbench
// when it is off (docs/decisions/focus-first-autonomy.md §2); vibe mode's
// screens, frozen, read it the same way.
export const consoleMode = $state({ expert: false })
