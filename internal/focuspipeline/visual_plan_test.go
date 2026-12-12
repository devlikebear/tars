package focuspipeline

import (
	"encoding/json"
	"strings"
	"testing"
)

const visualPlanBlock = `<focus-plan>{"goal":"A settings page","tasks":[{"title":"Add the page","done":"route renders"}],
"verify":["make test"],
"screens":[{"name":"Settings","line":"A new tier picker","parts":[{"kind":"heading","text":"Settings"},{"kind":"carousel","text":"dropped"},{"kind":"button","text":"Save"}]}],
"diagram":"flowchart TD\n  A[Page] --> B[API]"}</focus-plan>`

func plannedWith(t *testing.T, visual, block string) Pipeline {
	t.Helper()
	p := New("s1", "goal", t0)
	p.VisualPlan = visual
	p, _, err := Apply(p, Event{Kind: EventTurnCompleted, Turn: 1, Blocks: ParseBlocks(block)}, t0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCleanVisualPlan(t *testing.T) {
	for in, want := range map[string]string{"": "", " Wireframe ": VisualPlanWireframe, "diagram": VisualPlanDiagram} {
		if got, ok := CleanVisualPlan(in); !ok || got != want {
			t.Errorf("CleanVisualPlan(%q) = %q, %v", in, got, ok)
		}
	}
	if _, ok := CleanVisualPlan("mockup"); ok {
		t.Error("an unknown kind was accepted")
	}
}

func TestCleanDiagram(t *testing.T) {
	cases := map[string]string{
		"  flowchart TD\n A --> B ":               "flowchart TD\n A --> B",
		"```mermaid\nflowchart TD\n A --> B\n```": "flowchart TD\n A --> B",
		"```\nsequenceDiagram\n```":               "sequenceDiagram",
		"flowchart TD\n```\nA":                    "",
		strings.Repeat("a", maxPlanDiagram+1):     "",
		"   ":                                     "",
	}
	for in, want := range cases {
		if got := cleanDiagram(in); got != want {
			t.Errorf("cleanDiagram(%q) = %q, want %q", in, got, want)
		}
	}
}

// The picture is kept only in a pipeline that asked for it, and only the
// kind it asked for; a diagram stands in for a wireframe without screens.
func TestVisualPlanIsKeptOnlyWhenAsked(t *testing.T) {
	plain := plannedWith(t, "", visualPlanBlock)
	if plain.Plan.Screens != nil || plain.Plan.Diagram != "" {
		t.Fatalf("a plan that did not ask kept the picture: %+v", plain.Plan)
	}
	raw, _ := json.Marshal(plain)
	for _, key := range []string{`"screens"`, `"diagram"`, `"visual_plan"`} {
		if strings.Contains(string(raw), key) {
			t.Errorf("pipeline JSON has %s", key)
		}
	}

	wire := plannedWith(t, VisualPlanWireframe, visualPlanBlock)
	if len(wire.Plan.Screens) != 1 || len(wire.Plan.Screens[0].Parts) != 2 || wire.Plan.Diagram == "" {
		t.Fatalf("wireframe plan = %+v", wire.Plan)
	}
	if wire.Plan.Checks != nil || len(wire.Plan.Verify) != 1 {
		t.Fatalf("a wireframe changed the checks: %+v", wire.Plan)
	}

	diagram := plannedWith(t, VisualPlanDiagram, visualPlanBlock)
	if diagram.Plan.Screens != nil || diagram.Plan.Diagram != "flowchart TD\n  A[Page] --> B[API]" {
		t.Fatalf("diagram plan = %+v", diagram.Plan)
	}

	// Approving with the console's edits (the plan sent back) keeps it.
	edits := clonePlan(*wire.Plan)
	approved, _, err := Apply(wire, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove, Edits: &edits}, t0)
	if err != nil || len(approved.Plan.Screens) != 1 || approved.Plan.Diagram == "" {
		t.Fatalf("approved = %+v, %v", approved.Plan, err)
	}
}

func TestVisualPlanGuidance(t *testing.T) {
	plain := Guidance(New("s1", "goal", t0))
	if strings.Contains(plain, `"diagram"`) || strings.Contains(plain, `"screens"`) || strings.Contains(plain, "picture") {
		t.Fatalf("guidance without a visual plan mentions one:\n%s", plain)
	}

	p := New("s1", "goal", t0)
	p.VisualPlan = VisualPlanWireframe
	wire := Guidance(p)
	for _, want := range []string{visualPlanScreensField, visualPlanDiagramField, "changes no screen", "as a picture"} {
		if !strings.Contains(wire, want) {
			t.Errorf("wireframe guidance lacks %q", want)
		}
	}

	p.VisualPlan = VisualPlanDiagram
	diagram := Guidance(p)
	if !strings.Contains(diagram, visualPlanDiagramField) || strings.Contains(diagram, `"screens"`) || !strings.Contains(diagram, "Mermaid") {
		t.Fatalf("diagram guidance:\n%s", diagram)
	}

	// A blueprint already asks for screens: a wireframe adds only the diagram.
	web := webAppPipeline(t)
	web.VisualPlan = VisualPlanWireframe
	format := web.planBlockFormat()
	if strings.Count(format, `"screens"`) != 1 || !strings.Contains(format, visualPlanDiagramField) ||
		!strings.Contains(Guidance(web), `"screens" is that picture`) {
		t.Fatalf("blueprint wireframe format:\n%s", format)
	}
}
