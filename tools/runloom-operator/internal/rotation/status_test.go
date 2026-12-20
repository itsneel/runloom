package rotation

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
)

func TestStatusOnlyPrintsPhaseAndTimestamps(t *testing.T) {
	at := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	s := state{
		Phase:      "grace",
		Activated:  at,
		GraceUntil: at.Add(24 * time.Hour),
		Current:    generate(),
		Next:       generate(),
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) (kube.Secret, error) {
		if name != stateName {
			t.Fatalf("unexpected secret %s", name)
		}
		return kube.Secret{Data: map[string][]byte{journal: raw}}, nil
	}
	var out bytes.Buffer
	if err := writeStatus(read, "demo", &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "phase=grace activated=2026-12-18T00:00:00Z "+
		"graceUntil=2026-12-19T00:00:00Z\n" {
		t.Fatal("unexpected status output")
	}
	out.Reset()
	raw = []byte(`{"Phase":"never-echo-this"}`)
	if err := writeStatus(read, "demo", &out); err == nil || out.Len() != 0 {
		t.Fatal("printed invalid state")
	}
}
