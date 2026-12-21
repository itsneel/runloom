package debugger

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
)

func TestAuthorizeExactLiveEffect(t *testing.T) {
	t.Setenv(LiveKey, "true")
	step := model.Step{
		ID:   "call",
		Type: "http",
		HTTP: &model.HTTPRequest{Method: "POST", URL: "https://example.org/pay"},
	}
	in := engine.DebugInput{
		ID:          "session",
		TeamID:      "shop",
		Owner:       "actor",
		Fingerprint: "draft",
		Mode:        "hybrid",
		Definition:  model.Definition{Steps: []model.Step{step}},
	}
	require.NoError(t, PrepareSnapshot(&in))
	e := engine.DebugEval{Session: in, Occurrence: "session/call#1", Step: in.Definition.Steps[0]}
	now := time.Now()
	token, err := GrantEffect(in, e.Occurrence, 2, "POST", step.HTTP.URL, now)
	require.NoError(t, err)
	e.Authorization = token
	e.Revision = 2
	require.NoError(t, AuthorizeEffect(e, now))
	require.Error(t, AuthorizeEffect(e, now.Add(time.Minute)))
	e.Revision++
	require.Error(t, AuthorizeEffect(e, now))
	e.Revision--
	e.Session.TeamID = "other"
	require.Error(t, AuthorizeEffect(e, now))
	e.Session = in
	e.Occurrence = "session/branch/call#1"
	require.Error(t, AuthorizeEffect(e, now))
	e.Occurrence = "session/call#2"
	require.Error(t, AuthorizeEffect(e, now))
	_, err = GrantEffect(in, "session/call#1", 2, "GET", step.HTTP.URL, now)
	require.Error(t, err)
	e.Occurrence = "session/call#1"
	t.Setenv(LiveKey, "false")
	require.Error(t, AuthorizeEffect(e, now))
	step.HTTP.URL += "?token=test"
	in.Definition.Steps[0] = step
	require.NoError(t, PrepareSnapshot(&in))
	require.Empty(t, in.LiveTargets)
}

func TestEnvironmentDigestTracksPrivateCredentials(t *testing.T) {
	values := map[string]any{"API": "https://internal.example.test"}
	refs := map[string]privatehttp.Credential{"API": {Method: "bearer", Secret: "first"}}
	digest := EnvironmentDigest(values, refs)
	require.NotEmpty(t, digest)
	refs["API"] = privatehttp.Credential{Method: "bearer", Secret: "second"}
	require.NotEqual(t, digest, EnvironmentDigest(values, refs))
	refs["API"] = privatehttp.Credential{Method: "api_key", Secret: "first"}
	require.NotEqual(t, digest, EnvironmentDigest(values, refs))
}
