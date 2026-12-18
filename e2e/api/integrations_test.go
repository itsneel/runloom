package e2e

import (
	"encoding/json"
	"github.com/go-resty/resty/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestConsumer(t *testing.T) {
	c := setup(t, "machine")
	c.save(obj{"id": "pause", "type": "pause", "message": "E2E checkpoint"})
	c.publish()
	accounts := c.prefix + "/service-accounts"
	a := c.post(accounts, obj{"name": c.id, "scopes": []string{"workflows:read", "runs:start", "runs:read", "runs:cancel"}, "grants": []obj{{"definition_id": c.id, "versions": []int{1}}}, "requests_per_minute": 120, "max_concurrent_runs": 2})
	id := text(a, "client_id")
	require.NotEmpty(t, id)
	revoke := func() { c.ok("POST", accounts+"/"+id+"/revoke", obj{}) }
	active := true
	t.Cleanup(func() {
		if active {
			revoke()
		}
	})
	auth, err := c.http.R().SetFormData(map[string]string{"grant_type": "client_credentials", "client_id": id, "client_secret": text(a, "client_secret")}).Post("/auth/realms/runloom/protocol/openid-connect/token")
	require.NoError(t, err)
	require.Equal(t, 200, auth.StatusCode())
	var token obj
	require.NoError(t, json.Unmarshal(auth.Body(), &token))
	require.NotEmpty(t, text(token, "access_token"))
	machine := c.as("Bearer " + text(token, "access_token"))
	require.Equal(t, 401, machine.call("GET", studio+"/me", nil).StatusCode())
	items := machine.get("/api/v1/workflows")["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, c.id, items[0].(obj)["id"])
	path := "/api/v1/runs"
	body := obj{"definition_id": c.id, "version": 1, "input": obj{}, "tags": []string{"one", "two", "three", "four"}}
	header := "Idempotency-Key"
	require.Equal(t, 422, machine.call("POST", path, body, header, uuid.NewString()).StatusCode())
	body["tags"] = []string{"invoice", "round-1"}
	key := uuid.NewString()
	first := machine.json("POST", path, body, header, key)
	run := text(first, "id")
	require.NotEmpty(t, run)
	finished := false
	t.Cleanup(func() {
		if !finished {
			c.ok("POST", runs+"/"+run+"/cancel", obj{})
		}
	})
	_, err = uuid.Parse(text(first, "run_id"))
	require.NoError(t, err)
	second := machine.json("POST", path, body, header, key)
	require.Equal(t, run, second["id"])
	require.Equal(t, first["run_id"], second["run_id"])
	body["input"] = obj{"different": true}
	require.Equal(t, 409, machine.call("POST", path, body, header, key).StatusCode())
	require.Equal(t, first["run_id"], machine.get(path + "/" + run)["run_id"])
	machine.ok("POST", path+"/"+run+"/cancel", obj{})
	c.wait(run, "canceled")
	finished = true
	revoke()
	active = false
	require.Contains(t, []int{401, 403}, machine.call("GET", "/api/v1/workflows", nil).StatusCode())
}

func TestWebhooks(t *testing.T) {
	c := setup(t, "webhook")
	path := studio + "/webhook-destinations"
	// No event is sent to this reserved domain.
	body := obj{"name": c.id, "url": "https://example.invalid/events", "delivery": obj{"maximum_attempts": 3}}
	created := c.post(path, body)
	id := text(created["destination"].(obj), "id")
	require.NotEmpty(t, id)
	t.Cleanup(func() { c.ok("DELETE", path+"/"+id, nil) })
	key := text(created, "signing_key")
	require.NotEmpty(t, key)
	list := c.ok("GET", path, nil).String()
	require.True(t, strings.Contains(list, id))
	require.False(t, strings.Contains(list, key), "signing key exposed after creation")
	body["revision"] = 1
	c.ok("PUT", path+"/"+id, body)
	require.Equal(t, 409, c.call("PUT", path+"/"+id, body).StatusCode())
}

func TestSchedule(t *testing.T) {
	c := setup(t, "schedule")
	c.save()
	c.publish()
	path := studio + "/schedules"
	s := c.post(path, obj{"definition_id": c.id, "name": c.id, "version": 1, "interval_seconds": 3600, "paused": true, "input": obj{"value": "test"}})
	id := text(s, "id")
	require.NotEmpty(t, id)
	path += "/" + id
	t.Cleanup(func() { c.ok("DELETE", path, nil) })
	require.Equal(t, true, c.get(path)["paused"])
	require.Equal(t, c.id, c.get(path)["definition_id"])
}

func TestMCP(t *testing.T) {
	c := setup(t, "mcp")
	path := studio + "/mcp/access/"
	if c.get(path + "status")["enabled"] != true {
		c.ok("PUT", path+"enabled", obj{"enabled": true})
		t.Cleanup(func() { c.ok("PUT", path+"enabled", obj{"enabled": false}) })
	}
	result := c.post(path+"connections", obj{"name": c.id, "project": "default", "permissions": []string{"drafts:read"}, "days": 1})
	endpoint := path + "connections/" + text(result["connection"].(obj), "id")
	active := true
	t.Cleanup(func() {
		if active {
			c.ok("DELETE", endpoint, nil)
		}
	})
	mcp := c.as("Bearer " + text(result, "token"))
	rpc := func(method string, params obj) *resty.Response {
		return mcp.call("POST", "/api/v1/mcp", obj{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, "MCP-Protocol-Version", "2025-11-25", "Accept", "application/json, text/event-stream")
	}
	init := rpc("initialize", obj{"protocolVersion": "2025-11-25", "capabilities": obj{}, "clientInfo": obj{"name": "e2e", "version": "1"}})
	require.Equal(t, 200, init.StatusCode())
	require.True(t, strings.Contains(init.String(), "serverInfo"))
	require.True(t, strings.Contains(rpc("tools/list", obj{}).String(), "get_node_definition"))
	c.ok("DELETE", endpoint, nil)
	active = false
	require.Equal(t, 401, rpc("tools/list", obj{}).StatusCode())
}

func TestApproval(t *testing.T) {
	c := setup(t, "approval")
	c.save(obj{"id": "approve", "type": "approval", "prompt": "Approve this test?"})
	c.publish()
	id := c.start()
	require.Eventually(t, func() bool {
		state, _ := c.get(runs + "/" + id)["state"].(obj)
		return state["waiting_approval"] != nil
	}, 20*time.Second, 350*time.Millisecond)
	c.ok("POST", runs+"/"+id+"/approvals", obj{"step_id": "approve", "approved": true, "comment": "Reviewed"})
	c.wait(id, "completed")
}

func TestTermination(t *testing.T) {
	c := setup(t, "terminate")
	c.save(obj{"id": "pause", "type": "pause", "message": "E2E checkpoint"})
	c.publish()
	id := c.start()
	c.wait(id, "paused")
	temporalID := c.get(runs + "/" + id + "/history")["run"].(obj)["temporal_run_id"]
	require.NotEmpty(t, temporalID)
	path := runs + "/" + id + "/terminate"
	require.Contains(t, []int{400, 422}, c.call("POST", path, obj{"temporal_run_id": temporalID}).StatusCode())
	c.ok("POST", path, obj{"temporal_run_id": temporalID, "reason": "Synthetic E2E cleanup"})
	c.wait(id, "terminated")
}
