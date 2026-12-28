package services

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/serviceerror"
	ws "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/api"
	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/tenancy"
)

type (
	purgeCluster   struct{ client.Client }
	missingService struct{ ws.WorkflowServiceClient }
)

func TestOrganizationPurgeBoundary(t *testing.T) {
	h := &Internal{Role: "workflows", Trust: purgeTrust()}
	const flag = "RUNLOOM_ORGANIZATION_DELETION_ENABLED"
	t.Setenv(flag, "false")
	require.Equal(t, 403, purgeRequest(h, "auth", "{}").Code)
	t.Setenv(flag, "true")
	require.Equal(t, 401, purgeRequest(h, "unknown", "{}").Code)
	require.Equal(t, 403, purgeRequest(h, "management", "{}").Code)
	const org = `"org_id":"00000000-0000-4000-8000-000000000001"`
	for _, body := range []string{
		"{}",
		`{"org_id":"00000000-0000-0000-0000-000000000000"}`,
		`{` + org + `,"team_ids":["../"]}`,
		`{` + org + `,"account_ids":["runloom-sa-../"]}`,
		`{` + org + `,"team_ids":["00000000-0000-4000-8000-00000000000A"]}`,
	} {
		require.Equal(t, 400, purgeRequest(h, "auth", body).Code)
	}
	h.Role = "management"
	require.Equal(t, 404, purgeRequest(h, "auth", "{}").Code)
}

func (purgeCluster) WorkflowService() ws.WorkflowServiceClient { return missingService{} }

func (missingService) DescribeNamespace(
	_ context.Context,
	r *ws.DescribeNamespaceRequest,
	_ ...grpc.CallOption,
) (*ws.DescribeNamespaceResponse, error) {
	return nil, serviceerror.NewNamespaceNotFound(r.Namespace)
}

func TestOrganizationPurgeIsScopedAndRetryable(t *testing.T) {
	t.Setenv("RUNLOOM_ORGANIZATION_DELETION_ENABLED", "true")
	ctx := t.Context()
	root := t.TempDir()
	base, err := store.New(root)
	require.NoError(t, err)
	repo, err := access.Open(ctx, "file", "", "", root)
	require.NoError(t, err)
	ledger, err := consumer.Open(ctx, "file", "", "", root)
	require.NoError(t, err)
	pool, err := tenancy.New(
		purgeCluster{},
		config.Settings{TemporalNamespacePrefix: "test", TemporalRetentionDays: 1},
	)
	require.NoError(t, err)
	directory := &access.Directory{Repo: repo}
	gateway := &api.Gateway{
		Base:          api.New(base, nil, "test"),
		ConsumerStore: ledger,
		Directory:     directory,
	}
	h := &Internal{
		Role:       "workflows",
		Trust:      purgeTrust(),
		Namespaces: pool,
		Directory:  directory,
		Gateway:    gateway,
		Root:       base,
	}
	org, otherOrg := uuid.NewString(), uuid.NewString()
	team, other := uuid.NewString(), uuid.NewString()
	require.NoError(t, directory.Update(ctx, func(s *access.State) error {
		s.Orgs[otherOrg] = access.Organization{
			ID:    otherOrg,
			Teams: map[string]access.Team{other: {ID: other}},
		}
		return nil
	}))
	require.NoError(t, directory.UpdateModule(ctx, "secrets", func(s *access.State) error {
		s.Secrets = map[string]access.StoredSecret{
			"secret": {TeamID: team},
			"kept":   {TeamID: other},
		}
		s.Connections = map[string]access.StoredConnection{"connection": {TeamID: team}}
		s.StorageConnections = map[string]access.StoredStorageConnection{
			"storage": {TeamID: team},
			"global":  {PlatformManaged: true},
		}
		s.Events = []access.Event{{OrgID: org}, {OrgID: otherOrg}}
		return nil
	}))
	for _, id := range []string{team, other} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "teams", id), 0o700))
	}
	body := func(id string) string {
		return fmt.Sprintf(`{"org_id":%q,"team_ids":[%q],"account_ids":[]}`, org, id)
	}
	require.Equal(t, 403, purgeRequest(h, "auth", body(other)).Code)
	require.DirExists(t, filepath.Join(root, "teams", team))
	for range 2 {
		res := purgeRequest(h, "auth", body(team))
		require.Equal(t, 200, res.Code)
		require.JSONEq(t, "{}", res.Body.String())
	}
	require.NoDirExists(t, filepath.Join(root, "teams", team))
	require.DirExists(t, filepath.Join(root, "teams", other))
	state, _, err := repo.Module("secrets").ReadOwned(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]access.StoredSecret{"kept": {TeamID: other}}, state.Secrets)
	require.Empty(t, state.Connections)
	require.Len(t, state.StorageConnections, 1)
	require.Contains(t, state.StorageConnections, "global")
	require.Equal(t, []access.Event{{OrgID: otherOrg}}, state.Events)
}

func TestInternalTeamLookupCannotRecreateDeletedStorage(t *testing.T) {
	ctx := t.Context()
	t.Setenv("RUNLOOM_ORGANIZATION_DELETION_ENABLED", "true")
	root := t.TempDir()
	db, err := access.Open(ctx, "file", "", "", root)
	require.NoError(t, err)
	directory := &access.Directory{Repo: db}
	org, team, deleted := uuid.NewString(), uuid.NewString(), uuid.NewString()
	require.NoError(t, directory.Update(ctx, func(s *access.State) error {
		s.Orgs[org] = access.Organization{ID: org, Teams: map[string]access.Team{team: {ID: team}}}
		return nil
	}))
	h := &Internal{
		Role: "workflows", Directory: directory, Trust: purgeTrust(),
		OpenTeam: func(r *http.Request, id string) (store.Backend, func(), error) {
			b, e := store.OpenTeam(r.Context(), "file", "", "", root, id)
			return b, func() {}, e
		},
	}
	for _, id := range []string{deleted, team} {
		path := "/internal/v1/teams/" + id + "/definition/list"
		r := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader("{}"))
		r.Header.Set("X-Runloom-Service", "management")
		r.Header.Set("Authorization", "Bearer test-management")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if id == deleted {
			require.Equal(t, 404, w.Code)
			require.NoDirExists(t, filepath.Join(root, "teams", id))
		} else {
			require.Equal(t, 200, w.Code)
			require.DirExists(t, filepath.Join(root, "teams", id))
		}
	}
}

func purgeRequest(h *Internal, caller, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(
		context.Background(),
		"POST",
		"/internal/v1/organization-purge",
		strings.NewReader(body),
	)
	r.Header.Set("X-Runloom-Service", caller)
	r.Header.Set("Authorization", "Bearer test-"+caller)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func purgeTrust() Trust {
	return Trust{
		"auth":       fmt.Sprintf("%x", sha256.Sum256([]byte("test-auth"))),
		"management": fmt.Sprintf("%x", sha256.Sum256([]byte("test-management"))),
	}
}
