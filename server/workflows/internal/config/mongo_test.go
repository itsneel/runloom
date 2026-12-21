package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMongoPoolConfiguration(t *testing.T) {
	const size = "RUNLOOM_MONGODB_MAX_POOL_SIZE"
	const idle = "RUNLOOM_MONGODB_MAX_IDLE_TIME_SECONDS"
	t.Setenv("RUNLOOM_CONFIG_FILE", "")
	t.Setenv(size, "6")
	t.Setenv(idle, "0")
	t.Cleanup(func() { mounted.Store(nil) })
	if Initialize() == nil {
		t.Fatal("invalid environment accepted")
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RUNLOOM_CONFIG_FILE", file)
	for _, limits := range []struct{ size, idle string }{{"3", "30"}, {"6", "30"}, {"3", "0"}} {
		data := size + ": " + limits.size + "\n" + idle + ": " + limits.idle + "\n"
		if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		valid := limits.size == "3" && limits.idle == "30"
		if err := Initialize(); (err == nil) != valid {
			t.Fatalf("mounted limits %v: %v", limits, err)
		}
		if valid && (Value(size) != "3" || Value(idle) != "30") {
			t.Fatal("mounted values must take precedence")
		}
	}
}

func TestMongoAppName(t *testing.T) {
	for address, want := range map[string]string{
		"":      "runloom-workflows",
		":8081": "runloom-worker",
	} {
		t.Setenv("RUNLOOM_WORKER_HEALTH_ADDRESS", address)
		if got := MongoAppName(); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}
