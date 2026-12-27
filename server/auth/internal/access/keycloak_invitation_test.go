package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPrepareTeamInvite(t *testing.T) {
	for _, tc := range []struct {
		name, users string
		createCode  int
		wantError   bool
	}{
		{"new", "[]", 201, false},
		{"existing", `[{"email":"member@example.org"}]`, 0, false},
		{"conflict without matching account", "[]", 409, true},
		{"provider unavailable", "[]", 503, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const email = "member@example.org"
			var created map[string]any
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/admin/realms/runloom/users" {
					http.NotFound(w, r)
					return
				}
				if r.Method == http.MethodGet && r.URL.Query().Get("email") == email &&
					r.URL.Query().Get("exact") == "true" {
					if _, err := w.Write([]byte(tc.users)); err != nil {
						t.Errorf("write users: %v", err)
					}
					return
				}
				if r.Method != http.MethodPost || tc.createCode == 0 {
					http.Error(w, "unexpected write", 400)
					return
				}
				if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
					http.Error(w, "invalid user", http.StatusBadRequest)
					return
				}
				w.WriteHeader(tc.createCode)
			}))
			k := &KeycloakDirectory{
				BaseURL: s.URL, Realm: "runloom", token: "test", expires: time.Now().Add(time.Hour),
			}
			err := k.PrepareTeamInvite(t.Context(), email)
			s.Close()
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if tc.createCode == 0 {
				require.Nil(t, created)
				return
			}
			require.Equal(t, map[string]any{
				"email": email, "username": email, "enabled": true, "emailVerified": false,
				"requiredActions": []any{"VERIFY_EMAIL", "UPDATE_PASSWORD"},
			}, created)
		})
	}
}
