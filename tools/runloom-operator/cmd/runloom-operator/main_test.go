package main

import (
	"strings"
	"testing"
)

func TestRejectUnsafeOrIncompleteCommands(t *testing.T) {
	for _, cmd := range []string{
		"",
		"mtls-rotate",
		"tokens",
		"tokens bootstrap --prefix demo --release demo",
		"tokens bootstrap --mode typo --prefix demo --release demo",
		"tokens rotate --mode install",
		"tokens status --rotate-now",
		"tokens status --prefix ../bad",
		"certificates rotate",
		"certificates destroy",
	} {
		if err := run(strings.Fields(cmd)); err == nil {
			t.Errorf("accepted %q", cmd)
		}
	}
}

func TestVaultMigrateRequiresOfflineConfirmation(t *testing.T) {
	err := run([]string{"vault", "migrate", "--mode", "apply", "--database", "vault_test"})
	if err == nil || !strings.Contains(err.Error(), "--confirm-offline") {
		t.Fatalf("expected offline safeguard, got %v", err)
	}
}
