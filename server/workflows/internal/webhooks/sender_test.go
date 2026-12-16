package webhooks

import (
	"context"
	"github.com/google/uuid"
	"github.com/itsneel/runloom/workflows/internal/store"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/stretchr/testify/require"
)

type localTLS struct{ srv *httptest.Server }

func (l localTLS) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	copy.URL, _ = url.Parse(l.srv.URL)
	return l.srv.Client().Transport.RoundTrip(copy)
}

func TestWebhookSignedHTTPSDelivery(t *testing.T) {
	file := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(file, make([]byte, 32), 0600))
	v, e := access.NewSecretVault(nil, file)
	require.NoError(t, e)
	target := Target{Destination: Destination{Name: "Finance", ID: "wh_test", Status: "active", URL: "https://example.org/events"}}
	_, e = target.Rotate(v, "team", "", 0)
	require.NoError(t, e)
	key, e := v.OpenWebhook("team", target.ID, target.Key)
	require.NoError(t, e)
	msg := Message{Team: "team", Event: "run.completed", Attempt: 1, ID: "event", Delivery: "delivery", Body: []byte(`{"status": "completed"}`)}
	for _, code := range []int{204, 302, 400, 401, 410, 429, 503} {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if string(b) != string(msg.Body) || r.Header.Get("Webhook-Signature") != sign(key, "event", r.Header.Get("Webhook-Timestamp"), b) || r.Header.Get("Idempotency-Key") != "delivery" {
				t.Error("invalid signed request")
			}
			w.Header().Set("Retry-After", "10")
			w.WriteHeader(code)
			_, _ = w.Write([]byte("sensitive"))
		}))
		sender := Sender{Vault: v, transport: localTLS{ts}}
		msg.URL = target.URL
		result := sender.Send(context.Background(), target, msg)
		ts.Close()
		require.Equal(t, code, result.Status)
		require.Equal(t, code == 429 || code == 503, result.Retry)
		require.NotContains(t, result.Error, "sensitive")
		if result.Retry {
			require.Equal(t, 10, result.RetryAfter)
		}
	}
}

func TestWebhookTemporalHTTPS(t *testing.T) {
	addr := os.Getenv("RUNLOOM_WEBHOOK_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("isolated Temporal development server required")
	}
	id := uuid.NewString()
	t.Setenv("RUNLOOM_WEBHOOK_OPTIONS", `{"taskQueue":"`+id+`","initialRetrySeconds":1}`)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, err)
	defer c.Close()
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	file := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(file, make([]byte, 32), 0600))
	v, e := access.NewSecretVault(nil, file)
	require.NoError(t, e)
	target := Target{Destination: Destination{Name: "Finance", ID: "wh_test", Status: "active", URL: "https://example.org/events"}}
	_, e = target.Rotate(v, id, "", 0)
	require.NoError(t, e)
	key, e := v.OpenWebhook(id, target.ID, target.Key)
	require.NoError(t, e)
	require.NoError(t, Save(ctx, b, map[string]Target{target.ID: target}, 0))
	j := Job{Team: id, At: time.Now(), EventID: "evt", RunID: id, Event: "run.completed", Destination: target.ID, Subscription: "test", Body: []byte(`{"done":true}`)}
	var hits atomic.Int32
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get("Webhook-Signature") != sign(key, j.EventID, r.Header.Get("Webhook-Timestamp"), raw) || r.Header.Get("Idempotency-Key") != j.ID() {
			t.Error("incorrect signature or delivery ID")
		}
		if hits.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer ts.Close()
	a := &Activities{Client: c, Open: func(context.Context, string) (store.Backend, error) { return b, nil }, Sender: &Sender{Vault: v, transport: localTLS{ts}}}
	w := worker.New(c, id, worker.Options{})
	Register(w, a)
	require.NoError(t, w.Start())
	defer w.Stop()
	require.NoError(t, a.Launch(ctx, j))
	require.NoError(t, c.GetWorkflow(ctx, j.Key(), "").Get(ctx, nil))
	d, _, _, err := a.Read(ctx, b, Ref{id, j.Key()})
	require.NoError(t, err)
	require.Equal(t, "delivered", d.Status)
	require.Len(t, d.Attempts, 3)
	require.Equal(t, int32(3), hits.Load())
}
