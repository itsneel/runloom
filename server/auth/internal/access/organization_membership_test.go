package access

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOneOrganizationFamily(t *testing.T) {
	ctx := t.Context()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	defer repo.Close(ctx)
	d := &Directory{Repo: repo}
	owner := User{ID: "owner", Email: "owner@example.test"}
	other := User{ID: "other", Email: "other@example.test"}
	enableOpenCreation(t, d.Repo)
	root, err := d.CreateOrg(ctx, owner, "Family A")
	require.NoError(t, err)
	foreign, err := d.CreateOrg(ctx, other, "Family B")
	require.NoError(t, err)
	_, err = d.CreateOrg(ctx, owner, "Second root")
	require.ErrorContains(t, err, "one organization family")
	child, err := d.CreateOrganization(ctx, owner, "Child", root)
	require.NoError(t, err)
	require.ErrorContains(
		t,
		d.SetMember(ctx, other, foreign, "", owner.Email, "member", false),
		"one organization family",
	)
	pending := User{ID: "pending", Email: "pending@example.test"}
	require.NoError(t, d.SetMember(ctx, owner, child, "", pending.Email, "member", false))
	require.ErrorContains(
		t,
		d.SetMember(ctx, other, foreign, "", pending.Email, "member", false),
		"one organization family",
	)
	_, err = d.CreateOrg(ctx, pending, "Invitation bypass")
	require.ErrorContains(t, err, "one organization family")
	state, err := d.Bind(ctx, pending)
	require.NoError(t, err)
	require.Equal(t, "member", OrgRole(state, child, pending.ID))
	require.Empty(t, OrgRole(state, root, pending.ID), "child membership grants no parent access")
	require.False(t, CanCreateRootOrganization(state, pending))
	require.False(t, CanCreateRootOrganization(state, owner))
	require.NoError(t, d.SetMember(ctx, owner, root, "", pending.Email, "member", false))
	state, err = d.Bind(ctx, pending)
	require.NoError(t, err)
	require.Equal(t, "member", OrgRole(state, root, pending.ID))
	require.NoError(t, d.SetMember(ctx, owner, root, "", pending.Email, "", true))
	require.ErrorContains(
		t,
		d.SetMember(ctx, other, foreign, "", pending.Email, "member", false),
		"one organization family",
	)
	require.NoError(t, d.SetMember(ctx, owner, child, "", pending.Email, "", true))
	require.NoError(t, d.SetMember(ctx, other, foreign, "", pending.Email, "member", false))
}

func TestConcurrentFirstOrganizationsShareOneFamily(t *testing.T) {
	repo, err := Open(t.Context(), "file", "", "", t.TempDir())
	require.NoError(t, err)
	defer repo.Close(t.Context())
	d := &Directory{Repo: repo}
	owner := User{ID: "owner", Email: "owner@example.test"}
	enableOpenCreation(t, d.Repo)
	var results [2]error
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) { defer wg.Done(); _, results[i] = d.CreateOrg(t.Context(), owner, "Root") }(
			i,
		)
	}
	wg.Wait()
	count := 0
	for _, err := range results {
		if err == nil {
			count++
		} else {
			require.ErrorContains(t, err, "one organization family")
		}
	}
	require.Equal(t, 1, count)
}

func TestFamilyValidationCoversSubjectChangesAndAllowsRepair(t *testing.T) {
	previous := NewState()
	previous.Orgs["a"] = Organization{
		ID: "a",
		Members: map[string]Member{
			"old@example.test": {Email: "old@example.test", UserID: "same", Role: "owner"},
		},
	}
	previous.Orgs["b"] = Organization{
		ID:      "b",
		Members: map[string]Member{"new@example.test": {Email: "new@example.test", Role: "member"}},
	}
	next := NewState()
	for id, org := range previous.Orgs {
		next.Orgs[id] = org
	}
	next.Orgs["b"] = Organization{
		ID: "b",
		Members: map[string]Member{
			"new@example.test": {Email: "new@example.test", UserID: "same", Role: "member"},
		},
	}
	require.ErrorContains(
		t,
		validateOrganizationMembershipChanges(previous, next),
		"one organization family",
		"verified subject cannot use a changed email to join another family",
	)
	repaired := NewState()
	repaired.Orgs["a"] = next.Orgs["a"]
	repaired.Orgs["b"] = Organization{ID: "b", Members: map[string]Member{}}
	require.NoError(t, validateOrganizationMembershipChanges(next, repaired))
}

func TestOrganizationTeamLimit(t *testing.T) {
	const key = "RUNLOOM_MAX_TEAMS_PER_ORGANIZATION"
	t.Setenv(key, "")
	ctx := t.Context()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	defer func() { require.NoError(t, repo.Close(ctx)) }()
	enableOpenCreation(t, repo)
	d := &Directory{Repo: repo}
	owner := User{ID: "owner", Email: "owner@example.test"}
	root, err := d.CreateOrg(ctx, owner, "Root")
	require.NoError(t, err)
	for _, name := range []string{"Finance", "Engineering", "Support"} {
		_, err = d.CreateTeam(ctx, owner, root, name)
		require.NoError(t, err)
	}
	// General and three additional teams leave exactly one slot.
	results := make(chan error, 2)
	for _, name := range []string{"Sales", "Operations"} {
		go func() {
			_, err := d.CreateTeam(ctx, owner, root, name)
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorContains(t, second, "maximum 5")
	child, err := d.CreateOrganization(ctx, owner, "Child", root)
	require.NoError(t, err)
	_, err = d.CreateTeam(ctx, owner, child, "Sales")
	require.NoError(t, err)
	t.Setenv(key, "6")
	id, err := d.CreateTeam(ctx, owner, root, "Legal")
	require.NoError(t, err)
	t.Setenv(key, "1")
	require.NoError(t, d.RenameTeam(ctx, owner, root, id, "Counsel"))
	_, err = d.CreateTeam(ctx, owner, root, "Another")
	require.ErrorContains(t, err, "maximum 1")
	s, _, err := repo.Read(ctx)
	require.NoError(t, err)
	require.Len(t, s.Orgs[root].Teams, 6)
	require.Equal(t, "Counsel", s.Orgs[root].Teams[id].Name)
}

func enableOpenCreation(t *testing.T, repo Repository) {
	t.Helper()
	d := Directory{Repo: repo}
	require.NoError(t, d.Update(t.Context(), func(s *State) error {
		s.CreationPolicy = CreationOpen
		return nil
	}))
}
