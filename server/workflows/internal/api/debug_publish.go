package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/itsneel/runloom/workflows/internal/config"
)

const publishPolicyKey = "RUNLOOM_DEBUG_PUBLISH_POLICY"

// The worker may need to resolve several hosts. Do this before reserving writes.
type publishEvidence struct {
	report   debugReport
	policy   string
	deadline time.Time
}

func publishPolicy() string {
	if p := config.Value(publishPolicyKey); p != "" {
		return p
	}
	return "advisory"
}

func (s *Server) publicationChecks(r *http.Request, probe bool) (publishEvidence, error) {
	var version int
	d, err := s.modules.Catalog.Get(r.PathValue("id"), &version)
	if err != nil {
		return publishEvidence{}, err
	}
	expires := time.Now().Add(time.Minute)
	report := s.inspectDraft(r, debugSnapshot{Definition: d}, probe).debugReport
	return publishEvidence{report, publishPolicy(), expires}, nil
}

// Re-read the saved graph with every mutable definition reserved. Never accept
// a browser check, a successful debug run or a mock as authorization to publish.
func (s *Server) verifyPublication(
	w http.ResponseWriter,
	r *http.Request,
	prior publishEvidence,
) bool {
	current, err := s.publicationChecks(r, false)
	if err != nil {
		writeStoreError(w, err)
		return false
	}
	expected := r.Header.Get("X-Runloom-Check-Fingerprint")
	if prior.policy != current.policy || time.Now().After(prior.deadline) ||
		prior.report.Fingerprint != current.report.Fingerprint ||
		(expected != "" && expected != current.report.Fingerprint) {
		writeError(w, 409, errors.New("draft or dependencies changed, refresh publication checks"))
		return false
	}
	w.Header().Set("X-Runloom-Check-Status", prior.report.Status)
	if prior.policy == "advisory" && expected == "" {
		return true
	}
	if prior.policy != "required" && prior.policy != "advisory" {
		writeError(
			w,
			422,
			errors.New("publication requires unavailable checks, contact your administrator"),
		)
		return false
	}
	for _, report := range []debugReport{prior.report, current.report} {
		if report.Status == "passed" ||
			(report.Status == "unverified" && prior.policy == "advisory") {
			continue
		}
		message := "publication checks failed"
		for _, issue := range report.Diagnostics {
			if issue.Severity == "error" || report.Status == "unverified" {
				message += " at " + issue.NodePath + " (" + issue.Code + "). " + issue.Message
				break
			}
		}
		writeError(w, 422, errors.New(message))
		return false
	}
	return true
}
