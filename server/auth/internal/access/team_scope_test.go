package access

import "testing"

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
