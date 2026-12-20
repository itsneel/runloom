package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func latestStartBody() map[string]any {
	body := startBody()
	body["version"] = "latest"
	return body
}

func latestGrant(t *testing.T, f *consumerFixture, a consumer.Account, all bool, versions ...int) {
	t.Helper()
	policy := a.Policy
	policy.AllWorkflows = all
	policy.Grants[0].Versions = versions
	w := f.call("PUT", f.adminPath()+"/"+a.ClientID, "admin", "", policy)
	require.Equal(t, 200, w.Code, w.Body.String())
}

func assertLatestRun(t *testing.T, w *httptest.ResponseRecorder, version int) string {
	t.Helper()
	require.Contains(t, []int{200, 202}, w.Code, w.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, "latest", body["requested_version"])
	require.Equal(t, float64(version), body["resolved_version"])
	require.Equal(t, float64(version), body["version"])
	return responseID(t, w)
}

func TestConsumerLatestFollowsPublicationAndPinsRetries(t *testing.T) {
	f := newConsumerFixture(t)
	a := f.account()
	latestGrant(t, f, a, true)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	draft, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	draft.Name = "Unpublished change"
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	start := func(key string) *httptest.ResponseRecorder {
		return f.call("POST", "/api/v1/runs", a.ClientID, key, latestStartBody())
	}
	f.c.lostResponse = true
	require.Equal(t, 503, start("order-lost").Code)
	published, err := tenant.backend.Publish("main")
	require.NoError(t, err)
	require.Equal(t, 2, published.Version)
	first := assertLatestRun(t, start("order-lost"), 1)
	second := assertLatestRun(t, start("new-order"), 2)
	require.NotEqual(t, first, second)
	require.Equal(t, first, assertLatestRun(t, start("order-lost"), 1))
	require.Equal(t, 2, f.c.starts)
	for id, version := range map[string]int{first: 1, second: 2} {
		require.Equal(
			t,
			id,
			assertLatestRun(t, f.call("GET", "/api/v1/runs/"+id, a.ClientID, "", nil), version),
		)
		var input model.RunInput
		_, err = f.g.ConsumerStore.Read(t.Context(), "payload_"+id, &input)
		require.NoError(t, err)
		require.Equal(t, version, input.Definition.Version)
		record, err := tenant.backend.GetRun(id)
		require.NoError(t, err)
		require.Equal(t, version, record.DefinitionVersion)
	}
	runs := f.call("GET", "/api/v1/runs", a.ClientID, "", nil)
	require.Equal(t, 200, runs.Code)
	require.Contains(t, runs.Body.String(), `"resolved_version":1`)
	require.Contains(t, runs.Body.String(), `"resolved_version":2`)
	conflict := f.call("POST", "/api/v1/runs", a.ClientID, "order-lost", startBody())
	require.Equal(t, 409, conflict.Code)
	require.Contains(t, conflict.Body.String(), "idempotency_conflict")
	list := f.call("GET", "/api/v1/workflows/main", a.ClientID, "", nil)
	require.Equal(t, 200, list.Code)
	var catalog struct {
		Items []struct {
			Version int
			Latest  bool `json:"is_latest"`
		}
	}
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &catalog))
	require.Len(t, catalog.Items, 2)
	require.False(t, catalog.Items[0].Latest)
	require.Equal(t, 2, catalog.Items[1].Version)
	require.True(t, catalog.Items[1].Latest)
	require.NoError(t, tenant.backend.RetirePublished(t.Context(), "main", 2))
	retired := start("after-retirement")
	require.Equal(t, 409, retired.Code)
	require.Contains(t, retired.Body.String(), "workflow_retired")
	require.Equal(t, first, assertLatestRun(t, start("order-lost"), 1))
}

func TestConsumerLatestChecksExactGrantAndNeverFallsBack(t *testing.T) {
	f := newConsumerFixture(t)
	a := f.account()
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	start := func(key string) *httptest.ResponseRecorder {
		return f.call("POST", "/api/v1/runs", a.ClientID, key, latestStartBody())
	}
	first := assertLatestRun(t, start("permitted"), 1)
	d, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	d.Name = "Restricted version"
	_, err = tenant.backend.SaveDraft(d)
	require.NoError(t, err)
	_, err = tenant.backend.Publish("main")
	require.NoError(t, err)
	denied := start("next-order")
	require.Equal(t, 403, denied.Code, denied.Body.String())
	require.NotContains(t, denied.Body.String(), d.Name)
	list := f.call("GET", "/api/v1/workflows", a.ClientID, "", nil)
	require.Contains(t, list.Body.String(), `"is_latest":false`)
	require.NotContains(t, list.Body.String(), d.Name)
	require.Equal(t, first, assertLatestRun(t, start("permitted"), 1))
	latestGrant(t, f, a, false, 2)
	require.Equal(t, 403, start("permitted").Code)
	assertLatestRun(t, start("next-order"), 2)
	require.Equal(t, 2, f.c.starts)
}

func TestConsumerLatestRejectsInvalidVersionsAndUnpublishedWorkflows(t *testing.T) {
	f := newConsumerFixture(t)
	a := f.account()
	for _, bad := range []any{
		nil,
		"1",
		"LATEST",
		"latest ",
		"draft",
		-1,
		1.5,
		true,
		[]int{1},
		map[string]any{},
	} {
		body := startBody()
		body["version"] = bad
		w := f.call("POST", "/api/v1/runs", a.ClientID, "invalid-key", body)
		require.Equal(t, 422, w.Code, "version %v: %s", bad, w.Body.String())
	}
	body := latestStartBody()
	body["definition_id"] = "new-draft"
	require.Equal(t, 403, f.call("POST", "/api/v1/runs", a.ClientID, "draft-only", body).Code)
	latestGrant(t, f, a, true)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	d, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	d.ID = "new-draft"
	_, err = tenant.backend.SaveDraft(d)
	require.NoError(t, err)
	require.Equal(t, 404, f.call("POST", "/api/v1/runs", a.ClientID, "draft-only", body).Code)
	body["definition_id"] = "child"
	require.Equal(t, 422, f.call("POST", "/api/v1/runs", a.ClientID, "child-only", body).Code)
	require.Zero(t, f.c.starts)
}

// Simulate a competing request that saw version 1 and won admission just
// before the version 2 request reached Reserve, without writing its payload.
type latestRaceStore struct{ consumer.Repository }

func (r latestRaceStore) Reserve(
	ctx context.Context,
	clientID string,
	run consumer.Run,
	limit int,
) (consumer.Run, consumer.Reservation, error) {
	winner := run
	winner.Version = 1
	if _, _, err := r.Repository.Reserve(ctx, clientID, winner, limit); err != nil {
		return consumer.Run{}, 0, err
	}
	return r.Repository.Reserve(ctx, clientID, run, limit)
}

func TestConsumerLatestRacingPublishUsesWinningReservation(t *testing.T) {
	f := newConsumerFixture(t)
	a := f.account()
	latestGrant(t, f, a, true)
	tenant, err := f.g.tenant(t.Context(), f.team)
	require.NoError(t, err)
	d, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	d.Name = "Second publication"
	_, err = tenant.backend.SaveDraft(d)
	require.NoError(t, err)
	_, err = tenant.backend.Publish("main")
	require.NoError(t, err)
	f.g.ConsumerStore = latestRaceStore{f.g.ConsumerStore}
	id := assertLatestRun(
		t,
		f.call("POST", "/api/v1/runs", a.ClientID, "racing-key", latestStartBody()),
		1,
	)
	var input model.RunInput
	_, err = f.g.ConsumerStore.Read(t.Context(), "payload_"+id, &input)
	require.NoError(t, err)
	require.Equal(t, 1, input.Definition.Version)
	require.NotEqual(t, d.Name, input.Definition.Name)
	record, err := tenant.backend.GetRun(id)
	require.NoError(t, err)
	require.Equal(t, 1, record.DefinitionVersion)
}
