package access

import (
	"testing"

	"github.com/itsneel/runloom/workflows/internal/configaccess"
)

func TestUniqueTeamScope(t *testing.T) {
	members := map[string]Member{"member": {UserID: "user", Role: "owner"}}
	org := Organization{
		ID:      "one",
		Members: members,
		Teams:   map[string]Team{"general": {ID: "general"}},
	}
	state := State{Orgs: map[string]Organization{"one": org}}
	if owner, role := TeamRole(state, "general", "user"); owner != "one" || role != "admin" {
		t.Fatal("owner lost access")
	}
	state.Orgs["two"] = Organization{ID: "two", Teams: org.Teams, Members: members}
	if owner, role := TeamRole(state, "general", "user"); owner != "" || role != "" {
		t.Fatal("ambiguous team accepted")
	}
	delete(state.Orgs, "two")
	org.Teams["general"] = Team{ID: "other"}
	if _, role := TeamRole(state, "general", "user"); role != "" {
		t.Fatal("inconsistent team accepted")
	}
}

func TestConfigurationRequiresUniqueTeamOwner(t *testing.T) {
	grant := configaccess.Grant{Actor: "machine", Machine: true, Team: "team", Org: "one"}
	ctx := configaccess.With(t.Context(), grant)
	org := Organization{Teams: map[string]Team{"team": {ID: "team"}}}
	state := State{Orgs: map[string]Organization{"one": org}}
	if _, role := ConfigurationRole(ctx, state, "team", "machine"); role != "admin" {
		t.Fatal("valid machine scope lost")
	}
	state.Orgs["two"] = org
	if _, role := ConfigurationRole(ctx, state, "team", "machine"); role != "" {
		t.Fatal("ambiguous machine scope accepted")
	}
}
