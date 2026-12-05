package system

import "testing"

func TestPowerPlanAndFullscreenQueries(t *testing.T) {
	plan := ActivePowerPlan()
	t.Logf("active power plan = %q, fullscreen = %v", plan, IsFullscreenActive())
	switch plan {
	case "", PowerPlanSaver, PowerPlanBalanced, PowerPlanHigh:
	default:
		t.Fatalf("unexpected power plan %q", plan)
	}
	if err := SetPowerPlan("invalid-plan"); err == nil {
		t.Error("SetPowerPlan should reject unknown plan name")
	}
}
