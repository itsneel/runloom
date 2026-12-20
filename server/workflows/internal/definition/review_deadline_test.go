package definition

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestReviewDeadlineValidation(t *testing.T) {
	timeout := 100
	for _, tc := range []struct {
		name, group string
		policy      model.ReviewDeadline
		valid       bool
	}{
		{
			"reminder and handoff",
			"finance",
			model.ReviewDeadline{
				DueSeconds:          80,
				RemindBeforeSeconds: 10,
				RemindWho:           "claimant",
				EscalateTo:          "leads",
			},
			true,
		},
		{"no group", "", model.ReviewDeadline{DueSeconds: 10}, false},
		{
			"same group",
			"finance",
			model.ReviewDeadline{DueSeconds: 10, EscalateTo: "finance"},
			false,
		},
		{"hard timeout", "finance", model.ReviewDeadline{DueSeconds: 100}, false},
		{
			"reminder before opening",
			"finance",
			model.ReviewDeadline{DueSeconds: 30, RemindBeforeSeconds: 31},
			false,
		},
		{
			"invalid recipient",
			"finance",
			model.ReviewDeadline{DueSeconds: 60, RemindBeforeSeconds: 10, RemindWho: "someone"},
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := model.Definition{
				SchemaVersion: "1.0",
				ID:            "test",
				Version:       1,
				Name:          "Test",
				Steps: []model.Step{
					{
						ID:             "review",
						Type:           "approval",
						Prompt:         "Review?",
						ReviewGroup:    tc.group,
						TimeoutSeconds: &timeout,
						ReviewDeadline: &tc.policy,
					},
				},
			}
			_, err := Normalize(d)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "review_deadline")
			}
		})
	}
}
