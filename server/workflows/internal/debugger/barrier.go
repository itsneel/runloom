package debugger

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/recordset"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// Pending survives activity cancellation and lost replies. Only identifiers
// are retained. It blocks another live send across sessions of this workflow.
type Pending struct {
	ID    string    `json:"id"`
	Node  string    `json:"node"`
	Since time.Time `json:"since"`
}

// PendingEffect returns the unresolved send for a workflow in this team.
func PendingEffect(ctx context.Context, repo recordset.Repository, id string) (*Pending, error) {
	records, _, err := repo.Read(ctx)
	if err != nil || records[id] == nil {
		return nil, err
	}
	var p Pending
	if err = json.Unmarshal(records[id], &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// Reconcile clears only the marker reviewed by the administrator. Wait beyond
// the activity deadline so reconciliation cannot race a queued dispatch.
func Reconcile(
	ctx context.Context,
	repo recordset.Repository,
	id, marker string,
	now time.Time,
) error {
	records, rev, err := repo.Read(ctx)
	if err != nil {
		return err
	}
	var p Pending
	if json.Unmarshal(records[id], &p) != nil || marker == "" || p.ID != marker ||
		(!now.IsZero() && now.Before(p.Since.Add(2*time.Minute))) {
		return errConsent
	}
	delete(records, id)
	return swap(ctx, repo, rev, records)
}

func reserve(ctx context.Context, repo recordset.Repository, id string, p Pending) error {
	records, rev, err := repo.Read(ctx)
	if err != nil {
		return err
	}
	if records[id] != nil {
		return errConsent
	}
	records[id], err = json.Marshal(p)
	if err != nil {
		return err
	}
	return swap(ctx, repo, rev, records)
}

func swap(
	ctx context.Context,
	repo recordset.Repository,
	rev int64,
	records recordset.Records,
) error {
	ok, err := repo.Swap(ctx, rev, records)
	if err != nil {
		return err
	}
	if !ok {
		return errConsent
	}
	return nil
}

func (a Evaluator) send(
	ctx context.Context,
	b store.Backend,
	e engine.DebugEval,
) (engine.DebugEvaluation, error) {
	blocked := engine.DebugEvaluation{Status: "blocked", Error: "invalid_consent"}
	in := e.Session
	authorized := AuthorizeEffect(e, time.Now()) == nil
	if !authorized || a.Admin == nil ||
		!a.Admin(ctx, in.TeamID, in.Owner) {
		return blocked, nil
	}
	repo := b.DebugEffects()
	p := Pending{ID: uuid.NewString(), Node: e.Step.ID, Since: time.Now().UTC()}
	reserved := reserve(ctx, repo, in.Definition.ID, p) == nil
	if !reserved {
		blocked.Error = "check_pending_delivery"
		return blocked, nil
	}
	sender := activities.DebugLive{Preview: a.Preview, HTTP: a.HTTP}
	live, sendErr := sender.Run(ctx, activities.DebugPreviewInput{
		TeamID: in.TeamID, Step: e.Step, Values: e.Values,
	}, e.Step.HTTP.URL)
	if sendErr != nil {
		return engine.DebugEvaluation{}, errors.New("live delivery outcome unknown")
	}
	if _, err := b.AppendAudit(store.AuditEvent{
		DefinitionID: in.Definition.ID,
		StepID:       e.Step.ID,
		EventType:    "debug.live." + live.Status,
		Actor:        in.Owner,
		Payload: map[string]any{
			"session": in.ID, "marker": p.ID, "method": e.Step.HTTP.Method,
		},
	}); err != nil {
		return engine.DebugEvaluation{}, errors.New("could not confirm live audit")
	}
	if live.Status != "uncertain" {
		cleared := Reconcile(ctx, repo, in.Definition.ID, p.ID, time.Time{}) == nil
		if !cleared {
			return engine.DebugEvaluation{
				Origin: "live",
				Status: "uncertain",
				Error:  "check_pending_delivery",
			}, nil
		}
	}
	return engine.DebugEvaluation{
		Origin:  "live",
		Status:  live.Status,
		Error:   live.Error,
		Preview: live.Preview,
		Result:  live.Result,
	}, nil
}
