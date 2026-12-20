package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/client"

	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
)

type reviewTask struct {
	DraftRun bool `json:"draft_run,omitempty"`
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
	timeout := 12 * time.Second
	if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/files") {
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	u, err := g.Verifier.Verify(ctx, token)
	if err != nil {
		writeError(w, 401, fmt.Errorf("verified email required"))
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/review/"), "/")
	if len(parts) < 3 || parts[0] != "teams" {
		http.NotFound(w, r)
		return
	}
	switch {
	case len(parts) == 3 && r.Method == "GET" && (parts[2] == "reports" ||
		parts[2] == "review-group-usage"):
	case len(parts) == 3 && r.Method == "PUT" && parts[2] == "files":
	case len(parts) == 3 && (r.Method == "GET" || r.Method == "POST") && parts[2] == "tasks":
	case len(parts) <= 4 && r.Method == "GET" && parts[2] == "runs":
	default:
		http.NotFound(w, r)
		return
	}
	team := parts[1]
	state, _, err := g.Directory.Repo.Module("identity").ReadOwned(ctx)
	if err != nil {
		accessError(w, err)
		return
	}
	org, role := access.TeamRole(state, team, u.ID)
	roster, found := state.Orgs[org].Teams[team]
	member := roster.Reviewers[strings.ToLower(u.Email)]
	// Roster access is team-wide. An admin without a review assignment
	// may see group counts, but must not gain access to tasks or runs.
	if parts[2] == "review-group-usage" {
		manager := member.Subject == u.ID && !member.Disabled && member.Role == "review_manager" &&
			member.Group != ""
		if !found || u.ID == "" || (role != "admin" && !manager) {
			accessError(w, access.ErrForbidden)
			return
		}
		tenant, err := g.tenant(ctx, team)
		if err != nil {
			writeError(w, 503, fmt.Errorf("team unavailable"))
			return
		}
		tenant.server.writeReviewGroupUsage(w, r.WithContext(ctx), activeReviewGroupIDs(roster))
		return
	}
	if u.ID == "" || member.Subject != u.ID || member.Disabled ||
		(member.Role != "reviewer" && member.Role != "review_manager") ||
		member.Group == "" {
		accessError(w, access.ErrForbidden)
		return
	}
	if selected := r.Header.Get("X-Runloom-Review-Group"); selected != "" {
		if !slices.Contains(member.Groups(), selected) {
			accessError(w, access.ErrForbidden)
			return
		}
		member.Group = selected
	}
	tenant, err := g.tenant(ctx, team)
	if err != nil {
		writeError(w, 503, fmt.Errorf("team unavailable"))
		return
	}
	s := tenant.server
	if parts[2] == "reports" {
		s.reviewReport(w, r.WithContext(ctx), member, team)
		return
	}
	if parts[2] == "files" {
		s.uploadReviewFile(ctx, w, r, team, u.ID, member.Group)
		return
	}
	if parts[2] == "runs" {
		s.reviewRuns(w, r, member.Group, parts[3:])
		return
	}
	if r.Method == "GET" {
		if view := r.URL.Query().
			Get("view"); slices.Contains(
			[]string{"unassigned", "due-soon", "overdue"},
			view,
		) {
			if member.Role != "review_manager" {
				accessError(w, access.ErrForbidden)
				return
			}
			s.reviewDeadlines(w, r.WithContext(ctx), view)
			return
		}
		if r.URL.Query().Get("view") == "completed" {
			s.completedReviews(w, r, member.Group)
			return
		}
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
					tasks = append(
						tasks,
						reviewTask{
							DraftRun:     row.DefinitionVersion == 0,
							ApprovalGate: gate,
							Tags:         row.Tags,
							Workflow:     row.WorkflowID,
							Run:          row.TemporalRunID,
							Definition:   row.DefinitionID,
						},
					)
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
		Workflow  string         `json:"workflow"`
		Run       string         `json:"run"`
		Task      string         `json:"task"`
		Operation string         `json:"operation"`
		Reason    string         `json:"reason"`
		Claim     string         `json:"claim_until,omitempty"`
		Lease     string         `json:"file_lease,omitempty"`
		Request   string         `json:"request_id"`
		Values    map[string]any `json:"values,omitempty"`
	}
	if err := decodeJSON(w, r, &b); err != nil {
		writeError(w, 422, err)
		return
	}
	_, err = uuid.Parse(b.Request)
	if err != nil || b.Workflow == "" || b.Run == "" || b.Task == "" || len(b.Task) > 140 ||
		!slices.Contains(
			[]string{
				"claim",
				"approve",
				"reject",
				"submit",
				"confirm",
				"submit_file",
				"open-draft",
				"save-draft",
			},
			b.Operation,
		) ||
		len(b.Reason) > 2000 {
		writeError(w, 422, fmt.Errorf("invalid review request or decision reason"))
		return
	}
	row, err := s.modules.Runs.GetRun(b.Workflow)
	if err != nil || row.TemporalRunID != b.Run || !canReviewRun(row, member.Group) {
		writeError(w, 404, fmt.Errorf("review unavailable"))
		return
	}
	cmd := model.ReviewCommand{
		TaskID:    b.Task,
		Group:     member.Group,
		Actor:     u.ID,
		Operation: b.Operation,
		Lease:     b.Claim,
		Reason:    b.Reason,
		Values:    b.Values,
	}
	if len(b.Values) > 16 ||
		(slices.Contains([]string{"claim", "reject", "open-draft"}, b.Operation) &&
			len(b.Values) > 0) {
		writeError(w, 422, fmt.Errorf("invalid review fields"))
		return
	}
	if gate, ok := row.State.WaitingApprovals[b.Task]; ok && gate.Form == nil &&
		b.Operation == "approve" &&
		(gate.Group != member.Group || !model.ValidReviewValues(gate.Fields, b.Values)) {
		writeError(
			w,
			422,
			fmt.Errorf("provide all requested review fields using the displayed types"),
		)
		return
	}
	if b.Lease != "" {
		if _, err := time.Parse(
			time.RFC3339Nano,
			b.Lease,
		); err != nil ||
			!slices.Contains(
				[]string{"approve", "confirm", "submit", "submit_file"},
				b.Operation,
			) ||
			b.Claim != "" && b.Claim != b.Lease {
			writeError(w, 422, fmt.Errorf("invalid file receipt"))
			return
		}
		gate := row.State.WaitingApprovals[b.Task]
		if gate.Upload == nil || gate.Upload.ConnectionID == "" {
			// Legacy volume uploads keep their receipt beside the file. The worker
			// validates connection-backed receipts from its own execution history.
			slot := reviewSlot(b.Workflow, b.Run, b.Task, member.Group, u.ID, b.Lease)
			receipt, err := readReviewReceipt(s.reviewMount(team), filepath.Join(b.Run, slot))
			if errors.Is(err, os.ErrNotExist) {
				receipt, err = readReviewReceipt(s.reviewMount(team), slot)
			}
			if err == nil {
				cmd.File = &receipt
			}
		}
		cmd.Lease = b.Lease
	}
	cmd.Fingerprint = hashValue(cmd)
	id := "review-" + hashValue([]string{u.ID, b.Request})
	h, err := s.temporal.UpdateWorkflow(
		ctx,
		client.UpdateWorkflowOptions{
			WorkflowID:   b.Workflow,
			RunID:        b.Run,
			UpdateID:     id,
			UpdateName:   "review-task",
			Args:         []any{cmd},
			WaitForStage: client.WorkflowUpdateStageCompleted,
		},
	)
	if err != nil {
		writeTemporalError(w, err)
		return
	}
	var result model.ReviewResult
	if err = h.Get(ctx, &result); err != nil {
		writeTemporalError(w, err)
		return
	}
	if result.Invalid != "" {
		writeError(w, 422, fmt.Errorf("%s", result.Invalid))
		return
	}
	if !result.Applied || result.Fingerprint != cmd.Fingerprint {
		writeError(w, 409, fmt.Errorf("review expired, decided, or claimed by another reviewer"))
		return
	}
	writeJSON(w, 200, result)
}
