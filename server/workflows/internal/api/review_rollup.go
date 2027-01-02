package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/itsneel/runloom/sdk/go-vault/recordset"
	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/store"
)

const (
	reportPageSize = 500
	maxVisits      = 20000
)

type reportInfo struct {
	AsOf      time.Time
	Generated time.Time
	Partial   bool
}
type reportPage struct {
	Rows []reviewVisit `json:"rows"`
	Next int           `json:"next"`
}

func reportCutoff(now time.Time) time.Time {
	loc := time.FixedZone("IST", 19800)
	day := now.In(loc)
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc).
		Add(-time.Nanosecond).
		UTC()
}

func reportKey(group, subject string) string {
	raw, _ := json.Marshal([]string{group, subject})
	return fmt.Sprintf("mine-%x", sha256.Sum256(raw))
}

func reportContext(team string, info reportInfo, key string) string {
	return "review-report/" + team + "/" + info.AsOf.UTC().Format(time.RFC3339Nano) + "/" + key
}

// Independent of HTTP traffic. A failed rebuild leaves the earlier snapshot
// readable. Retry on the next sweep and catch up after process downtime.
func (g *Gateway) scheduleReviewReports(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		select {
		case <-g.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	done := map[string]time.Time{}
	for {
		now := time.Now()
		cutoff := reportCutoff(now)
		// Allow the run reconciler to persist in-flight decisions around midnight.
		if now.Sub(cutoff) >= 2*time.Minute {
			read, stop := context.WithTimeout(ctx, 20*time.Second)
			state, _, err := g.Directory.Repo.Module("identity").ReadOwned(read)
			stop()
			if err != nil {
				log.Print("review reports: cannot read team directory")
			}
			if err == nil {
				for _, org := range state.Orgs {
					for id, team := range org.Teams {
						if ctx.Err() != nil {
							return
						}
						if len(team.Reviewers) == 0 || done[id].Equal(cutoff) {
							continue
						}
						job, finish := context.WithTimeout(ctx, 4*time.Minute)
						tenant, err := g.tenant(job, id)
						if err == nil {
							err = tenant.server.buildReviewReport(job, id, team.Reviewers, cutoff)
						}
						finish()
						if err != nil {
							log.Printf("review report generation failed for team %s", id)
							continue
						}
						done[id] = cutoff
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// A revision-checked lease coordinates replicas. The lease and the old pages
// are replaced atomically at publication. A crashed builder loses its lease.
func (s *Server) buildReviewReport(
	ctx context.Context,
	team string,
	roster map[string]access.ReviewMember,
	cutoff time.Time,
) error {
	repo := s.modules.ReviewReports()
	records, rev, err := repo.Read(ctx)
	if err != nil {
		return err
	}
	var previous reportInfo
	if raw := records["published"]; raw != nil {
		if err = json.Unmarshal(raw, &previous); err != nil {
			return err
		}
		if !previous.AsOf.Before(cutoff) {
			return nil
		}
	}
	var lease time.Time
	if raw := records["lease"]; raw != nil && json.Unmarshal(raw, &lease) == nil &&
		time.Now().Before(lease) {
		return fmt.Errorf("report is already building")
	}
	records["lease"], _ = json.Marshal(time.Now().Add(5 * time.Minute))
	ok, err := repo.Swap(ctx, rev, records)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("report lease changed")
	}

	names := map[string]string{}
	for email, m := range roster {
		if m.Subject != "" {
			names[m.Subject] = email
		}
	}
	info := reportInfo{AsOf: cutoff}
	data := map[string][]reviewVisit{}
	filter := store.RunFilter{Limit: 100, To: cutoff.UTC().Format(time.DateOnly)}
	oldest := cutoff.Add(-30 * 24 * time.Hour)
scan:
	for {
		p, err := s.modules.Runs.SearchRunPage(ctx, filter)
		if err != nil {
			return err
		}
		for _, r := range p.Runs {
			if r.State == nil {
				continue
			}
			if r.State.ReviewLogFull {
				info.Partial = true
				continue
			}
			for _, v := range reviewVisits(r, cutoff) {
				if end, err := time.Parse(time.RFC3339Nano, v.Ended); err == nil &&
					!end.After(oldest) {
					continue
				}
				if len(data["team"]) >= maxVisits {
					info.Partial = true
					break scan
				}
				if v.Reviewer != "" {
					key := reportKey(v.Group, v.Reviewer)
					mine := *v
					mine.Reviewer = "You"
					data[key] = append(data[key], mine)
					if label := names[v.Reviewer]; label != "" {
						v.Reviewer = label
					}
				}
				data["team"] = append(data["team"], *v)
			}
		}
		if p.Next == nil {
			break
		}
		filter.Cursor = p.Next
	}
	info.Generated = time.Now().UTC()
	out := recordset.Records{}
	out["published"], _ = json.Marshal(info)
	for scope, rows := range data {
		for offset := 0; offset < len(rows); offset += reportPageSize {
			end := min(len(rows), offset+reportPageSize)
			page := reportPage{Rows: rows[offset:end]}
			if end < len(rows) {
				page.Next = end
			}
			key := fmt.Sprintf("%s/%d", scope, offset)
			raw, err := protection.Marshal(reportContext(team, info, key), page)
			if err != nil {
				return err
			}
			out[key] = raw
		}
	}
	ok, err = repo.Swap(ctx, rev+1, out)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("report lease expired")
	}
	return nil
}
