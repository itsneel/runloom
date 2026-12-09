package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/google/uuid"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"go.temporal.io/sdk/client"
	"net/http"
	"sort"
	"strings"
	"time"
)

type reviewTask struct {
	model.ApprovalGate
	Tags       []string `json:"tags,omitempty"`
	Workflow   string   `json:"workflow"`
	Run        string   `json:"run"`
	Definition string   `json:"definition"`
}

func (g *Gateway) reviewRequest(w http.ResponseWriter, r *http.Request) {
	token, err := runloomauth.Bearer(r)
	if err != nil {
		writeError(w, 401, fmt.Errorf("sign in required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	u, err := g.Verifier.Verify(ctx, token)
	if err != nil {
		writeError(w, 401, fmt.Errorf("verified email required"))
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/review/"), "/")
	if len(parts) != 3 || parts[0] != "teams" || parts[2] != "tasks" || (r.Method != "GET" && r.Method != "POST") {
		http.NotFound(w, r)
		return
	}
	team := parts[1]
	state, _, err := g.Directory.Repo.Module("identity").ReadOwned(ctx)
	if err != nil {
		accessError(w, err)
		return
	}
	var member access.ReviewMember
	for _, o := range state.Orgs {
		if t, ok := o.Teams[team]; ok {
			member = t.Reviewers[strings.ToLower(u.Email)]
			break
		}
	}
	if u.ID == "" || member.Subject != u.ID || member.Disabled || (member.Role != "reviewer" && member.Role != "review_manager") || member.Group == "" {
		accessError(w, access.ErrForbidden)
		return
	}
	tenant, err := g.tenant(ctx, team)
	if err != nil {
		writeError(w, 503, fmt.Errorf("team unavailable"))
		return
	}
	s := tenant.server
	if r.Method == "GET" {
		rows, err := s.modules.Runs.PendingRuns(ctx, r.URL.Query().Get("after"), 50)
		if err != nil {
			writeError(w, 503, fmt.Errorf("review inbox unavailable"))
			return
		}
		tasks := []reviewTask{}
		after := ""
		if len(rows) == 50 {
			after = rows[len(rows)-1].WorkflowID
		}
		for _, row := range rows {
			if row.State == nil || row.TemporalRunID == "" {
				continue
			}
			for _, gate := range row.State.WaitingApprovals {
				if gate.Group == member.Group && gate.TaskID != "" {
					tasks = append(tasks, reviewTask{ApprovalGate: gate, Tags: row.Metadata.CustomTags(), Workflow: row.WorkflowID, Run: row.TemporalRunID, Definition: row.DefinitionID})
				}
			}
		}
		sort.Slice(tasks, func(i, j int) bool {
			if tasks[i].Workflow != tasks[j].Workflow {
				return tasks[i].Workflow < tasks[j].Workflow
			}
			return tasks[i].TaskID < tasks[j].TaskID
		})
		writeJSON(w, 200, map[string]any{"tasks": tasks, "next": after})
		return
	}
	var b struct {
		Workflow  string `json:"workflow"`
		Run       string `json:"run"`
		Task      string `json:"task"`
		Operation string `json:"operation"`
		Reason    string `json:"reason"`
		Request   string `json:"request_id"`
	}
	if err := decodeJSON(w, r, &b); err != nil {
		writeError(w, 422, err)
		return
	}
	_, err = uuid.Parse(b.Request)
	if err != nil || b.Workflow == "" || b.Run == "" || b.Task == "" || len(b.Task) > 140 || (b.Operation != "claim" && b.Operation != "approve" && b.Operation != "reject") || len(b.Reason) > 2000 || b.Operation != "claim" && strings.TrimSpace(b.Reason) == "" {
		writeError(w, 422, fmt.Errorf("invalid review request or decision reason"))
		return
	}
	row, err := s.modules.Runs.GetRun(b.Workflow)
	if err != nil || row.TemporalRunID != b.Run {
		writeError(w, 404, fmt.Errorf("review unavailable"))
		return
	}
	cmd := model.ReviewCommand{TaskID: b.Task, Group: member.Group, Actor: u.ID, Operation: b.Operation, Reason: b.Reason}
	id := fmt.Sprintf("review-%x", sha256.Sum256([]byte(u.ID+"\x00"+b.Request+"\x00"+b.Task+"\x00"+b.Operation+"\x00"+b.Reason)))
	h, err := s.temporal.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{WorkflowID: b.Workflow, RunID: b.Run, UpdateID: id, UpdateName: "review-task", Args: []any{cmd}, WaitForStage: client.WorkflowUpdateStageCompleted})
	if err != nil {
		writeTemporalError(w, err)
		return
	}
	var result model.ReviewResult
	if err = h.Get(ctx, &result); err != nil {
		writeTemporalError(w, err)
		return
	}
	if !result.Applied {
		writeError(w, 409, fmt.Errorf("review expired, decided, or claimed by another reviewer"))
		return
	}
	writeJSON(w, 200, result)
}
