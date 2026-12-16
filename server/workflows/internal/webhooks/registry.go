package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/recordset"
	"github.com/itsneel/runloom/workflows/internal/store"
	"strings"
)

type Options struct {
	EnabledByDefault                                                                                                          bool
	Enabled                                                                                                                   bool
	MaxDestinationsPerTeam, MaxSubscriptionsPerWorkflow, MaxPayloadBytes, MaxAttempts, MaxTimeoutSeconds, MaxDeliveryAgeHours int
	DefaultTimeoutSeconds, DefaultMaximumAttempts, InitialRetrySeconds, MaximumRetrySeconds, DefaultDeliveryAgeHours          int
	BackoffCoefficient                                                                                                        float64
	Required                                                                                                                  bool
	RotationGracePeriodHours, IntervalSeconds, DeliveryHistoryDays, PayloadDays                                               int
	TaskQueue                                                                                                                 string
	MaxConcurrentActivities, MaxConcurrentWorkflowTasks                                                                       int
}

func Settings() Options {
	o := Options{Enabled: true, EnabledByDefault: true, MaxDestinationsPerTeam: 512, MaxSubscriptionsPerWorkflow: 20, MaxPayloadBytes: 65536, MaxAttempts: 30, MaxTimeoutSeconds: 60, MaxDeliveryAgeHours: 72, DefaultTimeoutSeconds: 15, DefaultMaximumAttempts: 3, InitialRetrySeconds: 30, MaximumRetrySeconds: 7200, DefaultDeliveryAgeHours: 24, BackoffCoefficient: 2, RotationGracePeriodHours: 24, IntervalSeconds: 60, DeliveryHistoryDays: 30, PayloadDays: 7, TaskQueue: "runloom-webhook-delivery", MaxConcurrentActivities: 50, MaxConcurrentWorkflowTasks: 100}
	if raw := config.Value("RUNLOOM_WEBHOOK_OPTIONS"); raw != "" {
		if json.Unmarshal([]byte(raw), &o) != nil || o.IntervalSeconds < 1 || o.DefaultMaximumAttempts < 1 || o.MaxPayloadBytes < 1 || o.MaxPayloadBytes > 512*1024 || o.PayloadDays < 0 || o.DeliveryHistoryDays < 1 || o.RotationGracePeriodHours < 0 || o.MaxConcurrentActivities < 1 || o.MaxConcurrentWorkflowTasks < 1 || o.MaxAttempts > 30 || o.MaxAttempts < 1 || o.MaxDeliveryAgeHours < 1 || o.MaxTimeoutSeconds < 1 || o.TaskQueue == "" || o.InitialRetrySeconds < 1 || o.BackoffCoefficient < 1 || o.MaximumRetrySeconds < o.InitialRetrySeconds || o.DefaultTimeoutSeconds < 1 || o.DefaultDeliveryAgeHours < 1 {
			o.Enabled = false
		}
	}
	return o
}
func Targets(ctx context.Context, b store.HookStorage) (map[string]Target, int64, error) {
	rows, rev, err := b.HookRecords("targets").Read(ctx)
	out := map[string]Target{}
	if err != nil {
		return nil, 0, err
	}
	for id, r := range rows {
		var t Target
		if json.Unmarshal(r, &t) != nil || t.ID != id {
			return nil, 0, errors.New("invalid webhook destination")
		}
		out[id] = t
	}
	return out, rev, nil
}
func Save(ctx context.Context, b store.HookStorage, all map[string]Target, rev int64) error {
	records := recordset.Records{}
	for id, t := range all {
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		records[id] = raw
	}
	ok, err := b.HookRecords("targets").Swap(ctx, rev, records)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("destinations changed, refresh before saving")
	}
	return nil
}
func Resolve(d Destination, values map[string]any) (Message, error) {
	m := Message{Variable: definition.HTTPBaseVariable(d.URL), TokenVariable: definition.HTTPBaseVariable(d.Auth.TokenURL)}
	resolve := func(template string) (string, error) {
		val, err := definition.Resolve(template, map[string]any{"env": values})
		raw, ok := val.(string)
		if err != nil || !ok {
			return "", errors.New("missing webhook URL variable")
		}
		_, err = definition.HTTPOrigin(raw)
		return raw, err
	}
	var err error
	m.URL, err = resolve(d.URL)
	if err == nil && strings.HasPrefix(strings.ToLower(m.URL), "http://") && len(d.References()) != 0 {
		return Message{}, errors.New("webhook credentials require HTTPS")
	}
	if err == nil && d.Auth.Type == "oauth2" {
		m.TokenURL, err = resolve(d.Auth.TokenURL)
		if err == nil && !strings.HasPrefix(strings.ToLower(m.TokenURL), "https://") {
			return Message{}, errors.New("OAuth token URL requires HTTPS")
		}
	}
	return m, err
}
func (t Target) Uses(kind, name string) bool {
	if kind == "secret" {
		if t.Auth.Username == name {
			return true
		}
		for _, r := range t.References() {
			if r.Secret == name {
				return true
			}
		}
	}
	if kind == "variable" {
		ref := "${env." + name + "}"
		if strings.Contains(t.URL, ref) || strings.Contains(t.Auth.TokenURL, ref) {
			return true
		}
		for _, v := range t.Headers {
			if strings.Contains(v, ref) {
				return true
			}
		}
	}
	return false
}
func Uses(d model.Definition, id string) bool {
	for _, h := range d.Webhooks {
		if h.Destination == id {
			return true
		}
	}
	return false
}
