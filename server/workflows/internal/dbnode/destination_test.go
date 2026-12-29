package dbnode

import "testing"

func TestConnectionExcludesInstallationHosts(t *testing.T) {
	t.Setenv("RUNLOOM_SELF_HTTP_HOSTS", `["studio.example.test"]`)
	n := Network{Allowed: []string{"studio.example.test:443"}}
	if n.Check("studio.example.test", 443, true) == nil {
		t.Fatal("installation hostname accepted")
	}
	if err := n.Check("db.example.test", 443, true); err != nil {
		t.Fatal(err)
	}
}
