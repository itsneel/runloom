package webhooks

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/vaultstore"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// DeliveryName is the registered Temporal workflow name for webhook deliveries.
const DeliveryName = "RunloomWebhookDelivery"

type Job struct {
	Team, RunID, WorkflowID, EventID, Event, Destination, Subscription string
	Policy                                                             model.HookPolicy
	At                                                                 time.Time
	Body                                                               []byte
	Problem                                                            string
	Replay, EndpointHash                                               string
}

func (j Job) ID() string {
	return fmt.Sprintf(
		"del_%x",
		sha256.Sum256(
			[]byte(
				strings.Join(
					[]string{j.Team, j.RunID, j.EventID, j.Subscription, j.Destination},
					"\x00",
				),
			),
		),
	)
}
func (j Job) Key() string { return j.ID() + j.Replay }

func (m Message) EndpointHash() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(m.URL+"\x00"+m.TokenURL)))
}

type Attempt struct {
	At       time.Time `json:"at"`
	Duration int64     `json:"duration_ms"`
	Result
}
type Row struct {
	ID          string           `json:"id"`
	EventID     string           `json:"event_id"`
	Event       string           `json:"event"`
	Destination string           `json:"destination_id"`
	RunID       string           `json:"run_id"`
	WorkflowID  string           `json:"workflow_id"`
	Created     time.Time        `json:"created_at"`
	Expires     time.Time        `json:"expires_at"`
	Status      string           `json:"status"`
	Attempts    []Attempt        `json:"attempts"`
	Problem     string           `json:"error,omitempty"`
	Payload     string           `json:"sealed,omitempty"`
	Policy      model.HookPolicy `json:"policy"`
}

func (d Row) Active() bool {
	return slices.Contains([]string{"pending", "delivering", "retrying", "suspended"}, d.Status)
}

func shard(id string) string {
	return fmt.Sprintf(
		"deliveries/%d",
		int(sha256.Sum256([]byte(id))[0])%vaultstore.DeliveryBucketCount,
	)
}

func Change(ctx context.Context, b store.HookStorage, id string, fn func(*Row) error) (Row, error) {
	repo := b.HookRecords(shard(id))
	for range 16 {
		rows, v, err := repo.Read(ctx)
		if err != nil {
			return Row{}, err
		}
		var d Row
		if raw := rows[id]; raw != nil {
			if err = json.Unmarshal(raw, &d); err != nil {
				return d, err
			}
		}
		if err = fn(&d); err != nil {
			return d, err
		}
		if d.ID == "" {
			return d, store.ErrNotFound
		}
		rows[id], err = json.Marshal(d)
		if err != nil {
			return d, err
		}
		ok, err := repo.Swap(ctx, v, rows)
		if err != nil || ok {
			return d, err
		}
	}
	return Row{}, errors.New("delivery store busy")
}

func Rows(ctx context.Context, b store.HookStorage, prune bool) ([]Row, error) {
	return rows(ctx, b, prune, "")
}

// RunRows excludes other executions before collecting delivery metadata.
func RunRows(ctx context.Context, b store.HookStorage, runID string) ([]Row, error) {
	if runID == "" {
		return nil, errors.New("run ID required")
	}
	return rows(ctx, b, false, runID)
}

func rows(ctx context.Context, b store.HookStorage, prune bool, runID string) ([]Row, error) {
	list := []Row{}
	o := Settings()
	now := time.Now()
	for i := range vaultstore.DeliveryBucketCount {
		repo := b.HookRecords(fmt.Sprintf("deliveries/%d", i))
		records, rev, err := repo.Read(ctx)
		if err != nil {
			return nil, err
		}
		changed := false
		for id, raw := range records {
			if runID != "" {
				var key struct {
					RunID string `json:"run_id"`
				}
				if json.Unmarshal(raw, &key) != nil {
					return nil, errors.New("invalid delivery")
				}
				if key.RunID != runID {
					continue
				}
			}
			var row Row
			if json.Unmarshal(raw, &row) != nil {
				return nil, errors.New("invalid delivery")
			}
			if prune && !row.Active() {
				if now.After(row.Created.AddDate(0, 0, o.DeliveryHistoryDays)) {
					delete(records, id)
					changed = true
					continue
				}
				if row.Payload != "" && now.After(row.Created.AddDate(0, 0, o.PayloadDays)) {
					row.Payload = ""
					records[id], _ = json.Marshal(row)
					changed = true
				}
			}
			list = append(list, row)
		}
		if changed {
			if _, err = repo.Swap(ctx, rev, records); err != nil {
				return nil, err
			}
		}
	}
	return list, nil
}

type Activities struct {
	Client client.Client
	Open   func(context.Context, string) (store.Backend, error)
	Sender *Sender
}
type Plan struct {
	Attempts, Timeout, Initial, Maximum int
	Coefficient                         float64
	Deadline                            time.Time
	Skip                                bool
}
type request struct {
	Job     Job
	Message Message
}

// EffectiveDelivery applies installation defaults and limits to the selected policy.
// Studio uses the same calculation when showing a destination's inherited settings.
func (opts Options) EffectiveDelivery(p model.HookPolicy) model.HookPolicy {
	if p.Attempts == 0 {
		p.Attempts = opts.DefaultMaximumAttempts
	}
	p.Attempts = min(p.Attempts, opts.MaxAttempts)
	if p.Timeout == 0 {
		p.Timeout = opts.DefaultTimeoutSeconds
	}
	p.Timeout = min(p.Timeout, opts.MaxTimeoutSeconds)
	if p.Age == 0 {
		p.Age = opts.DefaultDeliveryAgeHours
	}
	p.Age = min(p.Age, opts.MaxDeliveryAgeHours)
	return p
}

func (a *Activities) Prepare(ctx context.Context, j Job) (Plan, error) {
	b, err := a.Open(ctx, j.Team)
	if err != nil {
		return Plan{}, err
	}
	defer b.Close(ctx)
	opts := Settings()
	targets, _, err := Targets(ctx, b)
	if err != nil {
		return Plan{}, err
	}
	t, ok := targets[j.Destination]
	if !ok || !opts.Enabled || t.Status == "disabled" {
		return Plan{Skip: true}, nil
	}
	p := t.Policy
	if !j.Policy.Inherit && j.Policy != (model.HookPolicy{}) {
		p = j.Policy
	}
	p = opts.EffectiveDelivery(p)
	env, err := b.Environment(ctx)
	if err != nil {
		return Plan{}, err
	}
	msg, err := Resolve(t.Destination, env)
	if err != nil {
		j.Problem = "invalid destination variables"
	}
	if j.EndpointHash != "" && j.EndpointHash != msg.EndpointHash() {
		j.Problem = "destination changed since delivery"
	}
	msg.ID = j.EventID
	msg.Delivery = j.ID()
	msg.Event = j.Event
	msg.Team = j.Team
	msg.Body = j.Body
	if len(j.Body) > opts.MaxPayloadBytes {
		j.Problem = "payload limit exceeded"
	}
	d := Row{
		ID:          j.Key(),
		EventID:     j.EventID,
		Event:       j.Event,
		Destination: j.Destination,
		WorkflowID:  j.WorkflowID,
		RunID:       j.RunID,
		Created:     j.At,
		Status:      "pending",
		Expires:     j.At.Add(time.Duration(p.Age) * time.Hour),
		Policy:      p,
	}
	if j.Problem != "" {
		d.Status = "failed"
		d.Problem = j.Problem
	} else {
		raw, err := json.Marshal(request{j, msg})
		if err != nil {
			return Plan{}, err
		}
		d.Payload, err = a.Sender.Vault.SealWebhook(j.Team, j.Key(), raw)
		if err != nil {
			return Plan{}, err
		}
	}
	saved, err := Change(ctx, b, j.Key(), func(row *Row) error {
		if row.ID == "" {
			*row = d
		}
		return nil
	})
	p = saved.Policy
	return Plan{
		p.Attempts,
		p.Timeout,
		opts.InitialRetrySeconds,
		opts.MaximumRetrySeconds,
		opts.BackoffCoefficient,
		saved.Expires,
		!saved.Active(),
	}, err
}

type Ref struct{ Team, ID string }

func (a *Activities) Read(
	ctx context.Context,
	b store.HookStorage,
	k Ref,
) (Row, Job, Message, error) {
	rows, _, err := b.HookRecords(shard(k.ID)).Read(ctx)
	var d Row
	var req request
	if err != nil || json.Unmarshal(rows[k.ID], &d) != nil {
		return d, req.Job, req.Message, store.ErrNotFound
	}
	raw, err := a.Sender.Vault.OpenWebhook(k.Team, k.ID, d.Payload)
	if err != nil || json.Unmarshal(raw, &req) != nil {
		return d, req.Job, req.Message, errors.New("payload unavailable")
	}
	return d, req.Job, req.Message, nil
}

func (a *Activities) Mark(ctx context.Context, k Ref, status string) error {
	b, err := a.Open(ctx, k.Team)
	if err != nil {
		return err
	}
	defer b.Close(ctx)
	_, err = Change(ctx, b, k.ID, func(d *Row) error {
		if d.Active() {
			d.Status = status
		}
		return nil
	})
	return err
}

func (a *Activities) Post(ctx context.Context, k Ref) (string, error) {
	b, err := a.Open(ctx, k.Team)
	if err != nil {
		return "", err
	}
	defer b.Close(ctx)
	d, _, m, err := a.Read(ctx, b, k)
	if err != nil {
		return "", err
	}
	if !d.Active() {
		return d.Status, nil
	}
	targets, rev, err := Targets(ctx, b)
	if err != nil {
		return "", err
	}
	t, ok := targets[d.Destination]
	if !ok || t.Status == "disabled" || !Settings().Enabled {
		return "cancelled", a.Mark(ctx, k, "cancelled")
	}
	if t.Status == "suspended" {
		return "suspended", a.Mark(ctx, k, "suspended")
	}
	env, err := b.Environment(ctx)
	if err != nil {
		return "", err
	}
	fresh, err := Resolve(t.Destination, env)
	// Never forward credentials for a changed URL to the old recipient.
	if err != nil || fresh.URL != m.URL || fresh.TokenURL != m.TokenURL {
		return "failed", a.Mark(ctx, k, "failed")
	}
	t.Headers, err = definition.ResolveHeaders(t.Headers, map[string]any{"env": env})
	if err != nil {
		return "failed", a.Mark(ctx, k, "failed")
	}
	t.Policy = d.Policy
	d, err = Change(ctx, b, k.ID, func(row *Row) error {
		if row.Active() {
			if !row.Expires.After(time.Now()) {
				row.Status = "expired"
			} else if len(row.Attempts) >= row.Policy.Attempts {
				row.Status = "failed"
			} else {
				row.Status = "delivering"
			}
		}
		return nil
	})
	if err != nil || !d.Active() {
		return d.Status, err
	}
	m.Attempt = len(d.Attempts) + 1
	started := time.Now().UTC()
	sendCtx, cancel := context.WithTimeout(ctx, time.Duration(d.Policy.Timeout)*time.Second)
	defer cancel()
	res := a.Sender.Send(sendCtx, t, m)
	if res.Status == 410 {
		t = targets[t.ID]
		t.Status = "suspended"
		t.Revision++
		targets[t.ID] = t
		_ = Save(ctx, b, targets, rev)
	}
	saved, err := Change(ctx, b, k.ID, func(row *Row) error {
		if !row.Active() {
			return nil
		}
		row.Attempts = append(
			row.Attempts,
			Attempt{started, time.Since(started).Milliseconds(), res},
		)
		row.Problem = res.Error
		switch {
		case res.Error == "":
			row.Status = "delivered"
		case res.Retry && len(row.Attempts) < row.Policy.Attempts:
			row.Status = "retrying"
		default:
			row.Status = "failed"
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if saved.Status == "retrying" {
		return "", temporal.NewApplicationErrorWithOptions(
			"temporary webhook failure",
			"WebhookRetry",
			temporal.ApplicationErrorOptions{
				NextRetryDelay: time.Duration(res.RetryAfter) * time.Second,
			},
		)
	}
	return saved.Status, nil
}

func Delivery(ctx workflow.Context, j Job) error {
	control := workflow.WithActivityOptions(
		ctx,
		workflow.ActivityOptions{
			StartToCloseTimeout:    time.Minute,
			ScheduleToCloseTimeout: 24 * time.Hour,
		},
	)
	var p Plan
	if err := workflow.ExecuteActivity(control, "hooks.prepare", j).
		Get(control, &p); err != nil ||
		p.Skip {
		return err
	}
	k := Ref{j.Team, j.Key()}
	mark := func(status string) error {
		clean, _ := workflow.NewDisconnectedContext(control)
		return workflow.ExecuteActivity(clean, "hooks.mark", k, status).Get(clean, nil)
	}
	for {
		left := p.Deadline.Sub(workflow.Now(ctx))
		if left <= 0 {
			return mark("expired")
		}
		child, stop := workflow.WithCancel(
			workflow.WithActivityOptions(
				ctx,
				workflow.ActivityOptions{
					StartToCloseTimeout:    time.Duration(p.Timeout+15) * time.Second,
					ScheduleToCloseTimeout: left,
					WaitForCancellation:    true,
					RetryPolicy: &temporal.RetryPolicy{
						MaximumAttempts:    int32(p.Attempts),
						InitialInterval:    time.Duration(p.Initial) * time.Second,
						MaximumInterval:    time.Duration(p.Maximum) * time.Second,
						BackoffCoefficient: p.Coefficient,
					},
				},
			),
		)
		f := workflow.ExecuteActivity(child, "hooks.post", k)
		var status, command string
		sel := workflow.NewSelector(ctx)
		sel.AddFuture(f, func(workflow.Future) {})
		sel.AddReceive(
			workflow.GetSignalChannel(ctx, "control"),
			func(c workflow.ReceiveChannel, _ bool) { c.Receive(ctx, &command); stop() },
		)
		sel.Select(ctx)
		err := f.Get(ctx, &status)
		stop()
		if ctx.Err() != nil || command == "cancel" {
			return mark("cancelled")
		}
		if command == "retry" {
			continue
		}
		if err != nil {
			if !p.Deadline.After(workflow.Now(ctx)) {
				return mark("expired")
			}
			return mark("failed")
		}
		if status != "suspended" {
			return nil
		}
		if err = workflow.Sleep(ctx, min(time.Minute, left)); err != nil {
			return mark("cancelled")
		}
	}
}

func Register(w worker.Worker, a *Activities) {
	w.RegisterWorkflowWithOptions(Reconcile, workflow.RegisterOptions{Name: ReconcileName})
	w.RegisterActivityWithOptions(a.Sweep, activity.RegisterOptions{Name: "hooks.sweep"})
	w.RegisterWorkflowWithOptions(Delivery, workflow.RegisterOptions{Name: DeliveryName})
	w.RegisterActivityWithOptions(a.Prepare, activity.RegisterOptions{Name: "hooks.prepare"})
	w.RegisterActivityWithOptions(a.Post, activity.RegisterOptions{Name: "hooks.post"})
	w.RegisterActivityWithOptions(a.Mark, activity.RegisterOptions{Name: "hooks.mark"})
}
