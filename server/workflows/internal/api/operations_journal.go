package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/itsneel/runloom/workflows/internal/recordset"
	"github.com/itsneel/runloom/workflows/internal/store"
)

// The reservation is itself the durable audit intent. It must exist before
// Temporal is called, even if exporting a secondary audit event fails.
type recoveryPolicy struct {
	Correct   bool     `json:"corrected_enabled"`
	Bulk      bool     `json:"bulk_enabled"`
	Retry     bool     `json:"retry_enabled"`
	Enabled   bool     `json:"enabled"`
	Operators []string `json:"operators"`
	Max       int      `json:"max_attempts"`
	Days      int      `json:"window_days"`
	Revision  int      `json:"revision"`
}
type recoveryAttempt struct {
	Batch          string     `json:"batch_id,omitempty"`
	ID             string     `json:"id"`
	Original       string     `json:"original"`
	OriginalRun    string     `json:"original_run_id"`
	Workflow       string     `json:"workflow_id,omitempty"`
	Run            string     `json:"run_id,omitempty"`
	Definition     string     `json:"definition_id"`
	Version        int        `json:"version"`
	Method         string     `json:"method"`
	Actor          string     `json:"actor"`
	Reason         string     `json:"reason"`
	Evidence       string     `json:"evidence,omitempty"`
	Created        time.Time  `json:"created"`
	Finished       *time.Time `json:"finished,omitempty"`
	Status         string     `json:"status"`
	Failure        string     `json:"failure,omitempty"`
	Step           string     `json:"step,omitempty"`
	Reused         []string   `json:"reused,omitempty"`
	PolicyRevision int        `json:"policy_revision"`
}
type recoveryPreview struct {
	Actor, Original, Run, Method, Fingerprint string
	Until                                     time.Time
}
type recoveryJournal struct {
	Digests  map[string]string          `json:"digests"`
	Policies map[string]recoveryPolicy  `json:"policies"`
	Actions  map[string]recoveryAttempt `json:"actions"`
	Previews map[string]recoveryPreview `json:"previews"`
	Chains   map[string][]string        `json:"chains"`
	Links    map[string]string          `json:"links"`
}

func recoveryHash(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func chainKey(r store.RunRecord) string {
	return recoveryHash([2]string{r.WorkflowID, r.TemporalRunID})
}

func policyKey(r store.RunRecord) string {
	return fmt.Sprintf("%s@%d", r.DefinitionID, r.DefinitionVersion)
}

func (j recoveryJournal) policy(r store.RunRecord) recoveryPolicy {
	if p, ok := j.Policies[policyKey(r)]; ok {
		return p
	}
	return recoveryPolicy{Max: 3, Days: 7, Operators: []string{}}
}

func (j recoveryJournal) latest(r store.RunRecord) recoveryAttempt {
	ids := j.Chains[chainKey(r)]
	if len(ids) == 0 {
		return recoveryAttempt{}
	}
	return j.Actions[ids[len(ids)-1]]
}
func (a recoveryAttempt) active() bool { return a.Status == "dispatching" || a.Status == "running" }
func (a recoveryAttempt) closed() bool { return a.Status == "completed" || a.Status == "manual" }

func (s *Server) readJournal(ctx context.Context) (recoveryJournal, int64, error) {
	j := recoveryJournal{
		Digests:  map[string]string{},
		Policies: map[string]recoveryPolicy{},
		Actions:  map[string]recoveryAttempt{},
		Previews: map[string]recoveryPreview{},
		Chains:   map[string][]string{},
		Links:    map[string]string{},
	}
	rows, rev, err := s.modules.Operations().Read(ctx)
	if err == nil && len(rows) > 0 {
		err = recordset.Decode(rows, &j)
	}
	return j, rev, err
}

var errChanged = errors.New("recovery changed, refresh and preview again")

func (s *Server) saveJournal(ctx context.Context, j recoveryJournal, rev int64) error {
	for k, v := range j.Previews {
		if time.Now().After(v.Until) {
			delete(j.Previews, k)
		}
	}
	rows, err := recordset.Encode(j)
	if err != nil {
		return err
	}
	ok, err := s.modules.Operations().Swap(ctx, rev, rows)
	if err != nil {
		return err
	}
	if !ok {
		return errChanged
	}
	return nil
}
