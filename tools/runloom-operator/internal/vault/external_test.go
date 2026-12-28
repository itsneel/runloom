package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
)

type gateStore struct {
	secret kube.Secret
	pods   []kube.Pod
}

func (s *gateStore) Read(string) (kube.Secret, error) { return s.secret, nil }
func (s *gateStore) Pods(string) ([]kube.Pod, error)  { return s.pods, nil }
func (s *gateStore) Patch(_ string, v kube.Secret) error {
	if s.secret.Immutable || v.Metadata.ResourceVersion != s.secret.Metadata.ResourceVersion {
		return errors.New("conflict")
	}
	s.secret = v
	return nil
}

func TestExternalRotation(t *testing.T) {
	old, next := randBytes(t), randBytes(t)
	s := &gateStore{pods: []kube.Pod{waiting("worker"), waiting("workflows")}}
	s.secret.Metadata.ResourceVersion = "1"
	cfg := external{release: "test", target: "v2", store: s, old: old, next: next}
	calls := 0
	migrate := func(context.Context) error { calls++; return errors.New("verify failed") }
	if cfg.run(t.Context(), migrate) == nil || calls != 1 || s.secret.Data["keyring.json"] != nil {
		t.Fatal("failed migration released workloads")
	}
	cfg.next = randBytes(t)
	if cfg.run(t.Context(), migrate) == nil || calls != 1 {
		t.Fatal("changed key accepted during retry")
	}
	cfg.next = next
	migrate = func(context.Context) error { calls++; return nil }
	if err := cfg.run(t.Context(), migrate); err != nil {
		t.Fatal(err)
	}
	var ringData ring
	if json.Unmarshal(s.secret.Data["keyring.json"], &ringData) != nil || !s.secret.Immutable {
		t.Fatal("missing verified ring")
	}
	initial, err := load(old, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ringData.Keys) != 2 || !bytes.Equal(ringData.Keys[derivedID], initial.Keys[derivedID]) ||
		ringData.Active == derivedID {
		t.Fatal("lost old execution key")
	}
	if err := cfg.run(t.Context(), migrate); err != nil || calls != 2 {
		t.Fatal("repeated migration")
	}
	cfg.previous = s.secret.Data["keyring.json"]
	cfg.old, cfg.next = next, randBytes(t)
	s.secret = kube.Secret{}
	if err := cfg.run(t.Context(), migrate); err != nil {
		t.Fatal(err)
	}
	var later ring
	if json.Unmarshal(s.secret.Data["keyring.json"], &later) != nil || len(later.Keys) != 3 ||
		!bytes.Equal(later.Keys[ringData.Active], ringData.Keys[ringData.Active]) {
		t.Fatal("lost previous execution key")
	}
}

func TestExternalRejectsInvalidKeysAndWriters(t *testing.T) {
	old := randBytes(t)
	for _, next := range [][]byte{old, nil, randBytes(t)[:31], make([]byte, 32)} {
		cfg := external{old: old, next: next, store: &gateStore{}}
		if cfg.run(t.Context(), nil) == nil {
			t.Fatal("accepted invalid key")
		}
	}
	pods := []kube.Pod{waiting("worker"), waiting("workflows"), waiting("webhook-worker")}
	if !drained(pods, "v2", true) || drained(pods[:2], "v2", true) {
		t.Fatal("missing writer accepted")
	}
	pods[0].Status.Phase = "Running"
	if drained(pods, "v2", false) {
		t.Fatal("active writer accepted")
	}
	pods[0].Status.Phase = "Pending"
	delete(pods[0].Metadata.Labels, "runloom.io/vault-rotation")
	if drained(pods, "v2", false) {
		t.Fatal("old pod accepted")
	}
}

func waiting(role string) kube.Pod {
	var p kube.Pod
	p.Metadata.Labels = map[string]string{
		"app.kubernetes.io/component": role,
		"runloom.io/vault-rotation":   "v2",
	}
	p.Status.Phase = "Pending"
	return p
}
