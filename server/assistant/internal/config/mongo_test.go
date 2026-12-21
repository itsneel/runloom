package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestMongoIdleTime(t *testing.T) {
	const key = "RUNLOOM_MONGODB_MAX_IDLE_TIME_SECONDS"
	t.Setenv("RUNLOOM_CONFIG_FILE", "")
	t.Cleanup(func() { mounted.Store(nil) })
	for _, raw := range []string{"0", "-1", "1.2", "86401", "bad"} {
		t.Setenv(key, raw)
		if Initialize() == nil {
			t.Fatalf("accepted invalid idle time %q", raw)
		}
	}
	for raw, want := range map[string]time.Duration{
		"": time.Minute, "1": time.Second, "86400": 24 * time.Hour,
	} {
		t.Setenv(key, raw)
		if err := Initialize(); err != nil || MongoIdleTime(nil) != want {
			t.Fatalf("idle time %q: got %s, err %v", raw, MongoIdleTime(nil), err)
		}
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RUNLOOM_CONFIG_FILE", file)
	if err := os.WriteFile(file, []byte(key+": 30\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Initialize(); err != nil {
		t.Fatal(err)
	}
	for uri, want := range map[time.Duration]time.Duration{
		0: 30 * time.Second, time.Second: time.Second, time.Minute: 30 * time.Second,
	} {
		if got := MongoIdleTime(&uri); got != want {
			t.Fatalf("URI idle time %s: got %s, want %s", uri, got, want)
		}
	}
}
