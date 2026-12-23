package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/filenode"
)

func TestPlatformStorageIsolationAndDefaults(t *testing.T) {
	f := newConsumerFixture(t)
	ctx := t.Context()
	request := func(method, path string, body any, status int) []byte {
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		r := httptest.NewRequest(method, "/api/v1/studio/"+path, bytes.NewReader(payload))
		r.Header.Set("Authorization", "Bearer admin")
		w := httptest.NewRecorder()
		f.g.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	request("GET", "platform-storage", nil, 403)
	require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
		s.PlatformRoles = map[string]string{"admin": "platform_admin"}
		return nil
	}))
	request("GET", "platform-storage", nil, 403)
	f.g.PlatformVerifier = testVerifier{"admin": {ID: "another-user"}}
	request("GET", "platform-storage", nil, 403)
	f.g.PlatformVerifier = testVerifier{}
	request("PUT", "platform-storage/example", nil, 403)
	f.g.PlatformVerifier = f.g.Verifier
	makeRecord := func(team string) access.StoredStorageConnection {
		return access.StoredStorageConnection{
			TeamID: team,
			Connection: filenode.Connection{
				ID:        "platform-" + uuid.NewString(),
				Name:      "Files",
				Container: "example-bucket",
				Provider:  "s3",
				Region:    "us-east-1",
				Prefix:    "reports",
			},
		}
	}
	save := func(c access.StoredStorageConnection, status int) {
		request("PUT", "platform-storage/"+c.Connection.ID, c, status)
	}
	global := makeRecord("")
	save(global, 200)
	save(makeRecord(""), 400)
	other, err := f.directory.CreateTeam(
		ctx,
		access.User{ID: "admin", Email: "admin@example.test"},
		f.org,
		"New team",
	)
	require.NoError(t, err)
	a := makeRecord(f.team)
	save(a, 400) // Cannot assign the shared root to one team.
	a.Connection.Container = "assigned-bucket"
	a.Default = true
	save(a, 200)
	b := makeRecord(f.team)
	b.Connection.Container = "source-bucket"
	b.ExistingFiles = true
	save(b, 200)
	list := func(team string) ([]storageListItem, string) {
		var data struct {
			Items   []storageListItem
			Default string `json:"default_id"`
		}
		require.NoError(
			t,
			json.Unmarshal(
				request("GET", "orgs/"+f.org+"/teams/"+team+"/storage-connections", nil, 200),
				&data,
			),
		)
		return data.Items, data.Default
	}
	aa, pref := list(f.team)
	require.Len(t, aa, 3)
	require.Equal(t, a.Connection.ID, pref)
	bb, pref := list(other)
	require.Len(t, bb, 1)
	require.Equal(t, global.Connection.ID, pref)
	require.Equal(t, "reports/"+other, bb[0].Prefix)
	forged := a.Connection
	base := "orgs/" + f.org + "/teams/" + f.team + "/storage-connections/"
	request("PUT", base+a.Connection.ID, forged, 403)
	request("DELETE", base+a.Connection.ID, nil, 403)
	request(
		"PUT",
		"platform-storage/"+a.Connection.ID,
		access.StoredStorageConnection{TeamID: other, Connection: a.Connection},
		400,
	)
	saved, _, err := f.directory.Repo.Module("secrets").ReadOwned(ctx)
	require.NoError(t, err)
	run := uuid.NewString()
	for _, team := range []string{f.team, other} {
		c, ok := saved.ResolveStorage(team, global.Connection.ID)
		require.True(t, ok)
		scoped, err := c.Connection.ForRun(run)
		require.NoError(t, err)
		require.Equal(t, "reports/"+team+"/"+run, scoped.Prefix)
		require.NoError(t, scoped.AuthorizeIdentity(team))
	}
	src, ok := saved.ResolveStorage(f.team, b.Connection.ID)
	require.True(t, ok)
	scoped, err := src.Connection.ForRun(run)
	require.NoError(t, err)
	require.Equal(t, "reports", scoped.Prefix)
	_, ok = saved.ResolveStorage(other, b.Connection.ID)
	require.False(t, ok)
	a.Disabled = true
	save(a, 200)
	aa, pref = list(f.team)
	require.Len(t, aa, 2)
	require.Equal(t, global.Connection.ID, pref)
	saved, _, err = f.directory.Repo.Module("secrets").ReadOwned(ctx)
	require.NoError(t, err)
	_, ok = saved.ResolveStorage(f.team, a.Connection.ID)
	require.False(t, ok)
}
