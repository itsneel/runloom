package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestCanvasLayoutRoundTrip(t *testing.T) {
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	s := New(b, &documentedClient{}, "test")
	defer s.Close()
	body := `{"schema_version":"1.0","id":"canvas","name":"Canvas","steps":[{"id":"echo",` +
		`"type":"activity","activity":"runloom.echo"}],"layout":{"notes":[{"id":"tip",` +
		`"title":"Read me","color":"amber","body":"**hello**","pin":"echo",` +
		`"position":{"x":0,"y":-200},"width":250,"height":140}],` +
		`"sections":[{"id":"group","title":"Group","color":"mint","members":["echo"],` +
		`"collapsed":true}],"positions":{"echo":{"x":-250.5,"y":425},"@trigger":{"x":0,` +
		`"y":0}}}}`
	w := httptest.NewRecorder()
	s.Handler().
		ServeHTTP(
			w,
			httptest.NewRequest("POST", "/api/v1/studio/definitions", strings.NewReader(body)),
		)
	require.Equal(t, 200, w.Code, w.Body.String())
	var saved model.Definition
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &saved))
	require.Equal(t, -250.5, saved.Layout.Positions["echo"].X)
	_, err = b.Publish("canvas")
	require.NoError(t, err)
	saved.Layout.Notes[0].Title = "Revised"
	saved.Layout.Positions["echo"] = model.CanvasPoint{X: 300, Y: 400}
	_, err = b.SaveDraft(saved)
	require.NoError(t, err)
	version := 1
	published, err := b.Get("canvas", &version)
	require.NoError(t, err)
	require.Equal(t, -250.5, published.Layout.Positions["echo"].X)
	require.Equal(t, "Read me", published.Layout.Notes[0].Title)
	require.True(t, published.Layout.Sections[0].Collapsed)
	in, err := s.prepareRun(httptest.NewRequest("POST", "/", nil), published, nil)
	require.NoError(t, err)
	require.Nil(t, in.Definition.Layout)
	require.NotNil(t, published.Layout)
	version = 0
	draft, err := b.Get("canvas", &version)
	require.NoError(t, err)
	require.Equal(t, "Revised", draft.Layout.Notes[0].Title)
	require.Equal(t, float64(300), draft.Layout.Positions["echo"].X)
	require.Equal(t, published.Steps, draft.Steps, "layout edits must not change execution")
	saved.Steps[0].ID = "renamed"
	detached, err := b.SaveDraft(saved)
	require.NoError(t, err)
	require.Empty(t, detached.Layout.Sections)
	require.Empty(t, detached.Layout.Notes[0].Pin)
	require.Equal(t, model.CanvasPoint{X: 300, Y: 200}, *detached.Layout.Notes[0].Position)
	for _, invalid := range []string{
		strings.Replace(body, `"width":250`, `"width":0`, 1),
		strings.Replace(body, `["echo"]`, `["echo","echo"]`, 1),
		strings.Replace(body, `"amber"`, `"bad"`, 1),
		strings.Replace(body, "-250.5", "100001", 1),
		strings.Replace(body, `"@trigger"`, `"invalid/key"`, 1),
	} {
		w := httptest.NewRecorder()
		s.Handler().
			ServeHTTP(
				w,
				httptest.NewRequest(
					"POST",
					"/api/v1/studio/definitions",
					strings.NewReader(invalid),
				),
			)
		require.Equal(t, 422, w.Code, w.Body.String())
	}
	for _, point := range []string{`{"x":null,"y":1}`, `{"y":1}`, `null`, `{"x":1,"y":2,"z":3}`} {
		invalid := strings.Replace(body, `{"x":-250.5,"y":425}`, point, 1)
		w := httptest.NewRecorder()
		s.Handler().
			ServeHTTP(
				w,
				httptest.NewRequest(
					"POST",
					"/api/v1/studio/definitions",
					strings.NewReader(invalid),
				),
			)
		require.Equal(t, 422, w.Code, w.Body.String())
	}
}
