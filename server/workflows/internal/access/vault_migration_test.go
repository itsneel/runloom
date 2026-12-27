package access_test

import (
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/itsneel/runloom/workflows/vaultstore"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

// Use only freshly provisioned, disposable databases. Never use general deployment variables.
func TestDisposableRotation(t *testing.T) {
	for _, driver := range []string{"postgres", "mongodb"} {
		t.Run(driver, func(t *testing.T) {
			uri := os.Getenv("RUNLOOM_DISPOSABLE_VAULT_" + driver)
			if uri == "" {
				t.Skip("requires isolated database")
			}
			ctx := t.Context()
			const name = "vault_test"
			dir := t.TempDir()
			write := func(file string, b []byte) string {
				p := filepath.Join(dir, file)
				// #nosec G703 -- fixed names under t.TempDir.
				if err := os.WriteFile(p, b, 0o600); err != nil {
					t.Fatal(err)
				}
				return p
			}
			first, second := make([]byte, 32), make([]byte, 32)
			rand.Read(first)
			rand.Read(second)
			a, b := write("old", first), write("next", second)
			bin := os.Getenv("RUNLOOM_OPERATOR_BIN")
			if !filepath.IsAbs(bin) {
				t.Fatal("set RUNLOOM_OPERATOR_BIN to the absolute operator binary path")
			}
			run := func(ctx context.Context, args []string) error {
				argv := append([]string{"vault", "migrate"}, args...)
				// #nosec G204 G702 -- trusted binary selected explicitly for this disposable test.
				return exec.CommandContext(ctx, bin, argv...).Run()
			}
			repo, err := access.Open(ctx, driver, uri, name, "")
			if err != nil {
				t.Fatal("open vault")
			}
			defer func() {
				if err := repo.Close(ctx); err != nil {
					t.Error("close test database")
				}
			}()
			team := uuid.NewString()
			backend, err := store.OpenTeam(ctx, driver, uri, name, "", team)
			if err != nil {
				t.Fatal("open team")
			}
			defer func() {
				if err := backend.Close(ctx); err != nil {
					t.Error("close test database")
				}
			}()
			h, ok := backend.(store.HookStorage)
			if !ok {
				t.Fatal("missing hook storage")
			}
			d := &access.Directory{Repo: repo}
			source, err := access.NewSecretVault(d, a)
			if err != nil {
				t.Fatal(err)
			}
			target := webhooks.Target{Destination: webhooks.Destination{ID: "test"}}
			if _, err = target.Rotate(source, team, "", 0); err != nil {
				t.Fatal(err)
			}
			if err = webhooks.Save(
				ctx,
				h,
				map[string]webhooks.Target{"test": target},
				0,
			); err != nil {
				t.Fatal(err)
			}
			payload, err := source.SealWebhook(team, "delivery", []byte("sample"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = webhooks.Change(ctx, h, "delivery", func(row *webhooks.Row) error {
				row.ID = "delivery"
				row.Payload = payload
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			old, err := vaultstore.NewCipher(first)
			if err != nil {
				t.Fatal(err)
			}
			state := access.NewState()
			state.Secrets = map[string]access.StoredSecret{team + "/s": {
				TeamID: team, Name: "s",
				Ciphertext: vaultstore.Seal(old, []byte(team+"/s\x00"), []byte("secret")),
			}}
			written, err := repo.Module("secrets").Swap(ctx, 0, state)
			if !written || err != nil {
				t.Fatal("use an empty database")
			}
			args := []string{
				"--driver",
				driver,
				"--url-file",
				write("url", []byte(uri)),
				"--database",
				name,
				"--old",
				a,
				"--new",
				b,
			}
			if run(ctx, append(args, "--mode", "apply")) == nil {
				t.Fatal("confirmation missing")
			}
			for _, mode := range []string{"check", "apply", "apply", "verify"} {
				if err = run(
					ctx,
					append(args, "--mode", mode, "--confirm-offline", name),
				); err != nil {
					t.Fatal(err)
				}
			}
			v, err := access.NewSecretVault(d, b)
			if err != nil {
				t.Fatal(err)
			}
			if p, e := v.Resolve(ctx, team, "s"); e != nil || p != "secret" {
				t.Fatal("secret not restored")
			}
			targets, _, err := webhooks.Targets(ctx, h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = v.OpenWebhook(team, "test", targets["test"].Key); err != nil {
				t.Fatal(err)
			}
			rows, err := webhooks.Rows(ctx, h, false)
			if err != nil || len(rows) != 1 {
				t.Fatal("missing delivery")
			}
			if p, e := v.OpenWebhook(
				team,
				"delivery",
				rows[0].Payload,
			); e != nil ||
				string(p) != "sample" {
				t.Fatal("bad delivery")
			}
		})
	}
}
