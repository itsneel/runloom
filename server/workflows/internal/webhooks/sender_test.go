package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
)

type localTLS struct{ srv *httptest.Server }

func (l localTLS) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	copy.URL, _ = url.Parse(l.srv.URL)
	return l.srv.Client().Transport.RoundTrip(copy)
}

func TestWebhookSignedHTTPSDelivery(t *testing.T) {
	file := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(file, make([]byte, 32), 0o600))
	v, e := access.NewSecretVault(nil, file)
	require.NoError(t, e)
	target := Target{
		Destination: Destination{
			Name:   "Finance",
			ID:     "wh_test",
			Status: "active",
			URL:    "https://example.org/events",
		},
	}
	_, e = target.Rotate(v, "team", "", 0)
	require.NoError(t, e)
	key, e := v.OpenWebhook("team", target.ID, target.Key)
	require.NoError(t, e)
	msg := Message{
		Team:     "team",
		Event:    "run.completed",
		Attempt:  1,
		ID:       "event",
		Delivery: "delivery",
		Body:     []byte(`{"status": "completed"}`),
	}
	t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", `["example.org"]`)
	msg.URL = target.URL
	// A valid signing key is never a substitute for receiver authentication.
	denied := (&Sender{Vault: v}).Send(t.Context(), target, msg)
	require.Equal(t, "invalid destination or credentials", denied.Error)
	t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", "[]")
	for _, code := range []int{204, 302, 400, 401, 410, 429, 503} {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if string(b) != string(msg.Body) ||
				r.Header.Get(
					"Webhook-Signature",
				) != sign(
					key,
					"event",
					r.Header.Get("Webhook-Timestamp"),
					b,
				) ||
				r.Header.Get("Idempotency-Key") != "delivery" {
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
	require.NoError(t, os.WriteFile(file, make([]byte, 32), 0o600))
	v, e := access.NewSecretVault(nil, file)
	require.NoError(t, e)
	target := Target{
		Destination: Destination{
			Name:   "Finance",
			ID:     "wh_test",
			Status: "active",
			URL:    "https://example.org/events",
		},
	}
	_, e = target.Rotate(v, id, "", 0)
	require.NoError(t, e)
	key, e := v.OpenWebhook(id, target.ID, target.Key)
	require.NoError(t, e)
	require.NoError(t, Save(ctx, b, map[string]Target{target.ID: target}, 0))
	j := Job{
		Team:         id,
		At:           time.Now(),
		EventID:      "evt",
		RunID:        id,
		Event:        "run.completed",
		Destination:  target.ID,
		Subscription: "test",
		Body:         []byte(`{"done":true}`),
	}
	var hits atomic.Int32
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get(
			"Webhook-Signature",
		) != sign(
			key,
			j.EventID,
			r.Header.Get("Webhook-Timestamp"),
			raw,
		) ||
			r.Header.Get("Idempotency-Key") != j.ID() {
			t.Error("incorrect signature or delivery ID")
		}
		if hits.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer ts.Close()
	a := &Activities{
		Client: c,
		Open:   func(context.Context, string) (store.Backend, error) { return b, nil },
		Sender: &Sender{Vault: v, transport: localTLS{ts}},
	}
	w := worker.New(c, id, worker.Options{})
	Register(w, a)
	require.NoError(t, w.Start())
	defer w.Stop()
	require.NoError(t, a.Launch(ctx, j))
	require.NoError(t, c.GetWorkflow(ctx, j.Key(), "").Get(ctx, nil))
	created, err := a.launch(ctx, j)
	require.NoError(t, err)
	require.False(t, created, "a previously delivered job must not count as reconciled")
	d, _, _, err := a.Read(ctx, b, Ref{id, j.Key()})
	require.NoError(t, err)
	require.Equal(t, "delivered", d.Status)
	require.Len(t, d.Attempts, 3)
	require.Equal(t, int32(3), hits.Load())
}

func TestSignedDeveloperDeliveryAndRevocation(t *testing.T) {
	file := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(file, make([]byte, 32), 0o600))
	vault, err := access.NewSecretVault(nil, file)
	require.NoError(t, err)
	var calls atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Webhook-Signature") == "" || r.Header.Get("X-Source") != "test" {
			t.Error("missing signature or header")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target := Target{
		Destination: Destination{
			ID:      "wh_test",
			Name:    "Test receiver",
			URL:     strings.Replace(receiver.URL, "127.0.0.1", "localhost", 1),
			Status:  "active",
			Headers: map[string]string{"X-Source": "test"},
		},
	}
	_, err = target.Rotate(vault, "team", "", 0)
	require.NoError(t, err)
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "false")
	require.Error(t, target.Validate())
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "true")
	require.NoError(t, target.Validate())
	msg, err := Resolve(target.Destination, nil)
	require.NoError(t, err)
	msg.Team = "team"
	msg.ID = "test"
	msg.Body = []byte("{}")
	sender := &Sender{Vault: vault}
	require.NotEmpty(t, sender.Send(t.Context(), target, msg).Error)
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "false")
	require.NotEmpty(t, sender.Send(t.Context(), target, msg).Error)
	require.Zero(t, calls.Load())
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "true")
	target.Auth = Auth{Type: "bearer", Secret: "token"}
	require.Error(t, target.Validate())
	target.Auth = Auth{Type: "oauth2", Username: "id", Secret: "secret", TokenURL: target.URL}
	target.URL = "https://example.org"
	require.Error(t, target.Validate())
}

func TestWebhookRejectsDuplicateAPIKeyHeader(t *testing.T) {
	d := Destination{
		Name:   "Finance",
		Status: "active",
		URL:    "https://example.org",
		Auth:   Auth{Type: "api_key", Header: "X-Key", Secret: "key"},
	}
	require.NoError(t, d.Validate())
	for _, name := range []string{"X-Key", "x-key"} {
		d.SecretHeaders = map[string]model.SecretHeader{name: {Secret: "another"}}
		require.ErrorContains(t, d.Validate(), "duplicates")
	}
}

func TestConfigurableSignatures(t *testing.T) {
	file := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(file, make([]byte, 32), 0o600))
	v, err := access.NewSecretVault(nil, file)
	require.NoError(t, err)
	target := Target{
		Destination: Destination{
			ID:      "wh_test",
			Name:    "Receiver",
			Status:  "active",
			URL:     "https://example.org/events",
			Signing: DefaultSigning(),
		},
	}
	secret, err := target.Rotate(v, "team", "", 0)
	require.NoError(t, err)
	msg := Message{
		Team:     "team",
		ID:       "evt_123",
		Event:    "run.completed",
		Attempt:  1,
		Delivery: "del_1",
		Body:     []byte("{ \"amount\": 500 }\n"),
		URL:      target.URL,
	}
	for _, content := range []string{"id_timestamp_body", "timestamp_body", "body"} {
		for _, encoding := range []string{"hex", "base64"} {
			s := target.Signing
			s.Content, s.Encoding = content, encoding
			if encoding == "base64" {
				s.Header = "X-Receiver-Sig"
				s.Prefix = ""
			} else {
				s.Header = "Webhook-Signature"
				s.Prefix = "sha256="
			}
			ts := httptest.NewTLSServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					raw, e := io.ReadAll(r.Body)
					if e != nil || string(raw) != string(msg.Body) {
						t.Error("body changed")
					}
					stamp := r.Header.Get("Webhook-Timestamp")
					parts := map[string]string{
						"id_timestamp_body": "evt_123." + stamp + ".",
						"timestamp_body":    stamp + ".",
						"body":              "",
					}
					h := hmac.New(sha256.New, []byte(secret))
					h.Write(append([]byte(parts[content]), raw...))
					want := base64.StdEncoding.EncodeToString(h.Sum(nil))
					if encoding == "hex" {
						want = "sha256=" + hex.EncodeToString(h.Sum(nil))
					}
					if stamp == "" || len(r.Header.Values(s.Header)) != 1 ||
						r.Header.Get(s.Header) != want ||
						(encoding == "base64" && r.Header.Get("Webhook-Signature") != "") {
						t.Errorf("incorrect signature for %s, %s", content, encoding)
					}
				}),
			)
			sender := Sender{Vault: v, transport: localTLS{ts}}
			result := sender.Send(t.Context(), target, msg)
			ts.Close()
			require.Equal(t, 200, result.Status)
		}
	}
	_, err = target.Rotate(v, "team", "", time.Hour)
	require.NoError(t, err)
	require.Empty(t, target.Previous)
	require.Zero(t, target.RotatingUntil)
}
