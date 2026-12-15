// Deterministic OpenAI-compatible LLM for console E2E runs.
//
// Answers POST /v1/chat/completions with "Echo: <last user message>", either
// as an SSE stream (chunked deltas, usage, [DONE]) or a single JSON body, so
// specs can assert exact assistant text without a real provider.
//
// A message containing [e2e:write3] makes it act like an agent that edits
// files: it calls write_file three times (base.txt changed in two places,
// two new files). It keeps no state, so once the tool results come back it
// answers "Wrote N files." Specs seed base.txt with lines "line 1" to
// "line 20" (see e2e/changes.spec.ts).
//
// A message containing [e2e:slow] gets a reply that streams for about 30
// seconds and stops when the turn is cancelled (the "Send now" specs).
//
// A message containing [e2e:narrate] makes it talk between its tool calls:
// it streams "Writing the note first." and then calls write_file once
// (notes.md), and once the result comes back answers "All written." — a
// turn that reads text, tool, text (see e2e/turn-order.spec.ts).

//
// Focus mode (docs/decisions/focus-mode.md) puts the goal in every turn's
// <focus-stage> guidance, so markers in the goal reach every turn:
// [e2e:focus-plan] answers a plan-stage turn with a <focus-plan> block, and
// [e2e:focus-report] answers any later stage with a <focus-report> block
// that asks one decision — unless the turn is that decision's answer
// ("question → option"), which gets a report without one that says every
// task is done (tasks_done), so the server's verification ends the build.
// [e2e:focus-loop] answers every build turn with a done report and no
// decision, for the server-driven build loop (P2). Review turns get no
// findings and a plain report, and a PR turn a draft without a question, so
// those pipelines rest in the pr stage.
// [e2e:focus-review] runs the review loop (P3): its plan adds an end-to-end
// goal (see computerUseDecision below), build reports done, the first review finds two issues in
// base.txt, the fix turn ("Fix these findings…") reports, and the next
// review round finds none. [e2e:focus-pr] answers the pr stage with a
// <focus-pr> draft and a report, and the turns a PR gate sends (open the PR,
// merge it) and the merge stage with a plain report; the server's gh probe
// then finds no PR (no GitHub remote), so the developer passes those stages
// by hand (P4). A Q&A question (console context, no stage) gets the generic
// console-context answer below.
// [e2e:focus-template-edit] answers POST /v1/focus/templates/draft (natural-
// language template editing, focus_template_edit.go) — see
// focusTemplateDraftReply below.
// [e2e:focus-second-opinion] answers the second opinion review
// (focus_second_opinion.go), which runs with no <focus-stage> but names the
// goal: one finding the [e2e:focus-review] round already has (same file and
// title) and one new one. [e2e:focus-second-opinion-noblock] answers it with
// prose and no block, and the server's request for the block gets the echo,
// so the review ends as "no block".

import { createServer } from 'node:http'

const WRITE3 = '[e2e:write3]'
const SLOW = '[e2e:slow]'
const NARRATE = '[e2e:narrate]'
const narrateText = 'Writing the note first.'
const narrateCalls = [{
  id: 'call_e2e_narrate',
  type: 'function',
  function: { name: 'write_file', arguments: JSON.stringify({ path: 'notes.md', content: '# Notes\n' }) },
}]

function numberedLines(edit = {}) {
  return Array.from({ length: 20 }, (_, i) => edit[i + 1] ?? `line ${i + 1}`).join('\n') + '\n'
}

const write3Calls = [
  { path: 'base.txt', content: numberedLines({ 2: 'line 2 edited', 19: 'line 19 edited' }) },
  { path: 'notes.md', content: '# Notes\n\nWritten by the E2E agent.\n' },
  { path: 'src/app.txt', content: 'app v1\n' },
].map((args, i) => ({
  id: `call_e2e_${i + 1}`,
  type: 'function',
  function: { name: 'write_file', arguments: JSON.stringify(args) },
}))

// Tool results that end the conversation so far, i.e. this call follows the
// tools the mock asked for.
function trailingToolResults(messages) {
  let count = 0
  for (let i = messages.length - 1; i >= 0 && messages[i]?.role === 'tool'; i--) count++
  return count
}

function offersTool(body, name) {
  return (body.tools ?? []).some((tool) => tool?.function?.name === name)
}

const port = Number(process.env.TARS_E2E_MOCK_LLM_PORT || 43291)

// The server closes the user turn with a <turn-context> block (recall and
// clock); the replies below read only what was typed before it.
function lastUserText(messages) {
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]
    if (m?.role !== 'user') continue
    let text = ''
    if (typeof m.content === 'string') text = m.content
    else if (Array.isArray(m.content)) text = m.content.filter((p) => p?.type === 'text').map((p) => p.text).join(' ')
    else continue
    return text.replace(/\n\n<turn-context>\n[\s\S]*\n<\/turn-context>$/, '')
  }
  return ''
}

const FOCUS_PLAN = '[e2e:focus-plan]'
// A question typed while the plan gate is open: a plain answer, no block.
const FOCUS_ASK = '[e2e:focus-ask]'
const FOCUS_REPORT = '[e2e:focus-report]'
const FOCUS_LOOP = '[e2e:focus-loop]'
const FOCUS_REVIEW = '[e2e:focus-review]'

function reviewReply(typed) {
  if (typed.startsWith('Fix these findings')) {
    return `Fixed the accepted finding.\n\n<focus-report>${JSON.stringify({ summary: 'Fixed the greeting line.', risks: [] })}</focus-report>`
  }
  const findings = typed.includes('Review the changes again')
    ? []
    : [
        { id: 'f1', severity: 'high', file: 'base.txt', line: 2, title: 'Greeting has no punctuation', scenario: 'greet() prints "hello" → the UI shows a bare word' },
        { id: 'f2', severity: 'low', file: 'base.txt', line: 1, title: 'File name is vague', scenario: 'a reader opens base.txt → cannot tell it holds the greeting' },
      ]
  const summary = findings.length ? `Found ${findings.length} issues.` : 'Reviewed the change again.'
  return `${summary}\n\n<focus-findings>${JSON.stringify(findings)}</focus-findings>\n<focus-report>${JSON.stringify({ summary, risks: [] })}</focus-report>`
}
const FOCUS_PR = '[e2e:focus-pr]'
const FOCUS_SECOND_OPINION = '[e2e:focus-second-opinion]'
const FOCUS_SECOND_OPINION_NOBLOCK = '[e2e:focus-second-opinion-noblock]'

function secondOpinionReply(text) {
  if (!text.includes('You are giving a second opinion on a change')) return null
  if (text.includes(FOCUS_SECOND_OPINION_NOBLOCK)) return 'The change looks fine to me.'
  if (!text.includes(FOCUS_SECOND_OPINION)) return null
  const findings = [
    { id: 's1', severity: 'high', file: 'base.txt', line: 2, title: 'greeting has no punctuation', scenario: 'greet() prints "hello" with no mark' },
    { id: 's2', severity: 'medium', file: 'base.txt', line: 15, title: 'Farewell line is missing', scenario: 'the script ends → nothing says goodbye' },
  ]
  return `A second look.\n\n<focus-findings>${JSON.stringify(findings)}</focus-findings>`
}
// [e2e:focus-template] plays any template (focusTemplates.spec.ts): the plan
// lists the stages the guidance's plan format names, and every later stage
// is answered by the block its guidance asks for — a done report for a work
// stage, findings (one high, one low, then none) for a review stage.
const FOCUS_TEMPLATE = '[e2e:focus-template]'
// [e2e:easy-ask] (with [e2e:focus-template] on a blueprint template): the
// first plan-stage turn asks the leader's questions instead of planning.
const EASY_ASK = '[e2e:easy-ask]'

// A blueprint (focuspipeline/blueprint.go) for a plan format that has one:
// plain-language checks whose commands pass in any project folder, a
// sketched screen, what is saved and what is left out.
const blueprint = {
  checks: [
    { label: 'The page opens', command: 'git status --short' },
    { label: 'Signing up shows your name in the list', command: 'test -d .' },
  ],
  screens: [
    {
      name: 'Sign-up',
      line: 'Where a member joins the club',
      parts: [
        { kind: 'heading', text: 'Join the book club' },
        { kind: 'field', text: 'Your name' },
        { kind: 'field', text: 'Your email' },
        { kind: 'button', text: 'Sign up' },
        { kind: 'list', text: 'Members' },
      ],
    },
  ],
  saved: ['The names and emails of members'],
  not_now: ['Sending emails to members'],
}

// [e2e:easy-check-fail] (easy-workspace.spec.ts): the blueprint also has a
// check that fails, printing its CHECK FAILED report, for its first twelve
// seconds and passes after, so the screen shows a failed check with what it
// expected and saw before the team finishes.
const EASY_CHECK_FAIL = '[e2e:easy-check-fail]'
const failingCheck = {
  label: 'The newest member is at the top of the list',
  command:
    'f=.e2e-check-first; [ -f "$f" ] || date +%s > "$f"; [ $(( $(date +%s) - $(cat "$f") )) -ge 12 ] && exit 0; ' +
    "printf 'CHECK FAILED\\nscreen: Members list\\nexpected: the newest member at the top\\nseen: the newest member at the bottom\\n'; exit 1",
}

// [e2e:easy-stuck] (easy-states.spec.ts): the blueprint also has a check
// that fails, with its CHECK FAILED report, until the project folder holds
// .e2e-unstuck — so goal mode spends its budget and the team is stuck. The
// person's "Try again" with [e2e:easy-unstick] in their words makes the
// next turn write that file (easyUnstickTool), and the check passes.
const EASY_STUCK = '[e2e:easy-stuck]'
const EASY_UNSTICK = '[e2e:easy-unstick]'
const stuckCheck = {
  label: 'The newest member is at the top of the list',
  command:
    "[ -f .e2e-unstuck ] && exit 0; printf 'CHECK FAILED\\nscreen: Members list\\nexpected: the newest member at the top\\nseen: the newest member at the bottom\\n'; exit 1",
}

const blueprintQuestions = [
  { id: 'q1', question: 'Who can see the member list?', options: ['Everyone', 'Only members'] },
  { id: 'q2', question: 'Ask for a phone number too?', options: ['Yes', 'No'] },
]

function templateReply(stage, typed, guidance, text) {
  const report = (summary, extra = {}) => `${summary}\n\n<focus-report>${JSON.stringify({ summary, risks: [], ...extra })}</focus-report>`
  if (stage === 'plan') {
    const hasBlueprint = guidance.includes('"checks":[')
    if (hasBlueprint && typed.includes(EASY_ASK) && guidance.includes('or exactly one plan block')) {
      return report('A couple of questions before the plan.', { decisions: blueprintQuestions })
    }
    const stages = JSON.parse(`[${guidance.match(/"stages":\[([^\]]*)\]/)?.[1] ?? '"plan"'}]`)
    const plan = { goal: 'Write a short story', tasks: [{ title: 'Write chapter one', done: 'chapter-1.md holds the scene' }], stages, verify: ['git status --short'] }
    if (hasBlueprint) Object.assign(plan, blueprint)
    if (hasBlueprint && text.includes(EASY_CHECK_FAIL)) plan.checks = [...blueprint.checks, failingCheck]
    if (hasBlueprint && text.includes(EASY_STUCK)) plan.checks = [...blueprint.checks, stuckCheck]
    return `Here is the outline.\n\n<focus-plan>${JSON.stringify(plan)}</focus-plan>`
  }
  if (typed.startsWith('Fix these findings')) return report('Revised the passages.')
  if (guidance.includes('"tasks_done"')) return report('Wrote the chapter.', { tasks_done: true })
  if (guidance.includes('<focus-findings>')) return reviewReply(typed)
  return report(`Ran the ${stage} step.`)
}

function focusReply(text) {
  const stage = text.match(/<focus-stage>[\s\S]*?current stage: ([a-z][a-z0-9_]*)/)?.[1]
  if (!stage) return null
  const typed = text.slice(0, text.indexOf('<focus-stage>'))
  if (typed.includes(FOCUS_ASK)) return 'The verification commands look right.'
  if (text.includes(FOCUS_TEMPLATE)) return templateReply(stage, typed, text.slice(text.indexOf('<focus-stage>')), text)
  if (stage === 'plan' && text.includes(FOCUS_PLAN)) {
    const plan = {
      goal: 'Add a greeting',
      tasks: [{ title: 'Add greet()', done: 'greet() returns a greeting' }, { title: 'Test greet()', done: 'make test passes' }],
      stages: ['plan', 'build', 'review', 'pr', 'pr_review', 'merge'],
      verify: ['make test'],
      e2e: text.includes(FOCUS_REVIEW) ? ['@E2EApp The greeting is shown'] : [],
      limits: { build: 3, review: 2, pr: 3 },
    }
    // A task that asked for a visual plan (focuspipeline/visual_plan.go):
    // the plan format then names the picture's fields.
    if (text.includes('"screens":[')) plan.screens = blueprint.screens
    if (text.includes('"diagram":"')) plan.diagram = 'flowchart TD\n  A[greet] --> B[Test greet]'
    return `Here is the plan.\n\n<focus-plan>${JSON.stringify(plan)}</focus-plan>`
  }
  if (stage === 'review' && text.includes(FOCUS_REVIEW)) return reviewReply(typed)
  if ((stage === 'pr' || stage === 'pr_review' || stage === 'merge') && text.includes(FOCUS_PR)) {
    if (stage === 'pr' && !typed.includes('PR gate approved')) {
      const draft = { title: 'feat: add a greeting', body: 'Adds greet() and its test.' }
      return `Drafted the PR.\n\n<focus-pr>${JSON.stringify(draft)}</focus-pr>\n<focus-report>${JSON.stringify({ summary: 'Drafted the pull request.', risks: [] })}</focus-report>`
    }
    return `Done.\n\n<focus-report>${JSON.stringify({ summary: `Ran the ${stage} step.`, risks: [] })}</focus-report>`
  }
  if (stage === 'pr' && (text.includes(FOCUS_REPORT) || text.includes(FOCUS_LOOP) || text.includes(FOCUS_REVIEW))) {
    const draft = { title: 'Add a greeting', body: 'Adds greet().' }
    return `Drafted the PR.\n\n<focus-pr>${JSON.stringify(draft)}</focus-pr>\n<focus-report>${JSON.stringify({ summary: 'Drafted the PR.', risks: [] })}</focus-report>`
  }
  if (stage === 'review' && (text.includes(FOCUS_REPORT) || text.includes(FOCUS_LOOP))) {
    return `Looked over the change.\n\n<focus-findings>[]</focus-findings>\n<focus-report>${JSON.stringify({ summary: 'Reviewed the change.', risks: [] })}</focus-report>`
  }
  if (stage === 'build' && (text.includes(FOCUS_LOOP) || text.includes(FOCUS_REVIEW))) {
    const fixing = text.startsWith('Verification failed')
    const report = { summary: fixing ? 'Fixed the failing test.' : 'Implemented greet().', tasks_done: true, risks: [] }
    return `${fixing ? 'Fixed it.' : 'Implemented it.'}\n\n<focus-report>${JSON.stringify(report)}</focus-report>`
  }
  if (stage !== 'plan' && text.includes(FOCUS_REPORT)) {
    const answered = typed.includes('→')
    const report = answered
      ? { summary: 'Applied the chosen greeting.', tasks_done: true, risks: [] }
      : {
          // Two lines: the card's heading is the first, its body only the second (#1109).
          summary: 'Implemented greet() and its test.\nThe test covers both punctuation marks.',
          decisions: [{ id: 'd1', question: 'Which greeting should greet() return?', options: ['Hello', 'Hi there'] }],
          risks: ['The greeting is not localized.'],
        }
    // A summary table with long code cells, as models write them.
    const table = answered ? '' : `\n\n| File | Change |\n|---|---|\n| \`${focusLongPath}\` | \`export const greet = (name: string, punctuation: string = '!') => \\\`Hello, \${name}\${punctuation}\\\`\` |`
    return `${answered ? 'Done.' : 'Implemented the greeting.'}${table}\n\n<focus-report>${JSON.stringify(report)}</focus-report>`
  }
  return null
}

// The build turn of a [e2e:focus-report] task first writes one file at a
// long nested path, so its tool card (and its change card) carry a long
// unbroken line, as real tool calls do; the report follows the result.
const focusLongPath = `src/${'deeply-nested-folder/'.repeat(12)}greet.ts`

function focusBuildTool(text) {
  const stage = text.match(/<focus-stage>[\s\S]*?current stage: ([a-z][a-z0-9_]*)/)?.[1]
  const typed = stage ? text.slice(0, text.indexOf('<focus-stage>')) : ''
  return stage === 'build' && text.includes(FOCUS_REPORT) && !typed.includes('→') && !typed.includes(FOCUS_ASK)
}

// [e2e:easy-write] (easy.spec.ts): the make stage of the webapp template
// first writes a file in the project folder, so the finished run saves a
// version of its own and the version list has something to go back to.
const EASY_WRITE = '[e2e:easy-write]'

function easyMakeTool(text) {
  const stage = text.match(/<focus-stage>[\s\S]*?current stage: ([a-z][a-z0-9_]*)/)?.[1]
  const typed = stage ? text.slice(0, text.indexOf('<focus-stage>')) : ''
  return stage === 'make' && text.includes(EASY_WRITE) && !typed.startsWith('Fix these findings')
}

function easyUnstickTool(text) {
  const at = text.indexOf('<focus-stage>')
  return at > 0 && text.slice(0, at).includes(EASY_UNSTICK)
}

// [e2e:easy-limit] (easy.spec.ts): the first make-stage turn that carries
// it is refused the way Claude Code words a spent session limit, after goal
// mode has taken over; every later one goes through, as once the limit has
// lifted.
const EASY_LIMIT = '[e2e:easy-limit]'
let easyLimitSpent = false

function easyLimitRefuses(text) {
  const stage = text.match(/<focus-stage>[\s\S]*?current stage: ([a-z][a-z0-9_]*)/)?.[1]
  if (easyLimitSpent || stage !== 'make' || !text.includes(EASY_LIMIT)) return false
  easyLimitSpent = true
  return true
}

// focus_template_edit.go's draft route sends no <focus-stage> wrapper, just
// the json payload {request, existing_ids, base?, previous_draft?} as the
// whole user message. [e2e:focus-template-edit] in the request text (see
// focusTemplates.spec.ts) switches on a second word in the same text to
// answer create, edit (add an illustration stage) or delete deterministically.
// A real model would also see base/previous_draft/existing_ids; this mock
// does not need them since each call names what it wants directly.
const FOCUS_TEMPLATE_EDIT = '[e2e:focus-template-edit]'

function focusTemplateDraftReply(text) {
  if (!text.includes(FOCUS_TEMPLATE_EDIT)) return null
  let payload
  try {
    payload = JSON.parse(text)
  } catch {
    return null
  }
  const request = String(payload?.request ?? '')
  if (!request.includes(FOCUS_TEMPLATE_EDIT)) return null
  if (request.includes('delete')) {
    return JSON.stringify({ action: 'delete', summary: 'Removed the template.' })
  }
  if (request.includes('illustration')) {
    return JSON.stringify({
      action: 'save',
      name: 'Lighthouse story',
      description: 'Outline, draft, illustrate, revise.',
      stages: [
        { id: 'plan', label: 'Outline' },
        { id: 'draft', kind: 'build', label: 'Draft', instructions: 'Write the chapters.' },
        { id: 'illustrate', kind: 'build', label: 'Illustrate', instructions: 'Describe one illustration per chapter.' },
        { id: 'revise', kind: 'review', label: 'Revise', instructions: 'Check continuity and tone.' },
      ],
      summary: 'Added an illustration stage before revise.',
    })
  }
  return JSON.stringify({
    action: 'save',
    id: 'lighthouse-story',
    name: 'Lighthouse story',
    description: 'Outline, draft, revise.',
    stages: [
      { id: 'plan', label: 'Outline' },
      { id: 'draft', kind: 'build', label: 'Draft', instructions: 'Write the chapters.' },
      { id: 'revise', kind: 'review', label: 'Revise', instructions: 'Check continuity and tone.' },
    ],
    summary: 'A three-stage story template: outline, draft, revise.',
  })
}

// The chat handler wraps the user's text in context blocks; keep only the
// part after the last blank line, which is what the user typed.
// A computer_use decision call (internal/computeruse/llm.go): the system
// prompt asks for one JSON action and the user message is {state, questions}.
// The goal counts as reached when the screen is the one e2e/fake-cua-driver.sh
// serves; any other screen gets prose, which the engine rejects, so a run that
// reached a real driver fails instead of passing.
function computerUseDecision(messages) {
  const system = messages.find((m) => m?.role === 'system')
  if (typeof system?.content !== 'string' || !system.content.startsWith('You select the next single GUI action')) return null
  let state = ''
  try { state = JSON.parse(lastUserText(messages)).state ?? '' } catch { /* not an observation */ }
  if (!state.includes('APP: E2EApp')) return 'mock-llm: this screen did not come from the e2e cua-driver stub'
  return JSON.stringify({ op: 'done', target: 'none', input_key: 'none', risky: false, done: true })
}

// The initiative text-signal backend (internal/initiative/llmsignals.go):
// a strict-JSON, tool-free call over {state, questions}. Always answers
// "nothing special" so a live-mode tick's decision depends only on the Go
// signals an e2e spec controls (the fake transcript it writes, the console
// connection), not on anything this mock would have to interpret from the
// rendered state text.
function initiativeTextSignalDecision(messages) {
  const system = messages.find((m) => m?.role === 'system')
  if (typeof system?.content !== 'string' || !system.content.startsWith("You answer three fixed yes/no questions")) return null
  return JSON.stringify({ quiet_requested: false, user_strained: false, special_day: false })
}

// The live-mode speak composer (internal/initiative/compose.go): a
// tool-free call that writes 1-3 lines for a greet/check_in (tars#1220).
// Fixed text so a spec can assert the companion bubble and the main
// session's assistant message carry exactly this. Not exported — this
// file starts listening the moment it loads (see server.listen below), so
// a spec imports nothing from it and keeps its own copy of the literal.
const INITIATIVE_SPEAK_TEXT = 'Welcome back! Hope the trip went well.'
function initiativeSpeakDecision(messages) {
  const system = messages.find((m) => m?.role === 'system')
  if (typeof system?.content !== 'string' || !system.content.startsWith('You are TARS, speaking first and unprompted')) return null
  return INITIATIVE_SPEAK_TEXT
}

// CASE's Bridge (case-companion phase 2): a question carrying this marker
// answers whether the server's <tars-status> turn context arrived, and ends
// with a card block — one card the server must keep (usage) and one it must
// drop (an id that is not in the snapshot).
const BRIDGE = '[e2e:bridge]'
function bridgeReply(messages, text) {
  if (!text.includes(BRIDGE)) return null
  const last = [...messages].reverse().find((m) => m?.role === 'user')
  const raw = typeof last?.content === 'string' ? last.content : JSON.stringify(last?.content ?? '')
  const status = /<tars-status>[\s\S]*TARS status at[\s\S]*<\/tars-status>/.test(raw) ? 'seen' : 'missing'
  return `Status ${status}. Nothing is stuck.\n<case-cards>[` +
    '{"kind":"usage","title":"Spend today","sub":"from the status","severity":"info"},' +
    '{"kind":"focus","id":"made-up","title":"Invented","severity":"block"}]</case-cards>'
}

// Template proposals (focus-first 3b): the server asks the focus_harness
// role to improve a template from one ended task's evidence. Only a
// template whose id starts with e2e-proposal gets an edit (the review
// stage's instructions, citing the evidence the e2e hook wrote); any other
// template gets none, so no spec sees a proposal it did not ask for.
function focusTemplateProposalReply(text) {
  if (!text.startsWith('You improve a TARS focus pipeline template')) return null
  if (!/Template "e2e-proposal[^"]*"/.test(text)) return JSON.stringify({ edits: [], summary: 'nothing to learn' })
  return JSON.stringify({
    edits: [{
      stage: 'review',
      field: 'instructions',
      text: 'Report findings only. Do not edit files in this turn.\nWhen a test spawns git, set core.autocrlf=false in its own repository.',
      evidence: ['E1'],
      why: 'windows-test failed on line endings.',
    }],
    summary: 'Add a line-ending rule to the review stage.',
  })
}

// A focus chat's "Make a task" (focus chat step 4): the server's draft turn
// starts with this lead. A chat where a person wrote [e2e:focus-chat-draft]
// gets a <focus-task-draft> block; any other chat a plain answer, so the
// server falls back to the person's last message.
const FOCUS_CHAT_DRAFT = '[e2e:focus-chat-draft]'
function focusChatDraftReply(messages, text) {
  if (!text.startsWith('Turn what this conversation has settled into one task for a focus pipeline.')) return null
  // Only what was typed counts: recall in <turn-context> can carry another
  // chat's marker.
  const asked = messages.some((m) => m?.role === 'user' && typeof m.content === 'string' && m.content.split('<turn-context>')[0].includes(FOCUS_CHAT_DRAFT))
  if (!asked) return 'I would start with the fingerprint.'
  return 'Here is the task.\n<focus-task-draft>{"goal":"Drop the counter from the pulse fingerprint","background":"Pulse warns twice because its fingerprint carries a count, so every tick looks new."}</focus-task-draft>'
}

function replyFor(body) {
  const decision = computerUseDecision(body.messages ?? [])
  if (decision) return decision
  const textSignal = initiativeTextSignalDecision(body.messages ?? [])
  if (textSignal) return textSignal
  const speak = initiativeSpeakDecision(body.messages ?? [])
  if (speak) return speak
  const text = lastUserText(body.messages ?? []).trim()
  const bridge = bridgeReply(body.messages ?? [], text)
  if (bridge) return bridge
  const chatDraft = focusChatDraftReply(body.messages ?? [], text)
  if (chatDraft) return chatDraft
  const templateDraft = focusTemplateDraftReply(text)
  if (templateDraft) return templateDraft
  const templateProposal = focusTemplateProposalReply(text)
  if (templateProposal) return templateProposal
  const secondOpinion = secondOpinionReply(text)
  if (secondOpinion) return secondOpinion
  const focus = focusReply(text)
  if (focus) return focus
  // Review notes (#969) ride after the message; answer the first comment so
  // a spec can see the note arrived.
  if (text.includes('<review-notes>')) {
    return `Rework: ${text.match(/^Comment: (.*)$/m)?.[1] ?? 'reverted changes noted'}`
  }
  // Console context (the companion handoff) rides after the message; name
  // its console area so a spec can see it arrived, and echo the words.
  const context = text.match(/\n\n<console-context>\n([\s\S]*)\n<\/console-context>$/)
  if (context) {
    const typed = text.slice(0, context.index).split(/\n\s*\n/).pop()?.trim() ?? ''
    const area = context[1].match(/^Current console area: (.*?)\.?$/m)?.[1] ?? 'unknown'
    return `Companion at ${area}: ${typed || 'ok'}`
  }
  const tail = text.split(/\n\s*\n/).pop()?.trim() ?? ''
  return `Echo: ${tail || 'ok'}`
}

const usage = { prompt_tokens: 12, completion_tokens: 5, total_tokens: 17 }

function chunk(model, delta, finishReason = null, extra = {}) {
  return `data: ${JSON.stringify({
    id: 'chatcmpl-e2e',
    object: 'chat.completion.chunk',
    created: 0,
    model,
    choices: [{ index: 0, delta, finish_reason: finishReason }],
    ...extra,
  })}\n\n`
}

// [e2e:slow]: a reply that takes about 30 seconds, a word every half second,
// so a spec (or the browser check) can type while a turn is still running.
// It stops writing as soon as the client goes away — a cancelled turn.
async function sendSlowReply(req, res, model, stream) {
  if (!stream) {
    res.writeHead(200, { 'content-type': 'application/json' })
    res.end(JSON.stringify({
      id: 'chatcmpl-e2e',
      object: 'chat.completion',
      created: 0,
      model,
      choices: [{ index: 0, message: { role: 'assistant', content: 'Slow reply done.' }, finish_reason: 'stop' }],
      usage,
    }))
    return
  }
  let gone = false
  res.on('close', () => { gone = true })
  res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache', connection: 'keep-alive' })
  res.write(chunk(model, { role: 'assistant', content: '' }))
  for (let i = 1; i <= 60 && !gone; i++) {
    res.write(chunk(model, { content: `slow-${i} ` }))
    await new Promise((r) => setTimeout(r, 500))
  }
  if (gone) return
  res.write(chunk(model, {}, 'stop'))
  res.write(`data: ${JSON.stringify({ id: 'chatcmpl-e2e', object: 'chat.completion.chunk', created: 0, model, choices: [], usage })}\n\n`)
  res.write('data: [DONE]\n\n')
  res.end()
}

async function handleCompletion(req, res) {
  let raw = ''
  for await (const part of req) raw += part
  let body = {}
  try { body = JSON.parse(raw || '{}') } catch { /* treat as empty */ }
  const model = body.model || 'e2e-model'
  const messages = body.messages ?? []
  if (process.env.TARS_E2E_MOCK_LLM_DEBUG) console.error(JSON.stringify(messages.slice(-1)))
  if (easyLimitRefuses(lastUserText(messages))) {
    res.writeHead(400, { 'content-type': 'application/json' })
    res.end(JSON.stringify({ error: { message: "You've hit your session limit · resets 2:40pm (Asia/Seoul)" } }))
    return
  }
  if (lastUserText(messages).includes(SLOW)) {
    await sendSlowReply(req, res, model, body.stream)
    return
  }
  const toolResults = trailingToolResults(messages)
  if (toolResults === 0 && lastUserText(messages).includes(WRITE3) && offersTool(body, 'write_file')) {
    sendToolCalls(res, model, body.stream, write3Calls)
    return
  }
  if (toolResults === 0 && focusBuildTool(lastUserText(messages)) && offersTool(body, 'write_file')) {
    sendToolCalls(res, model, body.stream, [{
      id: 'call_e2e_focus',
      type: 'function',
      function: { name: 'write_file', arguments: JSON.stringify({ path: focusLongPath, content: 'export const greet = () => "Hello"\n' }) },
    }])
    return
  }
  if (toolResults === 0 && easyMakeTool(lastUserText(messages)) && offersTool(body, 'write_file')) {
    // A different page every time, so every run's work is a new version.
    sendToolCalls(res, model, body.stream, [{
      id: 'call_e2e_easy',
      type: 'function',
      function: { name: 'write_file', arguments: JSON.stringify({ path: 'page.txt', content: `made at ${Date.now()}\n` }) },
    }])
    return
  }
  if (toolResults === 0 && easyUnstickTool(lastUserText(messages)) && offersTool(body, 'write_file')) {
    sendToolCalls(res, model, body.stream, [{
      id: 'call_e2e_unstick',
      type: 'function',
      function: { name: 'write_file', arguments: JSON.stringify({ path: '.e2e-unstuck', content: 'the person explained\n' }) },
    }])
    return
  }
  const narrate = lastUserText(messages).includes(NARRATE)
  if (toolResults === 0 && narrate && offersTool(body, 'write_file')) {
    sendToolCalls(res, model, body.stream, narrateCalls, narrateText)
    return
  }
  const focusAfterTool = toolResults > 0 ? focusReply(lastUserText(messages).trim()) : null
  const reply = toolResults > 0 ? (focusAfterTool ?? (narrate ? 'All written.' : `Wrote ${toolResults} files.`)) : replyFor(body)

  if (!body.stream) {
    res.writeHead(200, { 'content-type': 'application/json' })
    res.end(JSON.stringify({
      id: 'chatcmpl-e2e',
      object: 'chat.completion',
      created: 0,
      model,
      choices: [{ index: 0, message: { role: 'assistant', content: reply }, finish_reason: 'stop' }],
      usage,
    }))
    return
  }

  res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache', connection: 'keep-alive' })
  res.write(chunk(model, { role: 'assistant', content: '' }))
  // Several small deltas so the UI actually renders a stream.
  for (const piece of reply.match(/.{1,6}/gs) ?? [reply]) {
    res.write(chunk(model, { content: piece }))
    await new Promise((r) => setTimeout(r, 15))
  }
  res.write(chunk(model, {}, 'stop'))
  res.write(`data: ${JSON.stringify({ id: 'chatcmpl-e2e', object: 'chat.completion.chunk', created: 0, model, choices: [], usage })}\n\n`)
  res.write('data: [DONE]\n\n')
  res.end()
}

// text, when given, is said before the calls, as a model explains what it
// is about to do.
function sendToolCalls(res, model, stream, calls, text = null) {
  if (!stream) {
    res.writeHead(200, { 'content-type': 'application/json' })
    res.end(JSON.stringify({
      id: 'chatcmpl-e2e',
      object: 'chat.completion',
      created: 0,
      model,
      choices: [{ index: 0, message: { role: 'assistant', content: text, tool_calls: calls }, finish_reason: 'tool_calls' }],
      usage,
    }))
    return
  }
  res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache', connection: 'keep-alive' })
  res.write(chunk(model, { role: 'assistant', content: null }))
  if (text) res.write(chunk(model, { content: text }))
  calls.forEach((call, index) => {
    res.write(chunk(model, { tool_calls: [{ index, ...call }] }))
  })
  res.write(chunk(model, {}, 'tool_calls'))
  res.write(`data: ${JSON.stringify({ id: 'chatcmpl-e2e', object: 'chat.completion.chunk', created: 0, model, choices: [], usage })}\n\n`)
  res.write('data: [DONE]\n\n')
  res.end()
}

const server = createServer((req, res) => {
  const url = new URL(req.url ?? '/', 'http://localhost')
  if (req.method === 'GET' && url.pathname === '/health') {
    res.writeHead(200, { 'content-type': 'text/plain' })
    res.end('ok')
    return
  }
  if (req.method === 'GET' && url.pathname === '/v1/models') {
    res.writeHead(200, { 'content-type': 'application/json' })
    res.end(JSON.stringify({ object: 'list', data: [{ id: 'e2e-model', object: 'model' }] }))
    return
  }
  if (req.method === 'POST' && url.pathname === '/v1/chat/completions') {
    handleCompletion(req, res).catch((err) => {
      res.writeHead(500, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ error: { message: String(err) } }))
    })
    return
  }
  res.writeHead(404, { 'content-type': 'application/json' })
  res.end(JSON.stringify({ error: { message: `mock-llm: no route for ${req.method} ${url.pathname}` } }))
})

server.listen(port, '127.0.0.1', () => {
  console.log(`mock-llm listening on http://127.0.0.1:${port}`)
})
