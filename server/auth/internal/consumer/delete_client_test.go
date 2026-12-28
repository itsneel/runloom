package consumer

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeleteClientRecoversIncompleteProvisioningAndRejectsMismatchedIDs(t *testing.T) {
	var deleted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /realms/test/protocol/openid-connect/token":
			if _, err := w.Write([]byte(`{"access_token":"fake"}`)); err != nil {
				t.Error(err)
			}
		case "GET /admin/realms/test/clients":
			if r.URL.Query().Get("clientId") != "runloom-sa-test" {
				http.Error(w, "wrong client", http.StatusBadRequest)
				return
			}
			if deleted.Load() {
				if _, err := w.Write([]byte("[]")); err != nil {
					t.Error(err)
				}
				return
			}
			if _, err := w.Write(
				[]byte(`[{"clientId":"runloom-sa-test","id":"native"}]`),
			); err != nil {
				t.Error(err)
			}
		case "DELETE /admin/realms/test/clients/native":
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	k := &Keycloak{
		BaseURL:    server.URL,
		Realm:      "test",
		SecretFile: filepath.Join(t.TempDir(), "test"),
	}
	require.NoError(t, os.WriteFile(k.SecretFile, []byte("fake"), 0o600))
	a := Account{ClientID: "runloom-sa-test", ProviderID: "wrong"}
	require.Error(t, k.DeleteClient(t.Context(), a))
	require.False(t, deleted.Load())
	a.ProviderID = ""
	require.NoError(t, k.DeleteClient(t.Context(), a))
	require.True(t, deleted.Load())
	require.NoError(t, k.DeleteClient(t.Context(), a))
}

func TestDeleteClientRejectsRenamedNativeIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body string
		switch r.Method + " " + r.URL.Path {
		case "POST /realms/test/protocol/openid-connect/token":
			body = `{"access_token":"fake"}`
		case "GET /admin/realms/test/clients":
			body = "[]"
		case "GET /admin/realms/test/clients/native":
			body = `{"id":"native","clientId":"renamed"}`
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	k := &Keycloak{
		BaseURL:    server.URL,
		Realm:      "test",
		SecretFile: filepath.Join(t.TempDir(), "test"),
	}
	require.NoError(t, os.WriteFile(k.SecretFile, []byte("fake"), 0o600))
	a := Account{ClientID: "runloom-sa-test", ProviderID: "native"}
	require.ErrorContains(t, k.DeleteClient(t.Context(), a), "identity mismatch")
}
