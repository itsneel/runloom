package e2e

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestHealth(t *testing.T) {
	c := setup(t, "health")
	health := c.get("/api/v1/health")
	require.Equal(t, true, health["temporal"])
	require.Equal(t, true, health["database"])
	require.NotEmpty(t, c.get(studio + "/catalog")["activities"])
}

func TestAuthBoundary(t *testing.T) {
	c := setup(t, "access")
	require.Equal(t, 401, c.as("").call("GET", studio+"/me", nil).StatusCode())
	require.Equal(t, 401, c.as("Bearer invalid").call("GET", defs, nil).StatusCode())
	require.Contains(
		t,
		[]int{404, 405},
		c.as("").call("POST", "/internal/v1/identity/view", obj{}).StatusCode(),
	)
	c.team = uuid.NewString()
	require.Contains(t, []int{403, 404}, c.call("GET", defs, nil).StatusCode())
}

func TestPublishRunHistory(t *testing.T) {
	c := setup(t, "echo")
	c.save()
	c.publish()
	c.publish()
	id := c.start()
	c.wait(id, "completed")
	record := c.get(runs + "/" + id + "/history")["run"].(obj)
	require.Equal(t, c.id, record["input"].(obj)["value"])
	output := record["output"].(obj)
	require.Equal(t, c.id, output["value"])
	require.NotEmpty(t, output["execution"])
	require.Equal(t, record["temporal_run_id"], output["execution"])
	require.Equal(t, c.team, record["metadata"].(obj)["team_id"])
	require.NotEmpty(t, c.get(defs + "/" + c.id + "/history")["commits"])
}

func TestInvalidDraft(t *testing.T) {
	c := setup(t, "invalid")
	invalid := c.draft(obj{"id": "bad", "type": "unknown_node"})
	c.save(obj{"id": "bad", "type": "unknown_node"})
	require.Equal(t, 422, c.call("POST", defs+"/validate", invalid).StatusCode())
	require.Equal(t, 422, c.call("POST", defs+"/"+c.id+"/publish", obj{}).StatusCode())
	require.Equal(t, c.id, c.get(defs + "/" + c.id + "?version=0")["id"])
}

func TestEditingLease(t *testing.T) {
	c := setup(t, "lease")
	c.save()
	lock := defs + "/" + c.id + "/edit-lock"
	key := "X-Runloom-Edit-Token"
	token := uuid.NewString()
	c.ok("POST", lock, obj{}, key, token)
	t.Cleanup(func() { c.ok("DELETE", lock, nil, key, token) })
	require.Equal(t, true, c.get(lock)["locked"])
	require.Equal(t, 423, c.call("POST", lock, obj{}, key, uuid.NewString()).StatusCode())
	require.Equal(t, 423, c.call("POST", defs, c.draft(), key, uuid.NewString()).StatusCode())
	c.ok("PUT", lock, obj{}, key, token)
	c.ok("POST", defs, c.draft(), key, token)
}

func TestCallbackSignalResume(t *testing.T) {
	c := setup(t, "callback")
	c.save(
		obj{
			"id":              "callback",
			"type":            "callback",
			"callback_key":    "ready",
			"prompt":          "Wait for callback",
			"timeout_seconds": 120,
		},
		obj{
			"id":              "signal",
			"type":            "signal",
			"signal_name":     "check.ready",
			"prompt":          "Wait for signal",
			"timeout_seconds": 120,
		},
		obj{"id": "pause", "type": "pause", "message": "E2E checkpoint"},
	)
	c.publish()
	id := c.start()
	c.wait(id, "waiting_callback")
	c.ok(
		"POST",
		studio+"/callbacks/"+id+"/callback",
		obj{"payload": obj{"received": true}, "actor": "e2e"},
	)
	c.wait(id, "waiting_signal")
	c.ok("POST", runs+"/"+id+"/signals/check.ready", obj{"payload": obj{}, "actor": "e2e"})
	c.wait(id, "paused")
	c.ok("POST", runs+"/"+id+"/resume", obj{"step_id": "pause", "payload": obj{}, "actor": "e2e"})
	c.wait(id, "completed")
	events := c.get(runs + "/" + id + "/history")["events"].([]any)
	seen := map[string]bool{}
	for _, event := range events {
		seen[text(event.(obj), "event_type")] = true
	}
	for _, name := range []string{
		"workflow.started",
		"callback.received",
		"signal.received",
		"workflow.resume_requested",
	} {
		require.True(t, seen[name], name)
	}
}

func TestRetireWhilePaused(t *testing.T) {
	c := setup(t, "retire")
	c.save(obj{"id": "pause", "type": "pause", "message": "Review"})
	c.publish()
	id := c.start()
	c.wait(id, "paused")
	c.ok("POST", defs+"/"+c.id+"/retire", obj{
		"through_version": 1,
		"reason":          "Verify that ongoing runs can complete",
		"confirmation":    "retire/" + c.id,
	})
	require.Contains(
		t,
		[]int{404, 409, 422},
		c.call("POST", runs, obj{"definition_id": c.id, "version": 1, "input": obj{}}).StatusCode(),
	)
	c.ok("POST", runs+"/"+id+"/resume", obj{"step_id": "pause", "payload": obj{}})
	c.wait(id, "completed")
}

func TestProjects(t *testing.T) {
	c := setup(t, "project")
	project := c.post(studio+"/projects", obj{"name": c.id})
	id := text(project, "id")
	require.NotEmpty(t, id)
	path := studio + "/projects/" + id
	c.cleanupDelete("project", id, path)
	renamed := c.post(path+"/rename", obj{"name": c.id + " renamed"})
	require.Equal(t, c.id+" renamed", renamed["name"])
	require.True(t, strings.Contains(c.ok("GET", studio+"/projects", nil).String(), id))
}

func TestSecrets(t *testing.T) {
	c := setup(t, "secret")
	path := c.prefix + "/secrets/" + c.id
	value := uuid.NewString()
	c.cleanupDelete("secret", c.id, path)
	c.ok("PUT", path, obj{"value": value})
	data := c.ok("GET", c.prefix+"/secrets", nil).String()
	require.True(t, strings.Contains(data, c.id))
	require.False(t, strings.Contains(data, value), "secret leaked in metadata")
}

func TestVariables(t *testing.T) {
	c := setup(t, "config")
	key := strings.ToUpper(strings.ReplaceAll(c.id, "-", "_"))
	path := studio + "/environment/" + key
	value := obj{"enabled": true, "count": float64(3)}
	c.cleanupDelete("variable", key, path)
	c.ok("PUT", path, obj{"value": value})
	require.Equal(t, value, c.get(studio + "/environment")[key])
	c.save(
		obj{
			"id":       "echo",
			"type":     "activity",
			"activity": "runloom.echo",
			"with":     obj{"config": "${env." + key + "}"},
		},
	)
	require.Equal(t, 409, c.call("DELETE", path, nil).StatusCode())
	c.ok("DELETE", defs+"/"+c.id, nil)
}

func TestConsumerContract(t *testing.T) {
	c := setup(t, "contract").as("")
	spec := c.get("/api/v1/openapi.json")
	require.True(t, strings.HasPrefix(text(spec, "openapi"), "3."))
	paths := spec["paths"].(obj)
	for _, path := range []string{"/workflows", "/runs", "/runs/{id}"} {
		item, ok := paths[path].(obj)
		require.True(t, ok, "missing %s", path)
		require.NotNil(t, item["get"])
		if path == "/runs" {
			require.NotNil(t, item["post"])
		}
	}
}

func TestReadOnlyConnections(t *testing.T) {
	c := setup(t, "connections")
	for _, path := range []string{"/connections", "/storage-connections"} {
		r := c.get(c.prefix + path)
		require.Contains(t, r, "items")
	}
}

func TestDuplicateStartIsolation(t *testing.T) {
	c := setup(t, "parallel")
	c.save()
	c.publish()
	ids := make(chan string, 2)
	for i := 0; i < 2; i++ {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			t.Parallel()
			worker := c
			worker.t = t
			id := worker.start()
			run := worker.wait(id, "completed")
			require.Equal(t, "completed", run["temporal_status"])
			ids <- id
		})
	}
	t.Cleanup(func() {
		if len(ids) == 2 {
			require.NotEqual(t, <-ids, <-ids)
		}
	})
}
