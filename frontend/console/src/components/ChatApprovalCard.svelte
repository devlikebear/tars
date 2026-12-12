<script lang="ts">
  // A tool call waiting on the user's decision, inline in the thread (#970).
  // Claude Code blocks the tool until the card is answered; the card settles
  // from the server's permission_resolved event, not from the click, so it
  // also closes when the turn ends without an answer.
  import { onMount } from 'svelte'
  import { t } from '../i18n'
  import { answerChatPermission } from '../lib/api'
  import {
    approvalPreview,
    decisionForKey,
    isPlanApproval,
    planText,
    type ChatApproval,
    type ChatApprovalDecision,
  } from '../lib/chatApproval'
  import MarkdownContent from './MarkdownContent.svelte'

  interface Props {
    approval: ChatApproval
    onChange: (next: ChatApproval) => void
    // A focus chat (docs/plans/focus-chat C1): its mode stays read-only or
    // asks-before-edits, so a plan card cannot move it to accept edits or
    // auto; it can only keep planning.
    noModeChange?: boolean
    // Where the answer goes; by default this console's own server. The phone
    // passes its desk's call (a bearer token), and never allow_always.
    answerWith?: (approval: ChatApproval, decision: ChatApprovalDecision, mode?: 'accept_edits' | 'auto') => Promise<unknown>
  }

  let { approval, onChange, noModeChange = false, answerWith }: Props = $props()

  let card: HTMLElement | undefined = $state()
  let preview = $derived(approvalPreview(approval))
  let pending = $derived(approval.state === 'pending')
  // In plan mode Claude Code asks to leave it with the plan (#970).
  let isPlan = $derived(isPlanApproval(approval))
  let plan = $derived(isPlan ? planText(approval) : '')

  // mode picks what an approved plan continues in; y on a plan card means
  // accept edits.
  async function answer(decision: ChatApprovalDecision, mode?: 'accept_edits' | 'auto') {
    if (approval.state !== 'pending') return
    if (isPlan && noModeChange && decision !== 'deny') return
    if (isPlan && decision === 'allow_once' && !mode) mode = 'accept_edits'
    onChange({ ...approval, state: 'sending', error: undefined })
    try {
      if (answerWith) await answerWith(approval, decision, mode)
      else await answerChatPermission(approval.requestId, approval.sessionId, decision, mode)
    } catch {
      onChange({ ...approval, state: 'pending', error: $t.chatApproval.sendFailed })
    }
  }

  // y / s / a / n answer the card while focus is inside it, which it takes when
  // it appears; typing in the composer never reaches it.
  function onKeydown(event: KeyboardEvent) {
    if (!card?.contains(document.activeElement)) return
    if (event.metaKey || event.ctrlKey || event.altKey) return
    const decision = decisionForKey(event.key, approval)
    if (!decision) return
    event.preventDefault()
    void answer(decision)
  }

  onMount(() => {
    if (approval.state === 'pending') card?.focus()
  })

  function settledText(): string {
    switch (approval.state) {
      case 'sending':
        return $t.chatApproval.state.sending
      case 'allowed':
        return $t.chatApproval.state.allowed
      case 'allowed_session':
        // A chat screen (focus chat, the phone) says "this chat".
        return noModeChange
          ? $t.chatApproval.state.allowedChat(approval.sessionRule ?? approval.toolName)
          : $t.chatApproval.state.allowedSession(approval.sessionRule ?? approval.toolName)
      case 'allowed_always':
        return $t.chatApproval.state.allowedAlways(approval.sessionRule ?? approval.toolName)
      case 'denied':
        return $t.chatApproval.state.denied
      case 'withdrawn':
        return $t.chatApproval.state.withdrawn
      case 'plan_approved':
        return $t.chatApproval.state.planApproved
      case 'plan_rejected':
        return $t.chatApproval.state.planRejected
    }
    return ''
  }
</script>

<svelte:window onkeydown={onKeydown} />

<section
  bind:this={card}
  class="approval"
  class:settled={!pending}
  aria-label={$t.chatApproval.label}
  tabindex="-1"
>
  <header class="approval-head">
    <span class="approval-title">{isPlan ? $t.chatApproval.plan.heading : (approval.title ?? $t.chatApproval.heading(approval.toolName))}</span>
    {#if approval.agentId}
      <span class="badge badge-info">{$t.chatApproval.subagent}</span>
    {/if}
  </header>

  {#if isPlan}
    {#if plan}
      <div class="approval-plan">
        <MarkdownContent text={plan} />
      </div>
    {/if}
  {:else if preview.text}
    <div class="approval-preview">
      <span class="approval-label">{$t.chatApproval.preview[preview.kind]}</span>
      <pre class="approval-code">{preview.text}</pre>
    </div>
  {/if}
  {#if approval.description && approval.description !== preview.text}
    <p class="approval-note">{approval.description}</p>
  {/if}
  {#if approval.reason}
    <p class="approval-note"><span class="approval-label">{$t.chatApproval.reason}</span> {approval.reason}</p>
  {/if}

  {#if pending && isPlan}
    <div class="approval-actions">
      {#if !noModeChange}
        <button type="button" class="btn btn-secondary btn-sm" title={$t.chatApproval.plan.approveEditsTitle} onclick={() => answer('allow_once', 'accept_edits')}>{$t.chatApproval.plan.approveEdits}</button>
        <button type="button" class="btn btn-ghost btn-sm" title={$t.chatApproval.plan.approveAutoTitle} onclick={() => answer('allow_once', 'auto')}>{$t.chatApproval.plan.approveAuto}</button>
      {/if}
      <button type="button" class="btn btn-ghost btn-sm" onclick={() => answer('deny')}>{$t.chatApproval.plan.keepPlanning}</button>
      {#if !noModeChange}<span class="approval-keys" aria-hidden="true">{$t.chatApproval.plan.keysHint}</span>{/if}
    </div>
    {#if approval.error}
      <p class="approval-error" role="alert">{approval.error}</p>
    {/if}
  {:else if pending}
    <div class="approval-actions">
      <button type="button" class="btn btn-secondary btn-sm" onclick={() => answer('allow_once')}>{$t.chatApproval.allowOnce}</button>
      {#if approval.sessionRule}
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => answer('allow_session')}>
          {noModeChange ? $t.chatApproval.allowChat(approval.sessionRule) : $t.chatApproval.allowSession(approval.sessionRule)}
        </button>
      {/if}
      {#if approval.sessionRule && approval.alwaysDir}
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          title={$t.chatApproval.alwaysTitle(approval.alwaysDir)}
          onclick={() => answer('allow_always')}
        >
          {$t.chatApproval.allowAlways(approval.sessionRule)}
        </button>
      {/if}
      <button type="button" class="btn btn-danger btn-sm" onclick={() => answer('deny')}>{$t.chatApproval.deny}</button>
      {#if !answerWith}<span class="approval-keys" aria-hidden="true">
        {approval.alwaysDir
          ? $t.chatApproval.keysHintAlways
          : approval.sessionRule
            ? $t.chatApproval.keysHint
            : $t.chatApproval.keysHintNoSession}
      </span>{/if}
    </div>
    {#if approval.error}
      <p class="approval-error" role="alert">{approval.error}</p>
    {/if}
  {:else}
    <p class="approval-outcome" data-state={approval.state}>{settledText()}</p>
  {/if}
</section>

<style>
  .approval {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--warning);
    border-radius: var(--radius-md);
    background: var(--warning-muted);
    font-size: var(--text-sm);
    min-width: 0;
    outline: none;
  }

  .approval:focus-visible {
    box-shadow: 0 0 0 2px var(--border-strong);
  }

  .approval.settled {
    border-color: var(--border-subtle);
    background: var(--surface);
  }

  .approval-plan {
    max-height: 360px;
    overflow-y: auto;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    background: var(--surface);
  }

  .approval-head {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
  }

  .approval-title {
    color: var(--text-primary);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .approval-label {
    color: var(--text-tertiary);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .approval-preview {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .approval-code {
    margin: 0;
    padding: var(--space-2);
    border-radius: var(--radius-sm);
    background: var(--surface-inset);
    color: var(--text-primary);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 240px;
    overflow: auto;
  }

  .approval-note {
    margin: 0;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .approval-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .approval-keys {
    margin-left: auto;
    color: var(--text-tertiary);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
  }

  .approval-error {
    margin: 0;
    color: var(--error);
    font-size: var(--text-xs);
  }

  .approval-outcome {
    margin: 0;
    color: var(--text-secondary);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
  }

  .approval-outcome[data-state='denied'] {
    color: var(--error);
  }

  .approval-outcome[data-state='allowed'],
  .approval-outcome[data-state='allowed_session'],
  .approval-outcome[data-state='allowed_always'] {
    color: var(--success);
  }
</style>
