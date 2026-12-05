<script lang="ts">
  // The Tasks tab (focus-first phase 2, W10): every focus task on every
  // paired desktop that answers, in the desk board's groups (lib/mobile/
  // tasks over lib/focusBoard). A task held at a critical stop is answered
  // in place with the desk's own three lines and buttons; a row opens the
  // pipeline screen (MobilePipeline).
  import { t } from '../i18n'
  import FocusCritical from '../components/focus/FocusCritical.svelte'
  import { stageLabel } from '../lib/focus'
  import type { PairedDesktop } from '../lib/mobile/desktops'
  import type { TaskStore } from '../lib/mobile/taskStore.svelte'
  import { phoneTaskKey, taskSections, type PhoneTask } from '../lib/mobile/tasks'
  import type { FocusCriticalAction } from '../lib/types'

  interface Props {
    tasks: TaskStore
    desktops: PairedDesktop[]
    // Desktops whose tasks cannot be shown now (asleep, or no answer).
    missing: string[]
    onOpen: (desktopID: string, sessionID: string) => void
  }

  let { tasks, desktops, missing, onOpen }: Props = $props()

  let withEarlier = $state(false)
  const sections = $derived(taskSections(tasks.tasks, withEarlier))
  const earlier = $derived(tasks.tasks.filter((x) => x.group === 'earlier').length)
  const critical = $derived(sections.find((s) => s.group === 'waiting')?.tasks.filter((x) => !!x.item.critical) ?? [])
  const manyDesks = $derived(desktops.length > 1)

  function deskOf(task: PhoneTask): PairedDesktop | undefined {
    return desktops.find((d) => d.id === task.desktopID)
  }

  function answer(task: PhoneTask, action: FocusCriticalAction, note?: string) {
    const desk = deskOf(task)
    if (desk) void tasks.answer(desk, task.item.session_id, action, note)
  }

  function failureOf(task: PhoneTask): string {
    const code = tasks.failures[phoneTaskKey(task)]
    return code ? $t.mobileApp.tasks.answerFailures[code] : ''
  }
</script>

<section class="tasks" aria-label={$t.mobileApp.tasks.title}>
  <h1>{$t.mobileApp.tasks.title}</h1>

  {#if desktops.length === 0}
    <p class="empty" data-testid="phone-tasks-nodesk">{$t.mobileApp.tasks.noComputer}</p>
  {:else}
    {#if !tasks.loaded}
      <p class="empty">{$t.mobileApp.tasks.reading}</p>
    {:else if tasks.tasks.length === 0}
      <p class="empty" data-testid="phone-tasks-empty">{$t.mobileApp.tasks.empty}</p>
    {/if}

    {#if critical.length > 0}
      <div class="critical" data-testid="phone-tasks-critical">
        <h2 class="waiting">{$t.mobileApp.tasks.critical(critical.length)}</h2>
        {#each critical as task (phoneTaskKey(task))}
          {#if task.item.critical}
            <FocusCritical
              critical={task.item.critical}
              busy={tasks.answering === phoneTaskKey(task)}
              error={failureOf(task)}
              onAnswer={(action, note) => answer(task, action, note)}
              onOpen={() => onOpen(task.desktopID, task.item.session_id)}
            />
            {#if manyDesks}<span class="desk">{task.desktopName}</span>{/if}
          {/if}
        {/each}
      </div>
    {/if}

    {#each sections as { group, tasks: list } (group)}
      <div class="section" data-testid="phone-task-section" data-group={group}>
        <h2 class:waiting={group === 'waiting'}>{$t.focus.home.groups[group]}</h2>
        {#each list as task (phoneTaskKey(task))}
          {@const item = task.item}
          <button type="button" class="row" class:asks={group === 'waiting'} onclick={() => onOpen(task.desktopID, item.session_id)} data-testid="phone-task" data-session={item.session_id} data-group={group} data-desktop={task.desktopName}>
            <span class="title" data-content>{item.title || item.goal}</span>
            <span class="facts">
              <span class="badge badge-default">{stageLabel({ template: item.template, stages: [{ id: item.current, label: item.current_label }] }, item.current, $t.focus)}</span>
              {#if item.critical}<span class="badge badge-warning">{$t.focus.critical.label}</span>{:else if item.goal_mode}<span class="badge badge-accent">{$t.focus.screen.goal}</span>{/if}
              {#if item.pr}<span class="mono small">{$t.focus.home.pr(item.pr.number)}</span>{/if}
              {#if task.approvals > 0}<span class="mono small asks-text">{$t.focus.home.approvals(task.approvals)}</span>{/if}
              {#if manyDesks}<span class="small">{task.desktopName}</span>{/if}
            </span>
          </button>
        {/each}
      </div>
    {/each}

    {#if earlier > 0}
      <button type="button" class="btn btn-ghost btn-sm more" onclick={() => (withEarlier = !withEarlier)} data-testid="phone-tasks-earlier">
        {withEarlier ? $t.focus.home.hideEarlier : $t.focus.home.showEarlier(earlier)}
      </button>
    {/if}

    {#if missing.length > 0}
      <p class="missing" data-testid="phone-tasks-missing">{$t.mobileApp.tasks.notShown(missing.join(', '))}</p>
    {/if}
  {/if}
</section>

<style>
  .tasks,
  .section,
  .critical {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .tasks {
    gap: var(--space-3);
  }
  h1 {
    margin: 0;
    font-size: var(--text-xl);
    font-family: var(--font-display);
  }
  h2 {
    margin: var(--space-2) 0 0;
    font-size: var(--text-xs);
    font-weight: 600;
    color: var(--text-tertiary);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  h2.waiting {
    color: var(--warning);
  }
  .row {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: var(--space-1);
    min-height: 56px;
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background: var(--surface);
    color: var(--text-primary);
    font: inherit;
    text-align: left;
  }
  .row.asks {
    border-color: var(--warning);
  }
  .title {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }
  .small,
  .desk {
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }
  .asks-text {
    color: var(--warning);
  }
  .more {
    align-self: flex-start;
  }
  .empty,
  .missing {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--text-secondary);
    line-height: 1.5;
  }
</style>
