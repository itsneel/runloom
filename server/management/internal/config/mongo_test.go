package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMongoPoolLimit(t *testing.T) {
	const key = "RUNLOOM_MONGODB_MAX_POOL_SIZE"
	t.Setenv("RUNLOOM_CONFIG_FILE", "")
	t.Cleanup(func() { mounted.Store(nil) })
	for _, raw := range []string{"", "1", "3", "5", "-1", "0", "6", "abc"} {
		t.Setenv(key, raw)
		want := map[string]uint64{"": 5, "1": 1, "3": 3, "5": 5}[raw]
		err := Initialize()
		if (err != nil) != (want == 0) {
			t.Fatalf("limit %q: %v", raw, err)
		}
		if want != 0 && MongoPoolSize(nil) != want {
			t.Fatalf("limit %q: got %d", raw, MongoPoolSize(nil))
		}
	}
	t.Setenv(key, "3")
	for uri, want := range map[uint64]uint64{0: 3, 1: 1, 20: 3} {
		if got := MongoPoolSize(&uri); got != want {
			t.Fatalf("URI maxPoolSize %d: got %d, want %d", uri, got, want)
		}
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RUNLOOM_CONFIG_FILE", file)
	for _, raw := range []string{"3", "0", "6"} {
		if err := os.WriteFile(file, []byte(key+": "+raw+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Initialize(); (err == nil) != (raw == "3") {
			t.Fatalf("mounted limit %q: %v", raw, err)
		}
		if raw == "3" && MongoPoolSize(nil) != 3 {
			t.Fatal("mounted limit must take precedence")
		}
	}
}
