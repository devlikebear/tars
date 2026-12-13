package focuspipeline

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPlanHoldHoldsUntilReleased(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	p := New("s1", "goal", now)
	if p.PlanHeld() {
		t.Fatal("a pipeline without a hold is held")
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "plan_hold") {
		t.Fatalf("a pipeline without a hold writes one: %s", raw)
	}

	p = HoldPlan(p, "manual", now)
	if !p.PlanHeld() || p.PlanHold.Restore != "manual" || !p.PlanHold.At.Equal(now) {
		t.Fatalf("hold = %+v", p.PlanHold)
	}
	released, ok := ReleasePlanHold(p, now.Add(time.Minute))
	if !ok || released.PlanHeld() || released.PlanHold.ReleasedAt == nil || !released.PlanHold.ReleasedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("released = %+v ok=%v", released.PlanHold, ok)
	}
	if p.PlanHold.ReleasedAt != nil {
		t.Fatal("ReleasePlanHold changed its argument")
	}
	if _, ok := ReleasePlanHold(released, now); ok {
		t.Fatal("a released hold was released again")
	}
	if _, ok := ReleasePlanHold(New("s2", "g", now), now); ok {
		t.Fatal("a pipeline without a hold was released")
	}
}

// A released hold comes back when the approved plan is taken back: the task
// is before an approved plan again. A task that was never held is not.
func TestReholdPlanOnlyHoldsWhatWasHeld(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	if _, ok := ReholdPlan(New("s1", "g", now), "auto", now); ok {
		t.Fatal("a pipeline that was never held was held")
	}
	held := HoldPlan(New("s2", "g", now), "manual", now)
	if _, ok := ReholdPlan(held, "auto", now); ok {
		t.Fatal("a standing hold was held again")
	}
	released, _ := ReleasePlanHold(held, now.Add(time.Minute))
	again, ok := ReholdPlan(released, "auto", now.Add(2*time.Minute))
	if !ok || !again.PlanHeld() || again.PlanHold.Restore != "auto" || !again.PlanHold.At.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("rehold = %+v ok=%v", again.PlanHold, ok)
	}
	if released.PlanHeld() {
		t.Fatal("ReholdPlan changed its argument")
	}
}
