package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func TestCallbackFilesLive(t *testing.T) {
	address := os.Getenv("RUNLOOM_TEST_TEMPORAL_ADDRESS")
	if address == "" {
		t.Skip("set RUNLOOM_TEST_TEMPORAL_ADDRESS to run with disposable Temporal")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: address})
	require.NoError(t, err)
	defer c.Close()
	queue := "files-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	root := t.TempDir()
	tenant.server.fileStorage.root = root
	volume := filepath.Join(root, f.team, "volume")
	require.NoError(t, os.MkdirAll(volume, 0700))
	require.NoError(t, f.directory.UpdateModule(ctx, "secrets", func(s *access.State) error {
		if s.StorageConnections == nil {
			s.StorageConnections = map[string]access.StoredStorageConnection{}
		}
		s.StorageConnections[f.team+"/files"] = access.StoredStorageConnection{TeamID: f.team, Connection: filenode.Connection{ID: "files", Provider: "nfs", Container: "volume", Writable: true}}
		return nil
	}))
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflowWithCallbackFiles)
	require.NoError(t, w.Start())
	defer w.Stop()
	a := f.account()
	draft, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	draft.Version = 0
	draft.Steps = []model.Step{{ID: "evidence", Type: "callback", CallbackKey: "decision", Prompt: "Send evidence", OnTimeout: "fail", CallbackUpload: &model.CallbackUpload{Required: true, MaxFiles: 2, ReviewUpload: model.ReviewUpload{ConnectionID: "files", MaxBytes: 3 << 20, Extensions: []string{".pdf"}}}}}
	draft.Output = "${steps.evidence.output}"
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	_, err = tenant.backend.Publish("main")
	require.NoError(t, err)
	require.NoError(t, f.directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		account := s.ServiceAccounts[a.ClientID]
		account.Grants[0].Versions = []int{2}
		s.ServiceAccounts[a.ClientID] = account
		return nil
	}))
	start := startBody()
	start["version"] = 2
	resp := f.call("POST", "/api/v1/runs", a.ClientID, "callback-files", start)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	id := responseID(t, resp)
	callback := "/api/v1/runs/" + id + "/callbacks/evidence"
	post := func(value any) *httptest.ResponseRecorder { return f.call("POST", callback, a.ClientID, "", value) }
	body := map[string]any{"payload": map[string]any{"status": "done"}}
	require.Eventually(t, func() bool { return post(body).Code == 422 }, 4*time.Second, 100*time.Millisecond)
	data := bytes.Repeat([]byte("synthetic evidence"), 110000)
	meta := uploadRequest{Name: "evidence.pdf", Size: int64(len(data)), ContentType: "application/pdf", SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	issue := func(meta uploadRequest) *httptest.ResponseRecorder {
		return f.call("POST", callback+"/uploads", a.ClientID, "", meta)
	}
	other := f.account()
	require.Equal(t, 404, f.call("POST", callback+"/uploads", other.ClientID, "", meta).Code)
	invalid := meta
	invalid.Name = "../wrong.pdf"
	require.Equal(t, 422, issue(invalid).Code)
	invalid.Name = "x.exe"
	require.Equal(t, 422, issue(invalid).Code)
	invalid = meta
	invalid.Size = 4 << 20
	require.Equal(t, 413, issue(invalid).Code)
	resp = issue(meta)
	require.Equal(t, 201, resp.Code, resp.Body.String())
	var target struct {
		URL  string `json:"upload_url"`
		ID   string `json:"file_id"`
		Mode string `json:"mode"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &target))
	require.Equal(t, "proxy", target.Mode)
	put := func(token string, file []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PUT", target.URL, bytes.NewReader(file))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", meta.ContentType)
		rec := httptest.NewRecorder()
		f.g.ServeHTTP(rec, req)
		return rec
	}
	require.Equal(t, 404, put(other.ClientID, data).Code)
	require.Equal(t, 422, put(a.ClientID, data[1:]).Code)
	body["files"] = []string{target.ID}
	require.Equal(t, 409, post(body).Code)
	corrupt := bytes.Clone(data)
	corrupt[0] ^= 1
	require.Equal(t, 422, put(a.ClientID, corrupt).Code)
	resp = put(a.ClientID, data)
	require.Equal(t, 204, resp.Code, resp.Body.String())
	body["files"] = []string{target.ID, target.ID}
	require.Equal(t, 409, post(body).Code)
	body["files"] = []string{target.ID}
	// Storage can change independently after the PUT. Verify again before delivery.
	ledger, _, err := f.g.ledger(ctx, a.ClientID)
	require.NoError(t, err)
	staged := filepath.Join(volume, ledger.Runs[id].TemporalRunID, filenode.StagingPath(target.ID))
	require.NoError(t, os.WriteFile(staged, corrupt, 0600))
	require.Equal(t, 422, post(body).Code)
	require.NoError(t, os.WriteFile(staged, data, 0600))
	first := target
	resp = issue(meta)
	require.Equal(t, 201, resp.Code)
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &target))
	require.NotEqual(t, first.ID, target.ID)
	require.Equal(t, 204, put(a.ClientID, data).Code)
	secondID := target.ID
	target = first
	body["files"] = []string{target.ID, secondID}
	resp = post(body)
	require.Equal(t, 202, resp.Code, resp.Body.String())
	var result model.RunResult
	require.NoError(t, c.GetWorkflow(ctx, id, "").Get(ctx, &result))
	output := result.Output.(map[string]any)
	file := output["file"].(map[string]any)
	require.Equal(t, "callbacks/"+target.ID+".pdf", file["path"])
	require.Equal(t, meta.SHA256, file["sha256"])
	refs := output["files"].([]any)
	require.Len(t, refs, 2)
	require.Equal(t, file, refs[0])
	require.Equal(t, secondID, refs[1].(map[string]any)["id"])
	require.Equal(t, 202, post(body).Code)
	// Lose only the database acknowledgment, as in a process restart.
	require.NoError(t, f.g.changeUploads(ctx, uploadScope{Run: id}.key(), func(items map[string]uploadTicket) error {
		ticket := items[target.ID]
		ticket.Receipt = ""
		items[target.ID] = ticket
		return nil
	}))
	require.Equal(t, 202, post(body).Code)
	body["payload"] = "changed"
	require.Equal(t, 409, post(body).Code)
	q, err := c.QueryWorkflow(ctx, id, "", "status")
	require.NoError(t, err)
	var state model.RunState
	require.NoError(t, q.Get(&state))
	require.Len(t, state.Files, 2)
	l, _, err := f.g.ledger(ctx, a.ClientID)
	require.NoError(t, err)
	base := filepath.Join(volume, l.Runs[id].TemporalRunID)
	key := uploadScope{Run: id}.key()
	f.g.cleanUploads(ctx, tenant.server.fileStorage, key, time.Now().Add(2*time.Hour))
	require.NoFileExists(t, filepath.Join(base, filenode.StagingPath(target.ID)))
	got, err := os.ReadFile(filepath.Join(base, file["path"].(string)))
	require.NoError(t, err)
	require.Equal(t, len(data), len(got))
	require.Equal(t, sha256.Sum256(data), sha256.Sum256(got))
	req := httptest.NewRequest("GET", "/api/v1/studio/runs/"+id, nil)
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("X-Runloom-Team", f.team)
	res := httptest.NewRecorder()
	f.g.ServeHTTP(res, req)
	require.Equal(t, 200, res.Code, res.Body.String())
	archive := downloadArchive(t, f, id)
	require.Len(t, archive, 2)
	require.Equal(t, sha256.Sum256(data), sha256.Sum256([]byte(archive["storage/files/"+file["path"].(string)])))
}

func TestCallbackUploadClaimAndExpiry(t *testing.T) {
	f := newConsumerFixture(t)
	ctx := t.Context()
	scope := uploadScope{Run: uuid.NewString(), Step: "proof", Team: f.team, Client: "caller"}
	one, two := uuid.NewString(), uuid.NewString()
	require.NoError(t, f.g.changeUploads(ctx, scope.key(), func(items map[string]uploadTicket) error {
		for _, id := range []string{one, two} {
			items[id] = uploadTicket{Scope: scope, Instance: 4, Expires: time.Now().Add(time.Minute), File: model.CallbackFile{ID: id}}
		}
		return nil
	}))
	_, release, err := f.g.claimDelivery(ctx, scope, 4, []string{one})
	require.NoError(t, err)
	_, _, err = f.g.claimDelivery(ctx, scope, 4, []string{two})
	require.Error(t, err)
	release()
	until, release, err := f.g.claimDelivery(ctx, scope, 4, []string{two})
	require.NoError(t, err)
	defer release()
	require.NoError(t, f.g.changeUploads(ctx, scope.key(), func(items map[string]uploadTicket) error {
		ticket := items[two]
		ticket.Expires = time.Now().Add(-time.Second)
		items[two] = ticket
		return nil
	}))
	require.ErrorContains(t, f.g.markDeliveryAttempt(ctx, scope, []string{two}, "hash", until), "new upload URL")
}
