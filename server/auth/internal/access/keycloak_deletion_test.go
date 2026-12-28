package access

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKeycloakOrganizationDeletionHidesPendingAndResumesAfterPartialFailure(t *testing.T) {
	var childGone, rootGone, offline, changed, unmanaged atomic.Bool
	offline.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /admin/realms/test/organizations":
			orgs := []nativeOrganization{}
			if !rootGone.Load() {
				id := "root"
				if changed.Load() {
					id = "replacement"
				}
				alias := "runloom-" + id
				if unmanaged.Load() {
					alias = "foreign"
				}
				orgs = append(
					orgs,
					nativeOrganization{
						ID: "native-root", Alias: alias,
						Enabled:    true,
						Name:       "Root",
						Attributes: map[string][]string{"runloom.id": {id}},
					},
				)
			}
			if !childGone.Load() {
				orgs = append(
					orgs,
					nativeOrganization{
						ID: "native-child", Alias: "runloom-child",
						Name: "Child",
						Attributes: map[string][]string{
							"runloom.id":        {"child"},
							"runloom.parent_id": {"root"},
						},
					},
				)
			}
			assert.NoError(t, json.NewEncoder(w).Encode(orgs))
		case "GET /admin/realms/test/organizations/native-root/members":
			if _, err := w.Write([]byte("[]")); err != nil {
				t.Error(err)
			}
		case "DELETE /admin/realms/test/organizations/native-child":
			childGone.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case "DELETE /admin/realms/test/organizations/native-root":
			if offline.Load() {
				http.Error(w, "offline", http.StatusServiceUnavailable)
				return
			}
			rootGone.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx := t.Context()
	base, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	local := &Directory{Repo: base}
	require.NoError(t, local.Update(ctx, func(s *State) error {
		s.PlatformRoles["admin"] = PlatformAdmin
		s.OrganizationBindings = map[string]OrganizationBinding{
			"root":  {},
			"child": {Teams: map[string]Team{"team": {ID: "team"}}},
		}
		return nil
	}))
	provider := &KeycloakDirectory{
		BaseURL: server.URL,
		Realm:   "test",
		token:   "fake",
		expires: time.Now().Add(time.Minute),
	}
	d := &Directory{Repo: WithKeycloakOrganizations(base, provider)}
	before, _, err := d.Repo.ReadOwned(ctx)
	require.NoError(t, err)
	count, ok := before.CanDeleteOrganization("root")
	require.True(t, ok)
	require.Equal(t, 1, count)
	deletion, err := d.BeginOrganizationDeletion(ctx, "admin", "root", "purge")
	require.NoError(t, err)
	require.Len(t, deletion.Organizations, 2)
	require.Equal(t, []string{"team"}, deletion.Organizations[1].TeamIDs)
	require.False(t, childGone.Load())
	unmanaged.Store(true)
	require.ErrorIs(t, d.FinishOrganizationDeletion(ctx, "admin", "root"), ErrForbidden)
	require.False(t, childGone.Load())
	unmanaged.Store(false)
	require.Error(t, d.FinishOrganizationDeletion(ctx, "admin", "root"))
	require.True(t, childGone.Load())
	s, _, err := d.Repo.ReadOwned(ctx)
	require.NoError(t, err)
	require.Empty(t, s.Orgs)
	require.Contains(t, s.Deletions, "root")
	offline.Store(false)
	changed.Store(true)
	s, _, err = d.Repo.ReadOwned(ctx)
	require.NoError(t, err)
	require.Empty(t, s.Orgs)
	require.Error(t, d.FinishOrganizationDeletion(ctx, "admin", "root"))
	changed.Store(false)
	require.NoError(t, d.FinishOrganizationDeletion(ctx, "admin", "root"))
	require.True(t, rootGone.Load())
	s, _, err = base.ReadOwned(ctx)
	require.NoError(t, err)
	require.Empty(t, s.OrganizationBindings)
	require.Empty(t, s.Deletions)
}

func TestKeycloakOrganizationDeletionRejectsUnmanagedTargets(t *testing.T) {
	for _, id := range []string{"root", "child"} {
		for _, missing := range []string{"runloom.id", "alias"} {
			t.Run(id+"/"+missing, func(t *testing.T) {
				s := NewState()
				s.PlatformRoles["admin"] = PlatformAdmin
				s.Orgs["root"] = Organization{ID: "root"}
				s.Orgs["child"] = Organization{ID: "child", ParentID: "root"}
				s.native = map[string]nativeOrganization{}
				for key, o := range s.Orgs {
					native := nativeOrganization{
						ID:      key,
						Enabled: true,
						Alias:   "runloom-" + key,
						Attributes: map[string][]string{
							"runloom.id":        {key},
							"runloom.parent_id": {o.ParentID},
						},
					}
					if key == id {
						if missing == "alias" {
							native.Alias = "foreign"
						} else {
							delete(native.Attributes, "runloom.id")
						}
					}
					s.native[key] = native
				}
				s.indexNativeOrganizations(s.native)
				_, ok := s.CanDeleteOrganization("root")
				require.False(t, ok)
				_, err := s.freezeOrganization("admin", "root", "offboard")
				require.ErrorIs(t, err, ErrForbidden)
				require.Len(t, s.Orgs, 2)
				require.Empty(t, s.Deletions)
			})
		}
	}
}
