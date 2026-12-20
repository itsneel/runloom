package rotation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

func TestAdoptionRequiresActiveBundle(t *testing.T) {
	tokens := generate()
	bundle := servicetoken.Bundle{Token: tokens["auth"], Current: tokens.trust()}
	current, _ := json.Marshal(bundle)
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(path, current, 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := servicetoken.Open("auth", func(key string) string {
		if key == "RUNLOOM_SERVICE_TOKEN_FILE" {
			return path
		}
		return "300"
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mux := http.NewServeMux()
	source.Register(ctx, mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	addr := strings.TrimPrefix(server.URL, "http://")
	f := fleet{}
	if !f.matches(addr, "auth", current) {
		t.Fatal("correct generation not recognized")
	}
	bundle.Next = generate().trust()
	pending, _ := json.Marshal(bundle)
	if err := os.WriteFile(path, pending, 0o600); err != nil {
		t.Fatal(err)
	}
	if f.matches(addr, "auth", pending) {
		t.Fatal("accepted on-disk credentials before the process loaded them")
	}
	if !f.matches(addr, "auth", current) {
		t.Fatal("lost active credentials")
	}
}

func TestMissingOrUnreadyPodsBlockRotation(t *testing.T) {
	var pods []kube.Pod
	f := fleet{release: "demo", pods: func(selector string) ([]kube.Pod, error) {
		if !strings.Contains(selector, "instance=demo,") ||
			!strings.Contains(selector, "webhook-worker") {
			t.Fatal("incorrect pod selector")
		}
		return pods, nil
	}}
	if f.confirm(nil) == nil {
		t.Fatal("accepted empty inventory")
	}
	var pod kube.Pod
	pod.Metadata.Name = "stale"
	pod.Metadata.Labels = map[string]string{"app.kubernetes.io/component": "worker"}
	pods = []kube.Pod{pod}
	if err := f.confirm(nil); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatal("ignored unready worker")
	}
}
