package model

import "testing"

func TestWebhookSubscriptions(t *testing.T) {
	s := Subscription{ID: "notify", Destination: "wh_abc", Events: WebhookEvents}
	if len(WebhookEvents) != 19 || ValidateHooks([]Subscription{s}, nil) != nil {
		t.Fatal("catalogue")
	}
	if ValidateHooks([]Subscription{s, s}, nil) == nil {
		t.Fatal("duplicate")
	}
	s.Events = []string{"review.claimed"}
	if ValidateHooks([]Subscription{s}, nil) == nil {
		t.Fatal("unexpected event")
	}
	s.Events = []string{"run.started"}
	s.Payload = HookPayload{Mode: "custom", Body: map[string]any{"x": "${event.data.output}"}}
	if ValidateHooks([]Subscription{s}, nil) == nil {
		t.Fatal("no output on start")
	}
}
