package api

import (
	"github.com/itsneel/runloom/workflows/internal/model"
	"testing"
)

func TestReviewUsageDeduplicatesVersionsAndHandoffs(t *testing.T) {
	usage := reviewUsage{}
	step := model.Step{ReviewGroup: "claims", ReviewDeadline: &model.ReviewDeadline{EscalateTo: "lead"}}
	d := model.Definition{ID: "a", SignalHandlers: []model.SignalHandler{{Steps: []model.Step{{Branches: []model.Branch{{Steps: []model.Step{{Then: []model.Step{step}}}}}}}}}}
	usage.record(d)
	d.Version = 2
	usage.record(d)
	usage.record(model.Definition{ID: "b", Steps: []model.Step{{ReviewGroup: "claims"}}})
	if len(usage["claims"]) != 2 || len(usage["lead"]) != 1 || len(usage) != 2 {
		t.Fatalf("unexpected usage: %v", usage)
	}
}
