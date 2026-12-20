package access

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestKeycloakPlatformBootstrapRequiresDirectStudioRole(t *testing.T) {
	const mapping = `{"clientMappings":{"studio":{"id":"studio-uuid","client":"studio",` +
		`"mappings":[{"name":"runloom-bootstrap-platform-admin","clientRole":true,` +
		`"containerId":"studio-uuid"}]}}}`
	for _, tc := range []struct {
		name, body string
		want, fail bool
	}{
		{"direct", mapping, true, false},
		{"absent", `{}`, false, false},
		{
			"realm role",
			`{"realmMappings":[{"name":"runloom-bootstrap-platform-admin"}]}`,
			false,
			false,
		},
		{"different client", strings.ReplaceAll(mapping, "studio", "provisioner"), false, false},
		{
			"wrong container",
			strings.Replace(mapping, `"containerId":"studio-uuid"`, `"containerId":"other"`, 1),
			false,
			false,
		},
		{
			"ordinary role",
			strings.Replace(mapping, platformBootstrapRole, "platform_admin", 1),
			false,
			false,
		},
		{"malformed", `{"clientMappings":`, false, true},
		{"denied", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet ||
						r.URL.RequestURI() != "/admin/realms/custom/users/user-id/role-mappings" ||
						r.Header.Get("Authorization") != "Bearer test-token" {
						t.Errorf("unexpected role lookup %s %s", r.Method, r.URL)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if tc.body == "" {
						http.Error(w, "private provider detail", http.StatusForbidden)
						return
					}
					fmt.Fprint(w, tc.body)
				}),
			)
			defer server.Close()
			k := &KeycloakDirectory{
				BaseURL:  server.URL,
				Realm:    "custom",
				ClientID: "provisioner",
				token:    "test-token",
				expires:  time.Now().Add(time.Minute),
			}
			ok, err := k.HasPlatformBootstrapRole(t.Context(), "user-id", "studio")
			if tc.fail {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "private provider detail")
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, ok)
		})
	}
}
