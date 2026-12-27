package vault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
)

type gate interface {
	Read(string) (kube.Secret, error)
	Patch(string, kube.Secret) error
	Pods(string) ([]kube.Pod, error)
}

type external struct {
	store               gate
	release, target     string
	dedicated           bool
	old, next, previous []byte
}

// RotateExternal reads only projected credentials. The Job cannot update either provider key.
func RotateExternal(ctx context.Context, args []string) error {
	var e external
	var driver, name string
	var previous bool
	f := flag.NewFlagSet("rotate-external", flag.ContinueOnError)
	f.StringVar(&e.target, "target", "", "new immutable Secret")
	f.StringVar(&e.release, "release", "", "Helm release")
	f.BoolVar(&e.dedicated, "dedicated", false, "wait for dedicated webhook worker")
	f.BoolVar(&previous, "previous", false, "read an existing execution keyring")
	f.StringVar(&driver, "driver", "", "storage driver")
	f.StringVar(&name, "database", "", "Workflows database")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || e.release == "" || e.target == "" || name == "" {
		return errors.New("missing rotation configuration")
	}
	var err error
	e.store, err = kube.New()
	if err != nil {
		return err
	}
	first, a, err := key("/keys/old")
	if err != nil {
		return err
	}
	defer clear(a)
	second, b, err := key("/keys/new")
	if err != nil {
		return err
	}
	defer clear(b)
	e.old, e.next = a, b
	if previous {
		e.previous, err = os.ReadFile("/keys/previous")
		if err != nil || len(e.previous) == 0 {
			return errors.New("missing previous execution keys")
		}
		defer clear(e.previous)
	}
	raw, err := os.ReadFile("/keys/db")
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("missing database URL")
	}
	defer clear(raw)
	db := database{driver, strings.TrimSpace(string(raw)), name}
	r := rotation{first, second, db.scan}
	return e.run(ctx, r.migrateExternal)
}

func (r rotation) migrateExternal(ctx context.Context) error {
	var total int
	for _, mode := range []string{"check", "apply", "verify"} {
		n, err := r.run(ctx, mode)
		if err != nil {
			return err
		}
		if mode == "check" {
			total = n.Total
		}
		if total != n.Total {
			return errors.New("encrypted field count changed")
		}
		fmt.Printf("mode=%s checked=%d remaining=%d\n", mode, n.Total, n.Pending)
	}
	return nil
}

// A required keyring.json volume entry keeps every replacement pod Pending.
// Publish it once, atomically, only after all encrypted rows verify under the supplied key.
func (e external) run(ctx context.Context, migrate func(context.Context) error) error {
	if len(e.old) != 32 || len(e.next) != 32 || bytes.Equal(e.old, e.next) ||
		bytes.Equal(e.next, make([]byte, 32)) {
		return errors.New("expected a different nonzero 32-byte provider key")
	}
	name := e.target + "-ring"
	state, err := e.store.Read(name)
	if err != nil {
		return err
	}
	fingerprint := sha256.New()
	fingerprint.Write(e.old)
	fingerprint.Write(e.next)
	fingerprint.Write(e.previous)
	id := fingerprint.Sum(nil)
	if len(state.Data) > 0 {
		if !bytes.Equal(state.Data["inputs"], id) {
			return errors.New("rotation inputs changed")
		}
		if state.Immutable && len(state.Data["keyring.json"]) > 0 {
			return nil
		}
		if state.Immutable || len(state.Data) != 1 {
			return errors.New("unexpected rotation state")
		}
	}
	files, err := prepareWithKey(e.old, e.previous, e.next)
	if err != nil {
		return err
	}
	if err = e.wait(ctx); err != nil {
		return err
	}
	if len(state.Data) == 0 {
		state.Data = map[string][]byte{"inputs": id}
		if err = e.store.Patch(name, state); err != nil {
			return err
		}
		state, err = e.store.Read(name)
		if err != nil {
			return err
		}
		if !bytes.Equal(state.Data["inputs"], id) || len(state.Data) != 1 {
			return errors.New("rotation lock changed")
		}
	}
	if err = migrate(ctx); err != nil {
		return err
	}
	state.Data = map[string][]byte{"inputs": id, "keyring.json": files["active.json"]}
	state.Immutable = true
	return e.store.Patch(name, state)
}

func (e external) wait(ctx context.Context) error {
	selector := "app.kubernetes.io/instance=" + e.release +
		",app.kubernetes.io/component in (workflows,worker,webhook-worker)"
	for {
		pods, err := e.store.Pods(selector)
		if err != nil {
			return err
		}
		if drained(pods, e.target, e.dedicated) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

func drained(pods []kube.Pod, target string, dedicated bool) bool {
	seen := map[string]bool{}
	for _, p := range pods {
		if p.Status.Phase == "Succeeded" || p.Status.Phase == "Failed" {
			continue
		}
		if p.Metadata.DeletionTimestamp != nil ||
			p.Metadata.Labels["runloom.io/vault-rotation"] != target ||
			p.Status.Phase != "Pending" {
			return false
		}
		seen[p.Metadata.Labels["app.kubernetes.io/component"]] = true
	}
	return seen["worker"] && seen["workflows"] && (!dedicated || seen["webhook-worker"])
}
