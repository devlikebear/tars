<script lang="ts">
  // One card of the deck (ADR §7) and its actions: a gate (G1 plan; the
  // blocked gate retry / instruct / stop; later gates approve / request
  // changes / stop), a decision (option buttons or a
  // free answer), a finding (fix / dismiss / ask, with its diff excerpt),
  // and the informational cards —
  // verification failure, report, change, notice — which are acknowledged.
  import { t } from '../../i18n'
  import type {
    FocusBlocked,
    FocusCard,
    FocusChangeTurnPayload,
    FocusDecision,
    FocusFinding,
    FocusGateAction,
    FocusPipeline,
    FocusPlan,
    FocusPRDraft,
    FocusReport,
  } from '../../lib/types'
  import { botName } from '../../lib/focusBots'
  import { decider } from '../../lib/focusCritical'
  import { isGoalDismissed } from '../../lib/focusDecided'
  import { e2ePassedNotice, e2eScriptNotice, engineSwitchNotice, excerptLines, execTierNotice, findingReviewBadges, harnessNotice, inFolderNotice, promotionNotice, reportCardText, secondOpinionNotice, stageKindOf, stageLabel } from '../../lib/focus'
  import { mergeSummary, prDraftOf } from '../../lib/focusPR'
  import FocusChangeCard from './FocusChangeCard.svelte'
  import FocusMergeSummary from './FocusMergeSummary.svelte'
  import FocusPlanGate from './FocusPlanGate.svelte'
  import FocusPRGate from './FocusPRGate.svelte'

  interface Props {
    card: FocusCard
    // The pipeline's open gate ('' when none).
    openGate: string
    busy: boolean
    onGate: (gate: string, action: FocusGateAction, note?: string, edits?: FocusPlan, pr?: FocusPRDraft) => void
    // A bot pipeline's blocked gate for a bot whose conversation is gone:
    // retry in a fresh conversation, once the person confirms.
    onFresh?: () => void
    onDecide: (card: FocusCard, decision: string) => void
    // Opens the card's Q&A drawer; absent hides a finding's Ask.
    onAsk?: () => void
    // The card's pipeline: a template's stages and their names.
    pipeline?: FocusPipeline | null
    // Takes the card's decision back (note: a question's own answer);
    // absent (a phone) hides it. Whether it can be is the server's word
    // (pipeline.reopen).
    onReopen?: (card: FocusCard, note?: string) => void
    // Sends a note about the card with the next turn; absent hides it.
    onNote?: (card: FocusCard, note: string) => void
  }

  let { card, openGate, busy, onGate, onDecide, onAsk, onFresh, pipeline = null, onReopen, onNote }: Props = $props()

  // Taking back and noting (focus-first 1b): the server says per card
  // whether it can be taken back now ("") or why not.
  let reopenReason = $derived(pipeline?.reopen?.[card.id])
  let reversedWho = $derived(card.reversed_by ? decider({ ...card, decided_by: card.reversed_by }, $t.focus.card.decider) : '')
  let writing = $state<'' | 'note' | 'answer'>('')
  let cardNote = $state('')

  function takeBack() {
    if (!onReopen) return
    if (card.kind === 'decision') {
      writing = 'answer'
      return
    }
    if (card.kind === 'gate' && !confirm($t.focus.card.reopenPlanConfirm)) return
    onReopen(card)
  }

  function sendWritten() {
    const text = cardNote.trim()
    if (!text) return
    if (writing === 'answer') onReopen?.(card, text)
    else onNote?.(card, text)
    cardNote = ''
    writing = ''
  }

  function freshConversation(bot: string) {
    const name = pipeline ? botName(pipeline, bot) : bot
    if (onFresh && confirm($t.focus.bots.freshConfirm(name))) onFresh()
  }

  // A template's review stage ("revise", "check") blocks like review.
  let isReview = $derived(stageKindOf(pipeline?.stages, card.stage) === 'review')

  let answer = $state('')
  let asking = $state(false)
  let note = $state('')

  let decided = $derived(card.state === 'decided')
  // Who decided it: goal mode, the developer at the desk, or on the phone.
  let who = $derived(decider(card, $t.focus.card.decider))
  let isBlocked = $derived(card.kind === 'gate' && isBlockedPayload(card.payload))
  // The PR gates (P4): G3's editable draft and G4's merge summary.
  let prDraft = $derived(isBlocked ? null : prDraftOf(card))
  let merge = $derived(isBlocked ? null : mergeSummary(card))
  // A plain report's heading and body, split so the summary never shows twice (#1109).
  // The second opinion review's notices, in the console's language.
  let soNotice = $derived(secondOpinionNotice(card, $t.focus.notice))
  // A harness proposal's notices (tars#1291), titled the same way.
  let hNotice = $derived(harnessNotice(card, $t.focus.notice))
  // A verify promotion's notices (tars#1292), titled the same way.
  let pNotice = $derived(promotionNotice(card, $t.focus.notice))
  let etNotice = $derived(execTierNotice(card, $t.focus.notice))
  // The engine switch (focus-first phase 4).
  let esNotice = $derived(engineSwitchNotice(card, $t.focus.notice))
  // Passing end-to-end goals (each goal and the checker's last lines).
  let e2eNotice = $derived(e2ePassedNotice(card, $t.focus.notice))
  let e2eScript = $derived(e2eScriptNotice(card, $t.focus.notice))
  // A goal-mode task told to work in its folder, with a pull request ahead.
  let ifNotice = $derived(inFolderNotice(card, $t.focus.notice))
  let reportText = $derived(
    card.kind === 'report' && !isDraft(card.payload)
      ? reportCardText(card.title, (card.payload as FocusReport | undefined)?.summary)
      : null,
  )
  let title = $derived(
    card.kind === 'gate' && card.stage === 'plan'
      ? $t.focus.gate.planTitle
      : prDraft
        ? $t.focus.pr.draftTitle
        : merge
          ? $t.focus.pr.mergeTitle
          : isBlocked
        ? blockedTitle(card.payload as FocusBlocked)
        : card.kind === 'change'
          ? $t.focus.change.turnTitle(card.turn)
          : reportText
            ? (reportText.heading ?? $t.focus.report.label)
            : soNotice
              ? soNotice.title
              : hNotice
                ? hNotice.title
                : pNotice
                  ? pNotice.title
                  : etNotice
                    ? etNotice.title
                    : esNotice
                      ? esNotice.title
                    : e2eNotice
                      ? e2eNotice.title
                      : e2eScript
                        ? e2eScript.title
                        : ifNotice
                          ? ifNotice.title
                          : card.title,
  )
  // The heading's hover text: the whole summary when the heading is the label.
  let hoverTitle = $derived(reportText && reportText.heading === null ? reportText.body : title)
  // The open gate's card is the newest undecided gate card.
  let gateOpen = $derived(card.kind === 'gate' && !decided && !!openGate)
  let isPRDraft = $derived(card.kind === 'report' && isDraft(card.payload))

  function isDraft(payload: unknown): payload is FocusPRDraft {
    return !!payload && typeof payload === 'object' && 'body' in payload && !('summary' in payload)
  }

  function isBlockedPayload(payload: unknown): payload is FocusBlocked {
    return !!payload && typeof payload === 'object' && typeof (payload as FocusBlocked).reason === 'string'
  }

  function blockedTitle(b: FocusBlocked): string {
    if (b.reason === 'interrupted') return $t.focus.gate.interruptedTitle
    if (b.reason === 'turn_failed') return $t.focus.gate.turnFailedTitle
    if (b.reason === 'pr_missing' || b.reason === 'pr_closed' || b.reason === 'not_merged' || b.reason === 'pr_fix_limit') return $t.focus.gate.prBlockedTitle
    if (pipeline?.template) return $t.focus.gate.stageBlockedTitle(stageLabel(pipeline, card.stage, $t.focus))
    return isReview ? $t.focus.gate.reviewBlockedTitle : $t.focus.gate.blockedTitle
  }

  function blockedReason(b: FocusBlocked): string {
    switch (b.reason) {
      case 'interrupted':
        if (b.second_opinion) return $t.focus.gate.blockedReason.interruptedSecondOpinion
        return b.verify ? $t.focus.gate.blockedReason.interruptedVerify : $t.focus.gate.blockedReason.interrupted
      case 'turn_failed':
        return $t.focus.gate.blockedReason.turn_failed
      case 'limit':
        return isReview ? $t.focus.gate.blockedReason.reviewLimit(b.iteration, b.limit) : $t.focus.gate.blockedReason.limit(b.iteration, b.limit)
      case 'repeated':
        return $t.focus.gate.blockedReason.repeated
      case 'no_progress':
        return $t.focus.gate.blockedReason.no_progress
      case 'checker_incomplete':
        return $t.focus.gate.blockedReason.checker_incomplete
      case 'pr_missing':
      case 'pr_closed':
      case 'not_merged':
        return $t.focus.gate.blockedReason[b.reason]
      case 'pr_fix_limit':
        return b.developer_findings ? `${$t.focus.gate.blockedReason.pr_fix_limit} ${$t.focus.gate.blockedReason.developerFindings(b.developer_findings)}` : $t.focus.gate.blockedReason.pr_fix_limit
      default:
        return b.reason
    }
  }

  function asPlan(payload: unknown): FocusPlan | null {
    return payload && typeof payload === 'object' && Array.isArray((payload as FocusPlan).tasks) ? (payload as FocusPlan) : null
  }

  function errorsOf(payload: unknown): string[] {
    // "plan edited" lists what changed as `changes`.
    const p = payload as { errors?: unknown; changes?: unknown } | null
    const errors = p?.errors ?? p?.changes
    return Array.isArray(errors) ? errors.filter((e): e is string => typeof e === 'string') : []
  }

  // Facts of a verification failure (P2): command, exit code, excerpt, and
  // the build round it ended.
  function failureFacts(payload: unknown): { command: string; exit: string; excerpt: string; timedOut: boolean; round: number } {
    const p = (payload ?? {}) as Record<string, unknown>
    return {
      command: typeof p.command === 'string' ? p.command : '',
      exit: p.exit_code !== undefined ? String(p.exit_code) : '',
      excerpt: typeof p.excerpt === 'string' ? p.excerpt : typeof p.output === 'string' ? p.output : '',
      timedOut: p.timed_out === true,
      round: typeof p.iteration === 'number' ? p.iteration : 0,
    }
  }

  function sendAnswer() {
    const text = answer.trim()
    if (!text) return
    onDecide(card, text)
    answer = ''
  }

  function decisionLabel(decision: string | undefined): string {
    switch (decision) {
      case 'approve':
        return $t.focus.gate.approve
      case 'request_changes':
        return $t.focus.gate.requestChanges
      case 'stop':
        return $t.focus.gate.stop
      case 'retry':
        return $t.focus.gate.retry
      case 'instruct':
        return $t.focus.gate.instruct
      case 'skip_check':
        return $t.focus.gate.skipCheck
      case 'acknowledged':
        return $t.focus.card.acknowledged
      case 'fix':
        return $t.focus.finding.fix
      case 'dismiss':
        return $t.focus.finding.dismiss
      default:
        return decision ?? ''
    }
  }
</script>

<article class="focus-card kind-{card.kind}" class:decided data-testid="focus-card" data-kind={card.kind} data-card-id={card.id}>
  <header class="card-head">
    <span class="badge kind-badge">{$t.focus.kinds[card.kind] ?? card.kind}</span>
    <!-- Not the global .card-title (label caps): a card's title is a sentence. -->
    <h3 class="focus-card-title" title={hoverTitle} data-content>{title}</h3>
    <span class="card-meta">
      {#if card.turn > 0}<span class="mono">{$t.focus.card.turn(card.turn)}</span>{/if}
      <span class="badge {card.state === 'unseen' ? 'badge-accent' : 'badge-default'}">{$t.focus.states[card.state]}</span>
    </span>
  </header>

  <div class="card-body">
    {#if card.kind === 'gate'}
      {#if card.stage === 'plan'}
        <FocusPlanGate
          cardId={card.id}
          plan={asPlan(card.payload)}
          {pipeline}
          open={gateOpen && openGate === 'plan'}
          {busy}
          onApprove={(edits) => onGate('plan', 'approve', undefined, edits)}
          onRequestChanges={(text) => onGate('plan', 'request_changes', text)}
          onStop={() => onGate('plan', 'stop')}
        />
      {:else if isBlocked}
        {@const b = card.payload as FocusBlocked}
        <p class="prose" data-testid="focus-blocked-reason">{blockedReason(b)}</p>
        {#if b.bot_unavailable}
          <p class="prose" data-testid="focus-blocked-bot-unavailable">{$t.focus.bots.unavailable}</p>
        {/if}
        {#if b.bot_session_missing}
          <p class="prose" data-testid="focus-blocked-bot-missing">{$t.focus.bots.sessionMissing(pipeline ? botName(pipeline, b.bot_session_missing) : b.bot_session_missing)}</p>
        {/if}
        {#if b.attempt}
          <p class="muted" data-testid="focus-blocked-attempt">{$t.focus.bots.retryWarning}</p>
        {/if}
        {#if b.error}<pre class="mono" data-content>{b.error}</pre>{/if}
        {#if b.prompt}<p class="muted" data-content>{b.prompt}</p>{/if}
        {#if b.failure}
          {@const f = failureFacts(b.failure)}
          {#if f.command}<p class="mono" data-content>$ {f.command}{f.timedOut ? ` → ${$t.focus.failure.timedOut}` : f.exit ? ` → ${f.exit}` : ''}</p>{/if}
          {#if f.excerpt}<pre class="mono" data-content>{f.excerpt}</pre>{/if}
        {/if}
        {#if gateOpen && openGate === 'blocked'}
          {#if asking}
            {#if isReview}
              <p class="muted" data-testid="focus-blocked-instruct-review-hint">{$t.focus.gate.instructReviewHint}</p>
            {/if}
            <textarea rows="3" bind:value={note} placeholder={$t.focus.gate.instructPlaceholder} disabled={busy} data-testid="focus-blocked-note"></textarea>
            <div class="actions">
              <button type="button" class="btn btn-primary btn-sm" disabled={busy || !note.trim()} onclick={() => onGate('blocked', 'instruct', note.trim())} data-testid="focus-blocked-send">{$t.focus.gate.sendInstruct}</button>
              <button type="button" class="btn btn-ghost btn-sm" onclick={() => { asking = false }}>{$t.focus.gate.cancel}</button>
            </div>
          {:else}
            <div class="actions">
              <button type="button" class="btn btn-primary" disabled={busy} onclick={() => onGate('blocked', 'retry')} data-testid="focus-blocked-retry">{$t.focus.gate.retry}</button>
              <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => { asking = true }} data-testid="focus-blocked-instruct">{$t.focus.gate.instruct}</button>
              {#if b.reason === 'checker_incomplete'}
                <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => onGate('blocked', 'skip_check')} data-testid="focus-blocked-skip-check">{$t.focus.gate.skipCheck}</button>
              {/if}
              <button type="button" class="btn btn-danger" disabled={busy} onclick={() => onGate('blocked', 'stop')}>{$t.focus.gate.stop}</button>
            </div>
            {#if b.bot_session_missing && onFresh}
              {@const missing = b.bot_session_missing}
              <div class="actions">
                <button type="button" class="btn btn-secondary btn-sm" disabled={busy} onclick={() => freshConversation(missing)} data-testid="focus-blocked-fresh">{$t.focus.bots.freshConversation}</button>
              </div>
            {/if}
          {/if}
        {/if}
      {:else if prDraft}
        <FocusPRGate
          cardId={card.id}
          draft={prDraft}
          open={gateOpen && openGate === 'pr'}
          {busy}
          onApprove={(draft) => onGate('pr', 'approve', undefined, undefined, draft)}
          onRequestChanges={(text) => onGate('pr', 'request_changes', text)}
          onStop={() => onGate('pr', 'stop')}
        />
      {:else}
        {#if merge}<FocusMergeSummary summary={merge} />{/if}
        {#if gateOpen}
          {#if asking}
            <textarea rows="3" bind:value={note} placeholder={$t.focus.gate.notePlaceholder} disabled={busy}></textarea>
            <div class="actions">
              <button type="button" class="btn btn-secondary btn-sm" disabled={busy || !note.trim()} onclick={() => onGate(openGate, 'request_changes', note.trim())}>{$t.focus.gate.sendChanges}</button>
              <button type="button" class="btn btn-ghost btn-sm" onclick={() => { asking = false }}>{$t.focus.gate.cancel}</button>
            </div>
          {:else}
            <div class="actions">
              <button type="button" class="btn btn-primary" disabled={busy} onclick={() => onGate(openGate, 'approve')} data-testid="focus-gate-approve-generic">{merge ? $t.focus.pr.merge : $t.focus.gate.approve}</button>
              <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => { asking = true }}>{$t.focus.gate.requestChanges}</button>
              <button type="button" class="btn btn-danger" disabled={busy} onclick={() => onGate(openGate, 'stop')}>{$t.focus.gate.stop}</button>
            </div>
          {/if}
        {/if}
      {/if}
    {:else if card.kind === 'decision'}
      {@const d = card.payload as FocusDecision | undefined}
      <div class="options" role="group" aria-label={$t.focus.decision.answer}>
        {#each d?.options ?? [] as option, i (i)}
          <button
            type="button"
            class="btn option"
            class:btn-primary={decided && card.decision === option}
            class:btn-secondary={!(decided && card.decision === option)}
            disabled={busy || decided}
            data-testid="focus-decision-option"
            onclick={() => onDecide(card, option)}
          >
            {#if i < 9}<kbd class="mono">{i + 1}</kbd>{/if}
            <span data-content>{option}</span>
          </button>
        {/each}
      </div>
      {#if !decided}
        <div class="answer">
          <input type="text" bind:value={answer} placeholder={$t.focus.decision.answerPlaceholder} disabled={busy} aria-label={$t.focus.decision.answer} onkeydown={(e) => { if (e.key === 'Enter' && !e.isComposing) sendAnswer() }} />
          <button type="button" class="btn btn-secondary btn-sm" disabled={busy || !answer.trim()} onclick={sendAnswer}>{$t.focus.decision.send}</button>
        </div>
      {/if}
    {:else if card.kind === 'finding'}
      {@const f = card.payload as FocusFinding | undefined}
      <p class="finding-loc">
        {#if f?.severity}
          <span class="badge {f.severity === 'high' ? 'badge-error' : f.severity === 'medium' ? 'badge-warning' : 'badge-default'}" data-testid="focus-finding-severity">{$t.focus.finding.severity[f.severity] ?? f.severity}</span>
        {/if}
        {#if f?.file}<span class="mono" data-content data-testid="focus-finding-loc">{f.file}{f.line ? `:${f.line}` : ''}</span>{/if}
        {#if f?.source === 'developer'}<span class="badge badge-accent" data-testid="focus-finding-developer">{$t.focus.finding.fromDeveloper}</span>{/if}
        {#if f?.source === 'e2e'}<span class="badge badge-accent" data-testid="focus-finding-e2e">{$t.focus.finding.fromE2E}</span>{/if}
        {#if findingReviewBadges(f).secondOpinion}<span class="badge badge-accent" data-testid="focus-finding-second-opinion">{$t.focus.finding.fromSecondOpinion}</span>{/if}
        {#if findingReviewBadges(f).confirmed}<span class="badge badge-accent" data-testid="focus-finding-confirmed">{$t.focus.finding.confirmedBySecondOpinion}</span>{/if}
        {#if isGoalDismissed(card)}<span class="badge badge-warning" data-testid="focus-finding-goal-dismissed">{$t.focus.goalDismissed.label}</span>{/if}
      </p>
      {#if f?.scenario}
        <h4 class="label">{$t.focus.finding.scenario}</h4>
        <p class="prose" data-content>{f.scenario}</p>
      {/if}
      {#if f?.excerpt}
        <h4 class="label">{$t.focus.finding.diff}</h4>
        <pre class="mono excerpt" data-content data-testid="focus-finding-excerpt">{#each excerptLines(f.excerpt, f.line) as l, i (i)}<span class="ex-{l.kind}" class:ex-target={l.target}>{l.text}</span>{/each}</pre>
      {/if}
      {#if f?.key?.startsWith('comment:') && !f.trusted}
        <p class="muted" data-testid="focus-finding-untrusted">{$t.focus.pr.untrusted}</p>
      {/if}
      {#if !decided}
        <div class="actions">
          <button type="button" class="btn btn-primary btn-sm" disabled={busy} onclick={() => onDecide(card, 'fix')} data-testid="focus-finding-fix">{$t.focus.finding.fix}</button>
          <button type="button" class="btn btn-secondary btn-sm" disabled={busy} onclick={() => onDecide(card, 'dismiss')} data-testid="focus-finding-dismiss">{$t.focus.finding.dismiss}</button>
          {#if onAsk}
            <button type="button" class="btn btn-ghost btn-sm" onclick={onAsk} data-testid="focus-finding-ask">{$t.focus.finding.ask} <kbd class="mono">?</kbd></button>
          {/if}
        </div>
      {/if}
    {:else if card.kind === 'failure'}
      {@const f = failureFacts(card.payload)}
      {#if f.command}<p class="mono" data-content>$ {f.command}{f.timedOut ? ` → ${$t.focus.failure.timedOut}` : f.exit ? ` → ${f.exit}` : ''}</p>{/if}
      {#if f.round}<p class="muted">{$t.focus.failure.round(f.round)}</p>{/if}
      {#if f.excerpt}<pre class="mono" data-content data-testid="focus-failure-excerpt">{f.excerpt}</pre>{/if}
    {:else if card.kind === 'report' && isPRDraft}
      {@const pr = card.payload as FocusPRDraft}
      <h4 class="label">{$t.focus.report.prTitle}</h4>
      <p class="prose" data-content>{pr.title}</p>
      <h4 class="label">{$t.focus.report.prBody}</h4>
      <pre class="prose-pre" data-content>{pr.body}</pre>
    {:else if card.kind === 'report'}
      {@const r = card.payload as FocusReport | undefined}
      {#if reportText?.body}
        <p class="prose summary" data-content>{reportText.body}</p>
      {/if}
      {#if r?.risks?.length}
        <h4 class="label">{$t.focus.report.risks}</h4>
        <ul class="risks">
          {#each r.risks as risk, i (i)}<li data-content>{risk}</li>{/each}
        </ul>
      {/if}
      {#if r?.decisions?.length}
        <p class="muted">{$t.focus.report.decisions(r.decisions.length)}</p>
      {/if}
    {:else if card.kind === 'change'}
      <FocusChangeCard change={card.payload as FocusChangeTurnPayload} />
    {:else if card.kind === 'notice'}
      {@const errors = errorsOf(card.payload)}
      {#if soNotice}<p class="prose" data-testid="focus-second-opinion-notice">{soNotice.body}</p>{/if}
      {#if etNotice}<p class="prose" data-testid="focus-exec-tier-notice">{etNotice.body}</p>{/if}
      {#if esNotice}<p class="prose" data-testid="focus-engine-switch-notice">{esNotice.body}</p>{/if}
      {#if e2eNotice}
        <ul class="risks" data-testid="focus-e2e-passed">
          {#each e2eNotice.checks as check, i (i)}
            <li><span class="mono" data-content>{check.goal}</span>{#if check.summary}<pre class="mono" data-content>{check.summary}</pre>{/if}</li>
          {/each}
        </ul>
      {/if}
      {#if e2eScript}
        <ul class="risks" data-testid="focus-e2e-script">
          <li>
            <span class="mono" data-content>{e2eScript.goal}</span>
            {#if e2eScript.script}<pre class="mono" data-content data-testid="focus-e2e-script-file">{e2eScript.script}</pre>{/if}
            {#if e2eScript.command}<pre class="mono" data-content>{e2eScript.command}</pre>{/if}
            {#if e2eScript.reason}<p class="prose" data-testid="focus-e2e-script-reason">{e2eScript.reason}</p>{/if}
          </li>
        </ul>
      {/if}
      {#if ifNotice}
        <p class="prose" data-testid="focus-in-folder-notice">{ifNotice.body}</p>
      {/if}
      {#if hNotice}
        <p class="prose" data-testid="focus-harness-notice">{hNotice.body}</p>
        {#if hNotice.sessionId}<a class="btn btn-ghost btn-sm" href={`/console/focus/${encodeURIComponent(hNotice.sessionId)}`} data-testid="focus-harness-open">{$t.focus.notice.harnessOpen}</a>{/if}
      {/if}
      {#if pNotice}
        <p class="prose" data-testid="focus-promotion-notice">{pNotice.body}</p>
        {#if pNotice.sessionId}<a class="btn btn-ghost btn-sm" href={`/console/focus/${encodeURIComponent(pNotice.sessionId)}`} data-testid="focus-promotion-open">{$t.focus.notice.promotionOpen}</a>{/if}
      {/if}
      {#if errors.length}
        <h4 class="label">{$t.focus.notice.errors}</h4>
        <ul class="risks">
          {#each errors as error, i (i)}<li class="mono" data-content>{error}</li>{/each}
        </ul>
      {/if}
    {/if}

    {#if (card.kind === 'report' || card.kind === 'change' || card.kind === 'failure' || card.kind === 'notice') && !decided}
      <div class="actions">
        <button type="button" class="btn btn-secondary btn-sm" disabled={busy} data-testid="focus-acknowledge" onclick={() => onDecide(card, 'acknowledged')}>{$t.focus.card.acknowledge}</button>
      </div>
    {/if}

    {#if decided && card.decision && card.kind !== 'decision'}
      <p class="decided-line" data-testid="focus-decided-line" data-decided-by={card.decided_by ?? ''}>{who ? $t.focus.card.decidedBy(who, decisionLabel(card.decision)) : $t.focus.card.decided(decisionLabel(card.decision))}</p>
    {:else if decided && who}
      <p class="decided-line" data-testid="focus-decided-line" data-decided-by={card.decided_by ?? ''}>{who}</p>
    {/if}

    {#if card.reversed_at}
      <p class="decided-line" data-testid="focus-reversed-line">{$t.focus.card.reversed(reversedWho)}</p>
    {/if}
    {#if card.notes?.length}
      <ul class="card-notes" data-testid="focus-card-notes">
        {#each card.notes as n, i (i)}<li data-content>{n.note}</li>{/each}
      </ul>
    {/if}
    {#if decided && !card.reversed_at && (onReopen || onNote)}
      <div class="actions take-back">
        {#if onReopen && reopenReason === ''}
          <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={takeBack} data-testid="focus-reopen">{card.kind === 'decision' ? $t.focus.card.answerYourself : $t.focus.card.takeBack}</button>
        {:else if onReopen && reopenReason}
          <span class="reopen-reason" data-testid="focus-reopen-reason" data-reason={reopenReason}>{$t.focus.card.reopenReason[reopenReason] ?? ''}</span>
        {/if}
        {#if onNote}
          <button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={() => { writing = 'note' }} data-testid="focus-card-note">{$t.focus.card.addNote}</button>
        {/if}
      </div>
      {#if writing}
        <form class="card-note-form" onsubmit={(e) => { e.preventDefault(); sendWritten() }}>
          <textarea rows="2" bind:value={cardNote} placeholder={writing === 'answer' ? $t.focus.card.answerPlaceholder : $t.focus.card.notePlaceholder} data-testid="focus-card-note-input"></textarea>
          <div class="actions">
            <button type="submit" class="btn btn-secondary btn-sm" disabled={busy || !cardNote.trim()} data-testid="focus-card-note-send">{$t.focus.screen.send}</button>
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => { writing = ''; cardNote = '' }}>{$t.focus.card.cancelNote}</button>
          </div>
        </form>
      {/if}
    {/if}
  </div>
</article>

<style>
  .focus-card {
    min-width: 0;
    overflow-wrap: anywhere;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-5);
    background: var(--surface);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
  }

  .kind-gate:not(.decided),
  .kind-decision:not(.decided),
  .kind-finding:not(.decided) {
    border-color: rgba(var(--primary-rgb), 0.45);
  }

  .kind-failure:not(.decided),
  .kind-notice:not(.decided) {
    border-color: var(--warning);
  }

  .card-head {
    display: flex;
    align-items: baseline;
    gap: var(--space-2);
    flex-wrap: wrap;
  }

  .focus-card-title {
    flex: 1 1 0;
    min-width: 0;
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-primary);
  }

  .card-meta {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  .kind-badge {
    background: var(--surface-elevated);
    color: var(--text-secondary);
  }

  .card-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  h4 {
    margin: 0;
  }

  .prose {
    margin: 0;
    color: var(--text-primary);
    line-height: var(--leading-normal);
    white-space: pre-wrap;
  }

  .prose-pre,
  pre {
    margin: 0;
    padding: var(--space-2);
    background: var(--surface-inset);
    border-radius: var(--radius-sm);
    font-size: var(--text-sm);
    white-space: pre-wrap;
    max-height: 320px;
    overflow: auto;
  }

  .risks {
    margin: 0;
    padding-left: var(--space-5);
    color: var(--text-secondary);
  }

  .muted,
  .card-notes {
    margin: 0;
    padding-left: var(--space-4);
    color: var(--text-secondary);
    font-size: 0.875rem;
  }

  .take-back {
    align-items: center;
  }

  .reopen-reason {
    color: var(--text-tertiary);
    font-size: 0.8125rem;
  }

  .card-note-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .card-note-form textarea {
    width: 100%;
    box-sizing: border-box;
    resize: vertical;
    font: inherit;
    padding: var(--space-2);
    background: var(--surface-elevated);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
  }

  .decided-line {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  .options {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  /* `.btn` is one line (nowrap); an option is a sentence, so it wraps and
     never gets wider than the card. The number badge stays at the top left
     of the text. */
  .option {
    justify-content: flex-start;
    align-items: flex-start;
    gap: var(--space-2);
    max-width: 100%;
    min-width: 0;
    text-align: left;
    white-space: normal;
  }

  .option kbd {
    flex: 0 0 auto;
  }

  .option > span {
    flex: 1 1 auto;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  kbd {
    padding: 0 var(--space-1);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    font-size: var(--text-xs);
  }

  .answer {
    display: flex;
    gap: var(--space-2);
  }

  .answer input,
  textarea {
    flex: 1;
    min-width: 0;
    padding: var(--space-2);
    background: var(--surface-inset);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    color: var(--text-primary);
    font-size: var(--text-sm);
  }

  .answer input:focus,
  textarea:focus {
    outline: none;
    border-color: var(--primary);
  }

  .finding-loc {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin: 0;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  /* A label longer than the card's line wraps instead of running past it. */
  .actions :global(.btn) {
    max-width: 100%;
    white-space: normal;
  }

  /* A finding's diff excerpt: one line per span, the finding line marked. */
  .excerpt {
    white-space: pre;
    overflow-x: auto;
  }

  .excerpt span {
    display: block;
    min-width: max-content;
    padding: 0 var(--space-1);
  }

  .ex-hunk,
  .ex-meta {
    color: var(--text-tertiary);
  }

  .ex-add {
    color: var(--primary-text);
    background: rgba(var(--primary-rgb), 0.08);
  }

  .ex-del {
    color: var(--error);
    background: var(--error-muted);
  }

  .ex-target {
    box-shadow: inset 2px 0 0 var(--warning);
    font-weight: 600;
  }
</style>
