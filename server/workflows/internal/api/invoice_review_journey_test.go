package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// Run the exact Studio template through the consumer and review HTTP handlers
// and a disposable Temporal worker. Each case starts a fresh run.
func TestInvoiceReviewJourneyLive(t *testing.T) {
	addr := os.Getenv("RUNLOOM_REVIEW_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires disposable Temporal server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, err)
	defer c.Close()
	queue := "invoice-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflow)
	require.NoError(t, w.Start())
	defer w.Stop()
	var sample model.Definition
	data, err := os.ReadFile(
		"../../../../studio/projects/workflows/src/app/features/builder/model/invoice-example.json",
	)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &sample))
	sample.ID = "main"
	_, err = tenant.backend.SaveDraft(sample)
	require.NoError(t, err)
	_, err = tenant.backend.Publish(sample.ID)
	require.NoError(t, err)
	account := f.account()
	require.NoError(t, f.directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		a := s.ServiceAccounts[account.ClientID]
		a.Grants[0].Versions = []int{2}
		s.ServiceAccounts[a.ClientID] = a
		return nil
	}))
	reviewer := access.User{ID: "finance-reviewer", Email: "finance@example.test"}
	f.g.Verifier.(testVerifier)["reviewer"] = reviewer
	require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
		o := s.Orgs[f.org]
		team := o.Teams[f.team]
		team.Reviewers = map[string]access.ReviewMember{
			reviewer.Email: {
				Email:   reviewer.Email,
				Subject: reviewer.ID,
				Group:   "finance",
				Role:    "reviewer",
			},
		}
		o.Teams[f.team] = team
		s.Orgs[f.org] = o
		return nil
	}))
	base := "/api/v1/review/teams/" + f.team + "/tasks"
	for _, scenario := range []string{"matched", "approved", "rejected"} {
		t.Run(scenario, func(t *testing.T) {
			amount := 120
			if scenario == "matched" {
				amount = 100
			}
			start := f.call(
				"POST",
				"/api/v1/runs",
				account.ClientID,
				uuid.NewString(),
				map[string]any{
					"definition_id": "main",
					"version":       2,
					"tags":          []string{"invoice"},
					"input": map[string]any{
						"invoice_id": "INV-1042",
						"amount":     amount,
						"expected":   100,
					},
				},
			)
			require.Equal(t, 202, start.Code, start.Body.String())
			id := responseID(t, start)
			var task reviewTask
			if scenario != "matched" {
				require.Eventually(t, func() bool {
					var page struct{ Tasks []reviewTask }
					r := f.call("GET", base, "reviewer", "", nil)
					if json.Unmarshal(r.Body.Bytes(), &page) != nil {
						return false
					}
					for _, v := range page.Tasks {
						if v.Workflow == id {
							task = v
							return true
						}
					}
					return false
				}, 12*time.Second, 100*time.Millisecond)
				require.Equal(t, "approval", task.Form.Mode)
				require.Len(t, task.Form.Sections, 2)
				if origin := os.Getenv(
					"RUNLOOM_REVIEW_BROWSER_URL",
				); scenario == "approved" &&
					origin != "" {
					httpServer := httptest.NewServer(f.g)
					defer httpServer.Close()
					cmd := exec.CommandContext(
						ctx,
						"node",
						"../../../../studio/projects/review/tests/invoice-review.browser.mjs",
						origin,
						httpServer.URL,
						f.team,
					)
					output, err := cmd.CombinedOutput()
					require.NoError(t, err, string(output))
				} else {
					cmd := map[string]any{"workflow": id, "run": task.Run, "task": task.TaskID}
					act := func(operation string, expected int) model.ReviewResult {
						cmd["operation"] = operation
						cmd["request_id"] = uuid.NewString()
						res := f.call("POST", base, "reviewer", "", cmd)
						require.Equal(t, expected, res.Code, res.Body.String())
						var result model.ReviewResult
						if expected == 200 {
							require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
						}
						return result
					}
					cmd["claim_until"] = act("claim", 200).ClaimUntil
					if scenario == "approved" {
						answers := map[string]any{"amount": 100, "category": "Incorrect charge"}
						cmd["values"] = answers
						act("save-draft", 200)
						delete(cmd, "values")
						require.EqualValues(t, 100, act("open-draft", 200).Draft.Values["amount"])
						cmd["values"] = answers
						act("approve", 422)
						answers["explanation"] = "Duplicate fee removed"
						act("approve", 200)
					} else {
						cmd["reason"] = "Unrecognized invoice"
						act("reject", 200)
					}
					retry := f.call("POST", base, "reviewer", "", cmd)
					require.Equal(t, 200, retry.Code, retry.Body.String())
				}
			}
			var result model.RunResult
			require.NoError(t, c.GetWorkflow(ctx, id, task.Run).Get(ctx, &result))
			out := result.Output.(map[string]any)
			require.Equal(t, scenario, out["status"])
			if scenario == "approved" {
				require.EqualValues(t, 100, out["amount"])
				require.Equal(t, "Incorrect charge", out["category"])
			}
			if scenario == "rejected" {
				require.Equal(t, "Unrecognized invoice", out["reason"])
			}
			if scenario != "matched" {
				require.Eventually(t, func() bool {
					var page struct{ Tasks []completedReview }
					res := f.call("GET", base+"?view=completed", "reviewer", "", nil)
					if json.Unmarshal(res.Body.Bytes(), &page) != nil {
						return false
					}
					for _, item := range page.Tasks {
						if item.Workflow == id && item.Actor == reviewer.ID &&
							item.Status == "completed" {
							return true
						}
					}
					return false
				}, 12*time.Second, 100*time.Millisecond)
			}
		})
	}
}
