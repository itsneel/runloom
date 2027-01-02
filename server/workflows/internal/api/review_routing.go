package api

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func (g *Gateway) scheduleRouting(parent context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-parent.Done():
			return
		case <-g.done:
			return
		case <-ticker.C:
		}
		ctx, cancel := context.WithTimeout(parent, 15*time.Second)
		state, _, err := g.Directory.Repo.Module("identity").ReadOwned(ctx)
		cancel()
		if err != nil {
			log.Print("review routing: directory unavailable")
			continue
		}
		for _, org := range state.Orgs {
			for id, team := range org.Teams {
				select {
				case <-g.done:
					return
				default:
				}
				for _, m := range team.Reviewers {
					if !routable(m) {
						continue
					}
					job, stop := context.WithTimeout(parent, 20*time.Second)
					tenant, err := g.tenant(job, id)
					if err == nil {
						err = tenant.server.routeTasks(job, team.Reviewers, time.Now())
					}
					stop()
					if err != nil {
						log.Print("review routing: incomplete sweep, retrying next interval")
					}
					break
				}
			}
		}
	}
}

func routable(m access.ReviewMember) bool {
	return m.Role == "reviewer" && !m.Disabled && m.Subject != "" && m.Routing != nil &&
		m.Routing.Available &&
		m.Routing.Capacity > 0
}

func assignee(roster map[string]access.ReviewMember, t reviewTask, load map[string]int) string {
	best := ""
	bestRank := 4
	for _, m := range roster {
		if !routable(m) || !slices.Contains(m.Groups(), t.Group) {
			continue
		}
		rank := 2
		if len(m.Routing.Skills) == 0 {
			rank = 1
		}
		for _, skill := range m.Routing.Skills {
			if slices.Contains(t.Tags, skill) {
				rank = 0
				break
			}
		}
		if load[m.Subject] >= m.Routing.Capacity {
			rank = 3
		}
		if rank < bestRank ||
			rank == bestRank &&
				(load[m.Subject] < load[best] || load[m.Subject] == load[best] &&
					m.Subject < best) {
			best, bestRank = m.Subject, rank
		}
	}
	return best
}

func (s *Server) routeTasks(
	ctx context.Context,
	roster map[string]access.ReviewMember,
	now time.Time,
) error {
	load := map[string]int{}
	var tasks []reviewTask
	after := ""
	for {
		rows, err := s.modules.Runs.PendingRuns(ctx, after, 100)
		if err != nil {
			return err
		}
		for _, row := range rows {
			after = row.WorkflowID
			if row.State == nil || row.TemporalRunID == "" {
				continue
			}
			for _, gate := range row.State.WaitingApprovals {
				if gate.Group == "" || gate.TaskID == "" {
					continue
				}
				if until, _ := time.Parse(time.RFC3339Nano, gate.ClaimUntil); now.Before(until) {
					load[gate.ClaimedBy]++
					continue
				}
				if expiry, err := time.Parse(
					time.RFC3339Nano,
					gate.ExpiresAt,
				); err == nil &&
					!now.Before(expiry) {
					continue
				}
				tasks = append(
					tasks,
					reviewTask{
						Workflow:     row.WorkflowID,
						Run:          row.TemporalRunID,
						ApprovalGate: gate,
						Tags:         row.Tags,
					},
				)
			}
		}
		if len(rows) < 100 {
			break
		}
	}
	slices.SortFunc(tasks, func(a, b reviewTask) int {
		if a.Workflow == b.Workflow {
			return strings.Compare(a.TaskID, b.TaskID)
		}
		return strings.Compare(a.Workflow, b.Workflow)
	})
	var failed error
	for _, t := range tasks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		actor := assignee(roster, t, load)
		if actor == "" {
			continue
		}
		cmd := model.ReviewCommand{
			Actor:     actor,
			TaskID:    t.TaskID,
			Group:     t.Group,
			Operation: "route",
			Lease:     t.ClaimUntil,
		}
		cmd.Fingerprint = hashValue(cmd)
		// All replicas arbitrate the same unclaimed lease in Temporal.
		id := "route-" + hashValue([]string{t.TaskID, t.Group, t.ClaimUntil})
		job, stop := context.WithTimeout(ctx, 3*time.Second)
		h, err := s.temporal.UpdateWorkflow(
			job,
			client.UpdateWorkflowOptions{
				WorkflowID:   t.Workflow,
				RunID:        t.Run,
				UpdateID:     id,
				UpdateName:   "review-task",
				Args:         []any{cmd},
				WaitForStage: client.WorkflowUpdateStageCompleted,
			},
		)
		var result model.ReviewResult
		if err == nil {
			err = h.Get(job, &result)
		}
		stop()
		if err != nil {
			failed = err
			continue
		}
		if result.Applied && result.Fingerprint == cmd.Fingerprint {
			load[actor]++
		}
	}
	return failed
}
