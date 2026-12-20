package webhooks

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestDraftDeliveryIsPerSubscription(t *testing.T) {
	sub := model.Subscription{
		ID:               "notify",
		Destination:      "wh_notify",
		Enabled:          true,
		Events:           model.WebhookEvents,
		IncludeDraftRuns: true,
	}
	published := sub
	published.ID = "published"
	published.IncludeDraftRuns = false
	disabled := sub
	disabled.ID = "disabled"
	disabled.Enabled = false
	in := model.RunInput{
		IsTest:     true,
		Source:     "draft_test",
		Definition: model.Definition{Webhooks: []model.Subscription{published, sub, disabled}},
	}
	for _, kind := range model.WebhookEvents {
		jobs := (Event{Input: in, Kind: kind}).Jobs()
		require.Len(t, jobs, 1, kind)
		require.Equal(t, "notify", jobs[0].Subscription)
		var body struct {
			Execution struct {
				Test bool `json:"is_test"`
			} `json:"execution"`
		}
		require.NoError(t, json.Unmarshal(jobs[0].Body, &body))
		require.True(t, body.Execution.Test)
	}
	require.Equal(t, []model.Subscription{published, sub, disabled}, in.Definition.Webhooks)
	in.Source = "consumer_draft"
	require.Len(t, Subscriptions(in), 1)
	in.Definition.Version = 1
	in.Source = "child_test"
	require.Empty(t, Subscriptions(in))
	in.Source = "child"
	in.Definition.Webhooks = nil
	in.InheritedHooks = []model.Subscription{published, sub}
	require.Equal(t, []model.Subscription{sub}, Subscriptions(in))
	in.IsTest = false
	require.Len(t, (Event{Input: in, Kind: "run.completed"}).Jobs(), 2)
}

func TestDraftCustomWebhookMarker(t *testing.T) {
	sub := model.Subscription{
		ID:               "custom",
		Destination:      "wh_test",
		Enabled:          true,
		IncludeDraftRuns: true,
		Events:           []string{"run.completed"},
		Payload:          model.HookPayload{Mode: "custom", Body: Fields{"test": "${run.is_test}"}},
	}
	require.NoError(t, model.ValidateHooks([]model.Subscription{sub}, nil))
	e := Event{
		Kind: "run.completed",
		Input: model.RunInput{
			IsTest:     true,
			Definition: model.Definition{Webhooks: []model.Subscription{sub}},
		},
	}
	jobs := e.Jobs()
	require.Len(t, jobs, 1)
	require.JSONEq(t, `{"test":true}`, string(jobs[0].Body))
}
