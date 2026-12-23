package access

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestReviewEnrollmentKeepsStudioRolesIndependent(t *testing.T) {
	ctx := context.Background()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close(ctx)
	d := Directory{Repo: repo}
	owner := User{ID: "owner", Email: "owner@example.org"}
	reviewer := User{ID: "reviewer", Email: "reviewer@example.org"}
	manager := User{ID: "manager", Email: "manager@example.org"}
	_, err = d.Bind(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	enableOpenCreation(t, d.Repo)
	org, err := d.CreateOrg(ctx, owner, "Operations")
	if err != nil {
		t.Fatal(err)
	}
	team, err := d.CreateTeam(ctx, owner, org, "Claims")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Update(
		ctx,
		func(s *State) error {
			_, err := ChangeReviewGroup(s, owner, org, team, "", "Claims", nil)
			return err
		},
	); err != nil {
		t.Fatal(err)
	}
	run := func(u User, op string, rows []ReviewMember) ([]ReviewChange, error) {
		var changes []ReviewChange
		scope := ""
		if u == owner {
			scope = org
		}
		err := d.Update(ctx, func(s *State) error {
			var err error
			_, changes, err = ManageReview(s, u, scope, team, op, rows)
			return err
		})
		return changes, err
	}
	rows, err := ParseReviewCSV(
		"email,role,group\n" +
			"reviewer@example.org,reviewer,claims\n" +
			"manager@example.org,review_manager,claims\n" +
			"reviewer@example.org,reviewer,claims\n",
	)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	changes, err := run(owner, "preview", rows)
	if err != nil || len(changes) != 2 {
		t.Fatal(changes, err)
	}
	state, _, _ := repo.Read(ctx)
	if len(state.Orgs[org].Teams[team].Reviewers) != 1 {
		t.Fatal("preview changed roster")
	}
	for _, want := range []string{"added", "unchanged"} {
		changes, err = run(owner, "import", rows)
		if err != nil || changes[0].Action != want {
			t.Fatal(changes, err)
		}
	}
	for _, u := range []User{reviewer, manager} {
		if err = d.BindReview(ctx, u); err != nil {
			t.Fatal(err)
		}
		if _, err = d.Bind(ctx, u); !errors.Is(err, ErrForbidden) {
			t.Fatalf("review-only user admitted to Studio: %v", err)
		}
	}
	if _, err = run(reviewer, "list", nil); !errors.Is(err, ErrForbidden) {
		t.Fatal("reviewer read roster")
	}
	if _, err = run(manager, "import", []ReviewMember{rows[1]}); !errors.Is(err, ErrForbidden) {
		t.Fatal("manager changed manager role")
	}
	if _, err = run(manager, "list", nil); err != nil {
		t.Fatal(err)
	}
	if err = d.SetMember(ctx, owner, org, "", reviewer.Email, "member", false); err != nil {
		t.Fatal(err)
	}
	if err = d.SetMember(ctx, owner, org, team, reviewer.Email, "editor", false); err != nil {
		t.Fatal(err)
	}
	state, err = d.Bind(ctx, reviewer)
	if err != nil {
		t.Fatal(err)
	}
	_, role := TeamRole(state, team, reviewer.ID)
	if role != "editor" || len(ReviewTeams(state, reviewer)) != 1 {
		t.Fatalf("lost independently granted role: %s", role)
	}
	if _, err = run(manager, "remove", rows[:1]); err != nil {
		t.Fatal(err)
	}
	state, err = d.Bind(ctx, reviewer)
	if err != nil || len(ReviewTeams(state, reviewer)) != 0 {
		t.Fatal("removed reviewer retained review access", err)
	}
	_, role = TeamRole(state, team, reviewer.ID)
	if role != "editor" {
		t.Fatal("removal revoked Studio role")
	}
}

func TestGroupCreatorKeepsBothGroupsAndPreviewDoesNotEnroll(t *testing.T) {
	ctx := t.Context()
	repo, err := Open(ctx, "file", "", "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close(ctx)
	d := Directory{Repo: repo}
	u := User{ID: "owner", Email: "owner@example.org"}
	if _, err = d.Bind(ctx, u); err != nil {
		t.Fatal(err)
	}
	enableOpenCreation(t, d.Repo)
	org, err := d.CreateOrg(ctx, u, "Example")
	if err != nil {
		t.Fatal(err)
	}
	team, err := d.CreateTeam(ctx, u, org, "Review")
	if err != nil {
		t.Fatal(err)
	}
	update := func(op, group string) {
		t.Helper()
		row, err := NewReviewMember(group+"@example.org", "reviewer", group)
		if err != nil {
			t.Fatal(err)
		}
		err = d.Update(
			ctx,
			func(s *State) error {
				_, _, err := ManageReview(s, u, org, team, op, []ReviewMember{row})
				return err
			},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		s, _, err := repo.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := s.Orgs[org].Teams[team].Reviewers[u.Email]
		if !slices.Equal(m.Groups(), want) ||
			len(want) > 0 && (m.Subject != u.ID || m.Role != "reviewer") {
			t.Fatalf("unexpected creator membership: %+v", m)
		}
	}
	create := func(name string) {
		if err := d.Update(
			ctx,
			func(s *State) error {
				_, err := ChangeReviewGroup(s, u, org, team, "", name, nil)
				return err
			},
		); err != nil {
			t.Fatal(err)
		}
	}
	check()
	create("Finance")
	update("preview", "finance")
	check("finance")
	update("add", "finance")
	check("finance")
	create("Billing")
	update("import", "billing")
	update("import", "billing")
	check("finance", "billing")
}

func TestLegacyReviewGroupsSurviveLastRemoval(t *testing.T) {
	u := User{ID: "editor", Email: "editor@example.test"}
	actor := Member{UserID: u.ID, Role: "editor"}
	row := ReviewMember{
		Email:            "legacy@example.test",
		Group:            "legacy-long-group-name",
		Role:             "reviewer",
		AdditionalGroups: []string{"secondary"},
	}
	s := NewState()
	s.Orgs["org"] = Organization{
		Members: map[string]Member{u.Email: {UserID: u.ID, Role: "member"}},
		Teams: map[string]Team{
			"team": {
				ID:        "team",
				Members:   map[string]Member{u.Email: actor},
				Reviewers: map[string]ReviewMember{row.Email: row},
			},
		},
	}
	get := func() Team { return s.Orgs["org"].Teams["team"] }
	if len(get().ReviewGroupList(false)) != 2 || get().ReviewGroups != nil {
		t.Fatal("legacy group discovery must be read-only")
	}
	if _, _, err := ManageReview(&s, u, "org", "team", "remove", []ReviewMember{row}); err != nil {
		t.Fatal(err)
	}
	if len(get().ReviewGroupList(false)) != 2 {
		t.Fatal("last removal deleted groups")
	}
	if _, err := ChangeReviewGroup(&s, u, "org", "team", row.Group, "New_Name", nil); err == nil {
		t.Fatal("invalid rename accepted")
	}
	group, err := ChangeReviewGroup(&s, u, "org", "team", row.Group, "Claims 1", nil)
	if err != nil || group.ID != row.Group {
		t.Fatal("rename changed the workflow target", group, err)
	}
	if _, _, err := ManageReview(&s, u, "org", "team", "add", []ReviewMember{row}); err != nil {
		t.Fatal(err)
	}
	archived := true
	if _, err := ChangeReviewGroup(&s, u, "org", "team", "secondary", "", &archived); err != nil {
		t.Fatal(err)
	}
	if len(get().ReviewGroupList(false)) != 1 || len(get().Reviewers[row.Email].Groups()) != 2 {
		t.Fatal("archive must preserve prior assignments and hide the group")
	}
}
