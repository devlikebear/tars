package focuspipeline

import (
	"fmt"
	"strings"
)

// Block formats the agent must follow, quoted verbatim in the guidance.
const (
	planFormat     = `<focus-plan>{"goal":"…","tasks":[{"title":"…","done":"…"}],"stages":["plan","build","review","pr","pr_review","merge"],"verify":["make test"],"limits":{"build":3,"review":2,"pr":3,"release":3}}</focus-plan>`
	reportFormat   = `<focus-report>{"summary":"…","decisions":[{"id":"d1","question":"…","options":["…","…"]}],"risks":["…"]}</focus-report>`
	findingsFormat = `<focus-findings>[{"id":"f1","severity":"high|medium|low","file":"…","line":42,"title":"…","scenario":"…"}]</focus-findings>`
	// planE2EFields are the plan block's end-to-end fields, shown only to a
	// pipeline that opted in to end-to-end goals (Pipeline.E2E).
	planE2EFields = `"e2e":["@App do the thing in plain language"],"e2e_setup":["build and launch the changed app from this folder"],"e2e_teardown":["stop it"],`
	prFormat      = `<focus-pr>{"title":"…","body":"…"}</focus-pr>`
	// buildReportFormat adds the build loop's tasks_done claim.
	buildReportFormat = `<focus-report>{"summary":"…","tasks_done":false,"decisions":[{"id":"d1","question":"…","options":["…","…"]}],"risks":["…"]}</focus-report>`
	buildTasksDone    = `Set "tasks_done" to true only when every approved task is complete. ` +
		"After your reply the server runs the verification commands: a failure starts the next turn with its output, " +
		"and the build ends when tasks_done is true and every command passes."
)

// languageGuidance keeps what the developer reads in the developer's
// language: the guidance itself and the server's own turn messages are
// English, and without it a Korean request got an English plan.
const languageGuidance = "Language: write your reply and every human-readable value in the blocks (goal, task titles and " +
	"done criteria, summaries, decisions and their options, risks, finding titles and scenarios) in the language the " +
	"developer writes in — the language of the Goal above and of their messages in this conversation, not the " +
	"language of these instructions. Keep code, commands, file paths, identifiers and stage ids as they are, and " +
	"write a pull request title and body in the language the repository's commits and pull requests use."

// stagePlanInstructions is the generic plan stage's instructions, reused as
// the base of the dev template's plan stage (template.go), which adds how
// wide the verification must be.
const stagePlanInstructions = "Do not edit files. Read the code you need, then propose a plan: small tasks in order, " +
	"each with what \"done\" means; which stages apply (a small fix may skip review or pr_review); " +
	"the verification commands that prove the work (shell commands, judged by their exit code — a check of the " +
	"running app or its screens goes here too, as a script: a Playwright spec, or curl against the build); loop limits. " +
	"The developer approves or edits the plan before any change is made."

// e2ePlanInstructions are added to the plan stage of a pipeline that opted
// in to end-to-end goals (Pipeline.E2E). They are off by default: a goal
// is driven by a model on the developer's own desktop, costs a model call
// per step, and can only read what the accessibility tree exposes.
const e2ePlanInstructions = "This pipeline also runs end-to-end goals after the verification commands: list any in \"e2e\" as " +
	"plain-language goals for TARS's own computer_use, not shell commands. Every goal must start with \"@AppName \" naming the " +
	"app whose window it drives — a goal without one is not run, because it would act on whatever window happens to be in front. " +
	"computer_use reads the window's accessibility tree: a goal can check text and controls, never what an image or a video " +
	"shows, and should check one thing. " + e2eBrowserInstructions + e2eSetupInstructions

// e2eBrowserInstructions describe the @Browser goal, which runs in the
// developer's Aside browser instead of computer_use (tarsserver's
// focus_e2e_browser.go).
const e2eBrowserInstructions = "For a web app, a goal may instead be \"@Browser <URL> <goal>\": it runs in the developer's browser, " +
	"where the checker sees the rendered page (images and layout included). The URL must be the app this work started in e2e_setup " +
	"— localhost, 127.0.0.1, *.localhost or *.test; any other address is not run, because that browser is signed in to the " +
	"developer's real accounts. "

// e2eSetupInstructions say what computer_use does not do by itself: it
// drives what is on screen, which without a setup is whatever copy of the
// app was installed or started before the change.
const e2eSetupInstructions = "computer_use only drives what is already on screen — it never builds or launches anything — " +
	"so when an end-to-end goal checks this work's changes, also list in \"e2e_setup\" the shell commands that build the working folder " +
	"and bring that build to the screen (start a long-running server in the background with its output redirected, on a port " +
	"of its own, wait until it answers, then open its window), and in \"e2e_teardown\" the commands that stop it; the server runs " +
	"them in the working folder before and after the goals every time, and each goal must name what e2e_setup opened — " +
	"never an installed or already running copy of the app, which does not have the changes."

// stageInstructions are the specific instructions of each stage.
var stageInstructions = map[StageID]string{
	StagePlan: stagePlanInstructions,
	StageBuild: "Implement the approved tasks in order, keeping changes focused. " +
		"Run the verification commands yourself before you finish. " +
		"If you need a decision from the developer, ask it as a decision in the report instead of guessing.",
	StageReview: "Review the changes made for this goal. Report findings; do not edit files in this turn. " +
		"Each finding needs a concrete failure scenario (inputs or state → wrong output or crash).",
	StagePR: "Draft the pull request title and body for the approved work. " +
		"Do not open, push or merge anything until the developer approves the PR gate.",
	// Passed into by hand (gh could not run on the server): the agent reads
	// CI itself. Facts from the server's probe otherwise.
	StagePRReview: "Check the pull request's CI results (`gh pr checks`) and review comments. " +
		"Report each failure or comment that needs a change as a finding; do not edit files in this turn.",
	StageMerge: "Summarize what will be merged and anything left open. " +
		"Do not merge until the developer approves the merge gate.",
}

// prWaitInstructions replace a PR stage's instructions while the pipeline
// waits on a write turn the developer approved (pr.go): the turn carries
// out that write; the server's gh probe, not the reply, decides what
// happens next.
var prWaitInstructions = map[string]string{
	PRWaitOpen: "The developer approved the PR gate. Push the branch and open the pull request with `gh pr create` " +
		"using exactly the approved title and body. Do not merge. Report the PR's URL.",
	PRWaitFix: "Fix the accepted pull request findings listed in the message, run the verification commands yourself, " +
		"commit, and push the branch so CI runs again. Do not merge.",
	PRWaitMerge: "The developer approved the merge gate. Merge the pull request with `gh pr merge --squash` and report the result.",
}

// pushPRInWrongStageWarning tells the plan and build stages not to push or
// open a pull request themselves: that is the pr stage's own write turn,
// after the developer approves the PR draft gate (G3). A plan whose last
// task pushed and ran `gh pr create` opened the PR before the pipeline
// ever reached that gate (tars dogfooding fix #3) — the pr stage then
// found the PR already open and had nothing left to draft or approve.
// Shown only to a pipeline whose template has a pr stage at all; a
// template without one (writing, research) never mentions pull requests.
const pushPRInWrongStageWarning = " Push the branch and open the pull request only in the pr stage, after the developer " +
	"approves the PR draft gate — never as a plan or build task; a task that does this skips the developer's PR review."

func stageInstruction(p Pipeline) string {
	if text, ok := prWaitInstructions[p.PRWait]; ok {
		return text
	}
	stage, _ := p.Stage(p.Current)
	text := stage.Instructions
	if text == "" {
		text = stageInstructions[stage.KindOf()]
	}
	if p.E2E && stage.KindOf() == StagePlan {
		if p.DelegatedE2E() {
			text += " " + delegatedPlanInstructions
		} else {
			text += " " + e2ePlanInstructions
		}
	}
	if stage.KindOf() == StagePlan {
		text += p.browserCheckPlanInstructions()
		text += p.pinnedPlanInstructions()
		text += p.blueprintStageInstructions()
		text += p.visualPlanStageInstructions()
	}
	if stage.KindOf() == StageBuild {
		text += p.browserCheckBuildNote()
	}
	if (stage.KindOf() == StagePlan || stage.KindOf() == StageBuild) && p.hasStageKind(StagePR) {
		text += pushPRInWrongStageWarning
	}
	return text
}

// QuestionGuidance is the guidance of a turn that is the developer's
// question at gate: the gate's guidance even when the gate was decided
// before the turn started, so a question asked at G3 or G4 is never told
// to carry out the write step the approval started. With no question gate
// it is the stage's Guidance.
func QuestionGuidance(p Pipeline, gate string) string {
	if !questionGates[gate] || p.OpenGate == gate {
		return Guidance(p)
	}
	q := p.clone()
	q.OpenGate = gate
	if gate == GatePR || gate == GateMerge {
		q.PRWait = ""
	}
	return Guidance(q)
}

// stoppedGuidance is what a chat turn in a stopped pipeline's session
// carries instead of a stage's instructions. Without it the turn went out
// bare, and a "let's resume" typed there had the agent build the whole plan
// on its own — no stages, no verification, no gates (2026-11-16).
const stoppedGuidance = "Focus mode — this session's pipeline is stopped. No stage is running and nothing in this turn moves the pipeline. " +
	"Do not pick up its plan or continue its work on your own. If the developer wants to continue in focus mode, tell them to press Resume on the pipeline screen; otherwise do what they ask."

// Guidance is the hidden instruction appended to a focus turn's user
// message: the current stage, its instructions, the plan's done criteria and
// verification commands, and the exact block the reply must end with. A
// stopped pipeline gets a short note that it is stopped (stoppedGuidance);
// it is empty when the pipeline is complete or waits at a blocked gate.
func Guidance(p Pipeline) string {
	if p.Stopped() {
		return stoppedGuidance
	}
	if !p.Active() {
		return ""
	}
	stage, _ := p.Stage(p.Current)
	var b strings.Builder
	fmt.Fprintf(&b, "Focus mode — current stage: %s", stage.ID)
	if stage.Limit > 0 {
		fmt.Fprintf(&b, " (iteration %d of %d)", stage.Iteration, stage.Limit)
	}
	b.WriteString(".\n")
	if goal := strings.TrimSpace(p.Goal); goal != "" {
		fmt.Fprintf(&b, "Goal: %s\n", goal)
	}
	instructions, blocks := stageInstruction(p), p.requiredBlocks(stage.KindOf())
	if stage.KindOf() == StageReview {
		instructions, blocks = reviewGuidance(p)
	}
	if p.PRWait != "" {
		// The write turn reports; a new draft or findings would be noise.
		blocks = p.requiredBlocks(StageMerge)
	}
	b.WriteString(instructions)
	b.WriteString("\n")
	b.WriteString(languageGuidance)
	b.WriteString("\n")
	if p.GoalActive() && !questionGates[p.OpenGate] {
		b.WriteString(goalGuidance)
		b.WriteString("\n")
	}
	if p.Plan != nil && stage.ID != StagePlan {
		p.writePlan(&b, stage)
		b.WriteString("\n")
		b.WriteString(p.planEditGuidance())
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(blocks)
	return strings.TrimRight(b.String(), "\n")
}

// writePlan lists the approved tasks and commands. A work stage of a
// template with several lists only its own tasks.
func (p Pipeline) writePlan(b *strings.Builder, stage Stage) {
	plan := *p.Plan
	tasks := plan.Tasks
	ofThisStage := stage.KindOf() == StageBuild && p.workStages() > 1
	if ofThisStage {
		tasks = p.stageTasks(stage.ID)
	}
	if len(tasks) > 0 {
		if ofThisStage {
			b.WriteString("\nApproved tasks of this stage and their done criteria:\n")
		} else {
			b.WriteString("\nApproved tasks and their done criteria:\n")
		}
	}
	for i, task := range tasks {
		fmt.Fprintf(b, "%d. %s — done when: %s\n", i+1, task.Title, orDash(task.Done))
	}
	if len(plan.Verify) > 0 {
		b.WriteString("Verification commands:\n")
		for _, cmd := range plan.Verify {
			fmt.Fprintf(b, "- %s\n", cmd)
		}
	}
	writeChecks(b, plan.Checks)
	if p.E2E && len(plan.E2E) > 0 {
		writeCommands(b, "End-to-end setup (shell, run by the server in this folder before the goals):\n", plan.E2ESetup)
		b.WriteString("End-to-end goals (run by the server after verification: a @Browser goal in the developer's browser, " +
			"an @App goal through computer_use):\n")
		for _, cmd := range plan.E2E {
			fmt.Fprintf(b, "- %s\n", cmd)
		}
		writeCommands(b, "End-to-end teardown (shell):\n", plan.E2ETeardown)
		if len(plan.E2ESetup) == 0 {
			b.WriteString(e2eNoSetupNote)
		}
		if p.DelegatedE2E() {
			b.WriteString(delegatedChecksNote)
		} else {
			b.WriteString(e2eChecksNote)
		}
	}
}

// e2eNoSetupNote warns that goals without a setup see only what is already
// on screen.
const e2eNoSetupNote = "No end-to-end setup is listed: the goals run against whatever is on screen, which is an installed or " +
	"already running copy unless something launched this folder's build. A goal failing because the screen shows a copy " +
	"without the changes is not a defect in the code — say so under risks; the developer changes the plan.\n"

// e2eChecksNote tells the build and review turns that end-to-end goals are
// the server's checks, not their tasks. Shown the goals as part of the plan,
// agents in dogfooding (2026-11-15) treated a goal they judged wrong as an
// open question: they asked the same decision every turn instead of
// finishing, so the verification that runs the goal was never reached, and
// one copied the page into the folder the setup served to make an edited
// goal pass.
const e2eChecksNote = "The end-to-end goals are checks the server runs after you finish, not tasks for you and not questions " +
	"to ask: do the approved tasks and report. Never change the setup's served folder, copy or link files into it, or change " +
	"anything else only to make a goal pass. If a goal looks wrong or cannot pass, say so once under risks and finish — " +
	"do not ask a decision about it: a failing goal reaches the developer as its own failure card.\n"

func writeCommands(b *strings.Builder, title string, commands []string) {
	if len(commands) == 0 {
		return
	}
	b.WriteString(title)
	for _, cmd := range commands {
		fmt.Fprintf(b, "- %s\n", cmd)
	}
}

// blockTail closes every block request.
const blockTail = "Put the block at the very end of your reply, outside any code fence, with valid JSON between the tags. " +
	"If you include the block more than once, only the last one counts."

// planBlockFormat is the plan block of the pipeline's template: its stage
// ids, a limit for each loop, and, with several work stages, the stage a
// task belongs to.
func (p Pipeline) planBlockFormat() string {
	format := p.planBlockBase()
	if p.Blueprint {
		format = strings.Replace(format, `"limits":`, blueprintPlanFields+`"limits":`, 1)
	}
	if fields := p.visualPlanFields(); fields != "" {
		format = strings.Replace(format, `"limits":`, fields+`"limits":`, 1)
	}
	if !p.E2E {
		return format
	}
	if p.DelegatedE2E() {
		return strings.Replace(format, `"limits":`, delegatedPlanE2EFields+`"limits":`, 1)
	}
	return strings.Replace(format, `"limits":`, planE2EFields+`"limits":`, 1)
}

func (p Pipeline) planBlockBase() string {
	if p.Template == "" {
		return planFormat
	}
	ids := make([]string, 0, len(p.Stages))
	var limits []string
	work := ""
	for _, s := range p.Stages {
		ids = append(ids, fmt.Sprintf("%q", s.ID))
		switch kind := s.KindOf(); kind {
		case StageBuild, StageReview, StagePR:
			limits = append(limits, fmt.Sprintf("%q:%d", s.ID, DefaultLimits[kind]))
			if kind == StageBuild && work == "" {
				work = string(s.ID)
			}
		}
	}
	task := `{"title":"…","done":"…"}`
	if p.workStages() > 1 {
		task = fmt.Sprintf(`{"title":"…","done":"…","stage":%q}`, work)
	}
	return fmt.Sprintf(`<focus-plan>{"goal":"…","tasks":[%s],"stages":[%s],"verify":[],"limits":{%s}}</focus-plan>`,
		task, strings.Join(ids, ","), strings.Join(limits, ","))
}

// requiredBlocks is the block request of a stage kind.
func (p Pipeline) requiredBlocks(kind StageID) string {
	const tail = blockTail
	switch kind {
	case StagePlan:
		if p.Blueprint && !p.planQuestionsAsked() {
			return p.blueprintPlanBlockRequest()
		}
		return "End your reply with exactly one plan block in this format:\n" + p.planBlockFormat() + "\n" + tail
	case StageReview, StagePRReview:
		return "End your reply with a findings block (an empty array when there are none) and a report block:\n" +
			findingsFormat + "\n" + reportFormat + "\n" + tail
	case StagePR:
		return "End your reply with a PR draft block and a report block:\n" + prFormat + "\n" + reportFormat + "\n" + tail
	case StageBuild:
		return "End your reply with exactly one report block in this format (decisions and risks may be empty):\n" +
			buildReportFormat + "\n" + buildTasksDone + "\n" + tail
	default:
		return reportBlock()
	}
}

// reportBlock asks for the plain report block.
func reportBlock() string {
	return "End your reply with exactly one report block in this format (decisions and risks may be empty):\n" +
		reportFormat + "\n" + blockTail
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// delegatedPlanE2EFields are the plan block's end-to-end fields on a
// pipeline whose checks go to a checker (e2e_delegated.go).
const delegatedPlanE2EFields = `"e2e":["@Browser http://127.0.0.1:5199/ what a person would check on that page"],"e2e_setup":["build this folder and start it on 127.0.0.1:5199 in the background"],"e2e_teardown":["stop it"],`

// delegatedPlanInstructions replace e2ePlanInstructions on a pipeline whose
// end-to-end goals go to a checker: a browser agent in a private window,
// which sees the rendered page.
const delegatedPlanInstructions = "This pipeline also runs end-to-end checks in the review stage, after the verification commands " +
	"pass: list in \"e2e\" what a person would check on screen, each as \"@Browser <URL> <goal>\". A browser agent opens the URL in a " +
	"private window, uses the app and answers pass or fail; it sees the rendered page, images and layout included. The URL must be " +
	"the app this work starts in e2e_setup — localhost, 127.0.0.1, *.localhost or *.test; any other address is not run. Give each " +
	"goal one thing to check, in words a tester would follow. A failed check comes back as a finding with what the agent saw. " +
	"Keep the review stage when you list checks: they run there. " + delegatedSetupInstructions

// delegatedSetupInstructions: the checker opens a URL, it never builds or
// starts the app.
const delegatedSetupInstructions = "The checker only opens the URL — it never builds or starts anything — so also list in " +
	"\"e2e_setup\" the shell commands that build the working folder and start it on that address (a long-running server in the " +
	"background with its output redirected, on a port of its own, waiting until it answers), and in \"e2e_teardown\" the " +
	"commands that stop it; the server runs them in the working folder before and after the checks every time."

// delegatedChecksNote is e2eChecksNote for checks that go to a checker.
const delegatedChecksNote = "The end-to-end checks are run by the server after you finish, not tasks for you and not questions " +
	"to ask: do the approved tasks and report. Never change the setup's served folder, copy or link files into it, or change " +
	"anything else only to make a check pass. A failed check comes back as a finding with what the checker saw; fix the app, " +
	"not the check.\n"
