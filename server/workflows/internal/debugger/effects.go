package debugger

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// LiveKey must be enabled on both the API and the worker.
const LiveKey = "RUNLOOM_DEBUG_LIVE_HTTP"

var errConsent = errors.New("live action needs fresh consent for this exact HTTP request")

type consent struct {
	Session, Actor, Team, Fingerprint, Occurrence, Method, URL string
	Revision                                                   int
	Expires                                                    int64
}

// GrantEffect runs after the API verifies team administration and edit ownership.
// It never accepts serialized grants from the browser.
func GrantEffect(
	in engine.DebugInput,
	occurrence string,
	revision int,
	method, url string,
	now time.Time,
) (string, error) {
	if config.Value(LiveKey) != "true" || (in.Mode != "hybrid" && in.Mode != "live") ||
		in.ID == "" || in.Owner == "" || in.TeamID == "" || in.Fingerprint == "" || revision < 1 {
		return "", errConsent
	}
	for _, n := range in.Definition.Steps {
		if occurrence != in.ID+"/"+n.ID+"#1" || !slices.Contains(in.LiveTargets, n.ID) ||
			!liveTarget(n) || n.HTTP.URL != url || n.HTTP.Method != method {
			continue
		}
		raw, err := json.Marshal(consent{
			in.ID,
			in.Owner,
			in.TeamID,
			in.Fingerprint,
			occurrence,
			method,
			url,
			revision,
			now.Add(30 * time.Second).UnixNano(),
		})
		return string(raw), err
	}
	return "", errConsent
}

// AuthorizeEffect runs in the worker immediately before the network policy check.
func AuthorizeEffect(e engine.DebugEval, now time.Time) error {
	var grant consent
	if json.Unmarshal([]byte(e.Authorization), &grant) != nil || grant.Expires <= now.UnixNano() ||
		grant.Expires > now.Add(30*time.Second).UnixNano() || e.Step.HTTP == nil ||
		e.Step.HTTP.URL != grant.URL || e.Step.HTTP.Method != grant.Method || e.Mock != nil {
		return errConsent
	}
	expected, err := GrantEffect(e.Session, e.Occurrence, e.Revision, grant.Method, grant.URL,
		time.Unix(0, grant.Expires).Add(-30*time.Second))
	if err != nil || expected != e.Authorization {
		return errConsent
	}
	for _, n := range e.Session.Definition.Steps {
		if e.Occurrence == e.Session.ID+"/"+n.ID+"#1" && reflect.DeepEqual(n, e.Step) {
			return nil
		}
	}
	return errConsent
}

// Evaluate eligibility against the original request, before scrubbing its query,
// headers and body. A redacted request must never become an eligible one.
func liveTarget(n model.Step) bool {
	h := n.HTTP
	if h == nil || len(h.Headers) > 0 || !activities.DebugLiveEligible(n, h.URL) {
		return false
	}
	raw, err := json.Marshal(h)
	if err != nil || strings.Contains(string(raw), "${") {
		return false
	}
	safe, err := PreviewStep(n)
	if err != nil {
		return false
	}
	after, err := json.Marshal(safe.HTTP)
	return err == nil && string(raw) == string(after)
}
