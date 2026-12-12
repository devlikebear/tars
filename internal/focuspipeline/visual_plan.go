package focuspipeline

import "strings"

// The visual plan: a pipeline whose creator asked for one has its plan
// carry a picture the person reads at the plan gate — rough sketches of
// the screens the work changes (wireframe), or a Mermaid diagram of how
// the work fits together (diagram).
//
// Nothing here is a new way to move between stages. The picture is only
// shown: no transition reads it, and the checks stay the plan's verify
// commands. A pipeline that did not ask keeps neither field (fitPlan drops
// them), so it is what it was.

// Visual plan kinds (Pipeline.VisualPlan).
const (
	VisualPlanWireframe = "wireframe"
	VisualPlanDiagram   = "diagram"
)

// maxPlanDiagram bounds a plan's diagram source, in bytes. A longer one is
// dropped, not cut: half a diagram does not parse.
const maxPlanDiagram = 4000

// CleanVisualPlan is the visual plan kind a create request named: "" for
// none, and false for a value that is neither kind.
func CleanVisualPlan(value string) (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case "", VisualPlanWireframe, VisualPlanDiagram:
		return v, true
	default:
		return "", false
	}
}

// cleanDiagram is a plan's diagram as kept: trimmed, without the code
// fence a model may wrap it in, and empty when it is too long or still
// holds a fence (the console shows it inside one).
func cleanDiagram(source string) string {
	source = strings.TrimSpace(source)
	if rest, ok := strings.CutPrefix(source, "```"); ok {
		rest = strings.TrimPrefix(rest, "mermaid")
		source = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "```"))
	}
	if source == "" || len(source) > maxPlanDiagram || strings.Contains(source, "```") {
		return ""
	}
	return source
}

// fitVisualPlan keeps a plan's picture only in a pipeline that asked for
// one: screens for a wireframe (a blueprint keeps its own), a diagram for
// either kind — a wireframe of work that changes no screen is a diagram.
func (p Pipeline) fitVisualPlan(plan Plan) Plan {
	if !p.Blueprint && p.VisualPlan != VisualPlanWireframe {
		plan.Screens = nil
	}
	if p.VisualPlan == "" {
		plan.Diagram = ""
	}
	return plan
}

// The plan block's visual plan fields, shown only to a pipeline that asked
// for one.
const (
	visualPlanScreensField = `"screens":[{"name":"…","line":"…","parts":[{"kind":"heading","text":"…"},{"kind":"field","text":"…"},{"kind":"button","text":"…"}]}],`
	visualPlanDiagramField = `"diagram":"flowchart TD\n  A[…] --> B[…]",`
)

// visualPlanFields are the fields a pipeline's plan block gains for its
// visual plan; "" without one.
func (p Pipeline) visualPlanFields() string {
	fields := ""
	if p.VisualPlan == VisualPlanWireframe && !p.Blueprint {
		fields += visualPlanScreensField
	}
	if p.VisualPlan != "" {
		fields += visualPlanDiagramField
	}
	return fields
}

const visualPlanLead = " The person asked to see this plan as a picture before approving it."

const visualPlanDiagramInstructions = "\"diagram\" — one Mermaid diagram (a flowchart, a sequence diagram or a state " +
	"diagram, whichever shows this work best) of how the work fits together: its parts or steps, how they connect, and what " +
	"changes. Keep it to about fifteen nodes with short labels. Write valid Mermaid source as one JSON string with \\n for line " +
	"breaks and no code fence."

const visualPlanTail = " The picture is only shown to the person: it changes no check, and the tasks and \"verify\" stay " +
	"the plan."

// visualPlanStageInstructions is the visual plan paragraph of the plan
// stage's instructions; "" for a pipeline that did not ask for one.
func (p Pipeline) visualPlanStageInstructions() string {
	switch p.VisualPlan {
	case VisualPlanWireframe:
		screens := " When the work adds or changes a screen someone uses, fill \"screens\": each screen that changes — its name, " +
			"one line about what changes on it, and its parts top to bottom as they will be after the work, each part one of " +
			`"heading", "text", "field", "button", "list", "image", "link"` + " with only the words it shows on the screen, as a short label (what changes belongs in the screen's one line, " +
			"not in a part's words) — and leave \"diagram\" empty."
		if p.Blueprint {
			screens = " \"screens\" is that picture."
		}
		return visualPlanLead + screens + " When the work changes no screen, leave \"screens\" empty and fill " +
			visualPlanDiagramInstructions + visualPlanTail
	case VisualPlanDiagram:
		return visualPlanLead + " Fill " + visualPlanDiagramInstructions + visualPlanTail
	default:
		return ""
	}
}
