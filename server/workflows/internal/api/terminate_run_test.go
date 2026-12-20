package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type terminationClient struct {
	documentedClient
	calls int
}

func (c *terminationClient) TerminateWorkflow(
	_ context.Context,
	id, run, reason string,
	details ...any,
) error {
	c.calls++
	return nil
}

func TestStudioTerminationValidation(t *testing.T) {
	for _, role := range []string{"admin", "editor"} {
		t.Run(role, func(t *testing.T) {
			b, err := store.New(t.TempDir())
			require.NoError(t, err)
			_, err = b.RecordRunStart(
				store.RunRecord{
					WorkflowID:     "invoice",
					TemporalRunID:  "execution",
					TemporalStatus: "running",
				},
			)
			require.NoError(t, err)
			c := &terminationClient{}
			s := New(b, c, "test")
			defer s.Close()
			post := func(run, reason string) int {
				body, err := json.Marshal(
					map[string]string{"temporal_run_id": run, "reason": reason},
				)
				require.NoError(t, err)
				r := httptest.NewRequest(
					"POST",
					"/api/v1/studio/runs/invoice/terminate",
					bytes.NewReader(body),
				)
				r = r.WithContext(context.WithValue(r.Context(), teamRoleKey{}, role))
				r.Header.Set("X-Runloom-Actor", "team-member")
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				return w.Code
			}
			require.Equal(t, 422, post("execution", "  "))
			require.Equal(t, 422, post("execution", strings.Repeat("x", 501)))
			require.Equal(t, 422, post("", "duplicate"))
			require.Equal(t, 409, post("stale-run", "duplicate"))
			require.Zero(t, c.calls)
			require.Equal(t, 200, post("execution", "duplicate"))
			require.Equal(t, 409, post("execution", "duplicate"))
			require.Equal(t, 1, c.calls)
		})
	}
}

// Exercise the same draft-start endpoint used by Studio, then cut off the
// execution at a real approval or pause without sending a decision or resume.
func TestTerminateStudioDraftLive(t *testing.T) {
	address := os.Getenv("RUNLOOM_REVIEW_TEST_TEMPORAL")
	if address == "" {
		t.Skip("requires disposable Temporal server")
	}
	ctx := t.Context()
	c, err := client.Dial(client.Options{HostPort: address})
	require.NoError(t, err)
	defer c.Close()
	queue := "terminate-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomDraftTestWorkflow)
	require.NoError(t, w.Start())
	defer w.Stop()
	editor := access.User{ID: "editor", Email: "editor@example.test"}
	admin := f.g.Verifier.(testVerifier)["admin"]
	f.g.Verifier.(testVerifier)["editor"] = editor
	require.NoError(t, f.directory.SetMember(ctx, admin, f.org, "", editor.Email, "member", false))
	require.NoError(
		t,
		f.directory.SetMember(ctx, admin, f.org, f.team, editor.Email, "editor", false),
	)
	require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
		team := s.Orgs[f.org].Teams[f.team]
		team.Reviewers = map[string]access.ReviewMember{
			editor.Email: {
				Email:            editor.Email,
				Role:             "reviewer",
				Subject:          editor.ID,
				Group:            "operations",
				AdditionalGroups: []string{"finance"},
			},
		}
		s.Orgs[f.org].Teams[f.team] = team
		return nil
	}))
	call := func(method, path, token, group string, body any) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Runloom-Team", f.team)
		r.Header.Set("X-Runloom-Review-Group", group)
		r.Header.Set("X-Runloom-Actor", "untrusted")
		response := httptest.NewRecorder()
		f.g.ServeHTTP(response, r)
		return response
	}
	data, err := os.ReadFile(
		"../../../../studio/projects/workflows/src/app/features/builder/model/invoice-example.json",
	)
	require.NoError(t, err)
	var sample model.Definition
	require.NoError(t, json.Unmarshal(data, &sample))
	input := map[string]any{"invoice_id": "INV-1042", "amount": 120, "expected": 100}
	for _, kind := range []string{"approval", "pause"} {
		t.Run(kind, func(t *testing.T) {
			d := sample
			if kind == "pause" {
				d.Steps = []model.Step{{ID: "pause", Type: "pause", Message: "Wait here"}}
				d.Output = nil
			}
			_, err := tenant.backend.SaveDraft(d)
			require.NoError(t, err)
			start := call(
				"POST",
				"/api/v1/studio/definitions/"+d.ID+"/test",
				"admin",
				"",
				map[string]any{"definition": d, "input": input},
			)
			require.Equal(t, 201, start.Code, start.Body.String())
			var started struct {
				Workflow string `json:"workflow_id"`
				Run      string `json:"run_id"`
			}
			require.NoError(t, json.Unmarshal(start.Body.Bytes(), &started))
			tasks := "/api/v1/review/teams/" + f.team + "/tasks"
			require.Eventually(t, func() bool {
				if kind == "approval" {
					response := call("GET", tasks, "editor", "finance", nil)
					return response.Code == 200 &&
						bytes.Contains(response.Body.Bytes(), []byte(started.Run)) &&
						bytes.Contains(response.Body.Bytes(), []byte(`"draft_run":true`))
				}
				record, err := tenant.backend.GetRun(started.Workflow)
				return err == nil && record.State != nil && record.State.PausedStep != nil
			}, 18*time.Second, 150*time.Millisecond)
			require.Equal(t, 403, call("GET", tasks, "editor", "unrelated", nil).Code)
			require.NotContains(
				t,
				call("GET", tasks, "editor", "operations", nil).Body.String(),
				started.Run,
			)
			path := "/api/v1/studio/runs/" + started.Workflow + "/terminate"
			stop := func(run, reason string) *httptest.ResponseRecorder {
				return call(
					"POST",
					path,
					"editor",
					"",
					map[string]string{"temporal_run_id": run, "reason": reason},
				)
			}
			require.Equal(t, 422, stop(started.Run, " ").Code)
			require.Equal(t, 409, stop(uuid.NewString(), "wrong execution").Code)
			res := stop(started.Run, "Duplicate invoice")
			require.Equal(t, 200, res.Code, res.Body.String())
			require.Equal(t, 409, stop(started.Run, "already closed").Code)
			h := c.GetWorkflowHistory(
				ctx,
				started.Workflow,
				started.Run,
				false,
				enumspb.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
			)
			event, err := h.Next()
			require.NoError(t, err)
			require.Equal(
				t,
				"Duplicate invoice",
				event.GetWorkflowExecutionTerminatedEventAttributes().GetReason(),
			)
			record, err := tenant.backend.GetRun(started.Workflow)
			require.NoError(t, err)
			require.Equal(t, "terminated", record.TemporalStatus)
			events, err := tenant.backend.ListAudit(started.Workflow, "", 100)
			require.NoError(t, err)
			found := false
			for _, event := range events {
				if event.EventType == "workflow.terminated" {
					found = true
					require.Equal(t, editor.ID, event.Actor)
					require.Equal(t, "Duplicate invoice", event.Payload.(map[string]any)["reason"])
				}
			}
			require.True(t, found)
			require.NotContains(
				t,
				call("GET", tasks, "editor", "finance", nil).Body.String(),
				started.Run,
			)
		})
	}
}
