package recovery

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/itsneel/runloom/runloom-operator/internal/vault"
)

func TestGates(t *testing.T) {
	for _, args := range [][]string{
		{"recovery", "run"},
		{"users", "reset-passwords", "--namespace", "demo"},
		{"vault", "rotate", "--namespace", "demo", "--apply"},
		{"recovery", "run", "--apply", "--confirm", "wrong"},
	} {
		if Run(args) == nil {
			t.Fatal("accepted unsafe request", args)
		}
	}
}

func TestOfflineFailureResumesBeforeRestore(t *testing.T) {
	var calls []string
	done := map[string]bool{}
	actions := steps(true, true, true)
	fail := true
	run := func(step string) error {
		calls = append(calls, step)
		if step == "verify" && fail {
			return errors.New("bad ciphertext")
		}
		done[step] = true
		return nil
	}
	if sequence(actions, done, run) == nil || done["restore"] || done["email"] || done["exit"] {
		t.Fatal(calls)
	}
	fail = false
	if err := sequence(actions, done, run); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"enter",
		"reset",
		"prepare",
		"stage",
		"activate",
		"drain",
		"backup",
		"check",
		"apply",
		"verify",
		"verify",
		"restore",
		"validate",
		"email",
		"exit",
	}
	if !slices.Equal(calls, want) {
		t.Fatal(calls)
	}
}

func TestIndependentCommands(t *testing.T) {
	if !slices.Equal(steps(false, true, false), []string{"reset"}) {
		t.Fatal("unexpected email or cluster changes")
	}
	for _, s := range steps(true, false, false) {
		if s == "reset" || s == "email" {
			t.Fatal(s)
		}
	}
}

func TestReceiptsFailClosed(t *testing.T) {
	o := operation{dir: t.TempDir()}
	for _, bad := range []string{
		"mode=check checked=0 remaining=0 success=true",
		"mode=check checked=2 remaining=1 success=false",
		"mode=apply checked=2 remaining=0 success=true",
	} {
		if o.receipt("check", bad) == nil {
			t.Fatal(bad)
		}
	}
	if err := o.receipt("check", "mode=check checked=2 remaining=2 success=true"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"mode=verify checked=2 remaining=1 success=true",
		"mode=verify checked=1 remaining=0 success=true",
	} {
		if o.receipt("verify", bad) == nil {
			t.Fatal(bad)
		}
	}
	if err := o.receipt("verify", "mode=verify checked=2 remaining=0 success=true"); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmationBindsActionsAndState(t *testing.T) {
	o := operation{dir: t.TempDir()}
	o.Users = true
	raw := []byte(`{"Users":true,"Email":true}`)
	if err := os.WriteFile(o.path("recovery.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if o.resume(digest(raw)) == nil {
		t.Fatal("accepted changed email option")
	}
	if o.resume("wrong") == nil {
		t.Fatal("wrong confirmation")
	}
	if err := os.WriteFile(o.path("email.done"), []byte(o.id+" stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := o.progress(); err == nil {
		t.Fatal("checkpoint gap")
	}
}

func TestJobUsesOnlyProjectedFiles(t *testing.T) {
	var o operation
	o.id = digest([]byte("plan"))
	o.Policy = map[string]string{
		"operatorImage": "registry.test/operator:release", "operatorPullPolicy": "Never",
	}
	o.Fleet = []workload{
		{Vault: reference{"old", "key"}, Database: reference{"db", "url"}, Image: "image"},
	}
	for _, mode := range []string{"check", "apply", "verify"} {
		raw, err := json.Marshal(o.job(mode))
		if err != nil {
			t.Fatal(err)
		}
		body := string(raw)
		if strings.Contains(body, "--confirm-offline") != (mode == "apply") {
			t.Fatal(mode)
		}
		for _, expected := range []string{
			`"automountServiceAccountToken":false`, `"backoffLimit":0`,
			`"readOnlyRootFilesystem":true`, `"/runloom-operator"`,
			`"args":["vault","migrate","--mode","` + mode + `"`,
			`"image":"registry.test/operator:release"`, `"imagePullPolicy":"Never"`,
			`"secretName":"old"`, `"secretName":"db"`,
		} {
			if !strings.Contains(body, expected) {
				t.Fatal(expected)
			}
		}
	}
}

func TestExternalVaultCannotSubstituteMigrationKey(t *testing.T) {
	var o operation
	o.id = digest([]byte("reviewed"))
	o.Policy = map[string]string{"external": "true"}
	o.Fleet = []workload{{Image: "image"}}
	raw, err := json.Marshal(o.job("apply"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), o.newVault().Name) ||
		!strings.Contains(string(raw), o.keyName()) {
		t.Fatal("migration must use immutable generated bundle, not a provider copy")
	}
}

func TestEmptyExistingRingNeverDerivesSilently(t *testing.T) {
	if _, err := vault.Prepare(make([]byte, 32), []byte{}); err == nil {
		t.Fatal("empty ring accepted")
	}
}

func TestRecoveryCommands(t *testing.T) {
	var op operation
	apply, _, err := op.args([]string{
		"recovery", "run", "--namespace", "demo", "--state", t.TempDir(),
		"--reset-passwords", "--url", "https://example.test", "--token-file", "/test/token",
	})
	if err != nil || apply || !op.Users {
		t.Fatalf("expected a password recovery plan, got %v", err)
	}
	_, action, err := op.args([]string{"recovery", "status", "--state", t.TempDir()})
	if err != nil || action != "status" {
		t.Fatal("expected recovery status")
	}
}
