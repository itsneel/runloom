package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestReviewUploadAtomicity(t *testing.T) {
	root := t.TempDir()
	put := func(body string) (model.ReviewFile, error) {
		return storeReviewUpload(
			root,
			"test-slot",
			"receipt.csv",
			".csv",
			4,
			bytes.NewBufferString(body),
		)
	}
	_, err := put("12345")
	require.ErrorIs(t, err, errUploadSize)
	first, err := put("1234")
	require.NoError(t, err)
	_, err = uuid.Parse(strings.TrimSuffix(filepath.Base(first.Path), ".csv"))
	require.NoError(t, err)
	same, err := put("1234")
	require.NoError(t, err)
	require.Equal(t, first, same)
	_, err = put("321")
	require.ErrorIs(t, err, errExistingUpload)
	data, err := os.ReadFile(filepath.Join(root, first.Path))
	require.NoError(t, err)
	require.Equal(t, "1234", string(data))
}

func TestReviewRunJourneyLive(t *testing.T) {
	addr := os.Getenv("RUNLOOM_REVIEW_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires disposable Temporal server")
	}
	for _, dest := range []string{"volume", "connection"} {
		t.Run(dest, func(t *testing.T) { testReviewRunJourney(t, addr, dest == "connection") })
	}
}

func testReviewRunJourney(t *testing.T, addr string, connected bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, err)
	defer c.Close()
	queue := "review-http-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	tenant.server.reviewUploadsRoot = t.TempDir()
	root := tenant.server.reviewMount(f.team)
	if connected {
		tenant.server.fileStorage.root = t.TempDir()
		root = filepath.Join(tenant.server.fileStorage.root, f.team, "invoices")
		require.NoError(t, os.MkdirAll(root, 0o700))
		require.NoError(t, f.directory.UpdateModule(ctx, "secrets", func(s *access.State) error {
			if s.StorageConnections == nil {
				s.StorageConnections = map[string]access.StoredStorageConnection{}
			}
			s.StorageConnections[f.team+"/receipts"] = access.StoredStorageConnection{
				TeamID: f.team,
				Connection: filenode.Connection{
					ID:        "receipts",
					Provider:  "nfs",
					Container: "invoices",
					Writable:  true,
				},
			}
			return nil
		}))
	} else {
		require.NoError(t, os.Mkdir(root, 0o700))
	}
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflow)
	if connected {
		files := &activities.Files{
			MountRoot: tenant.server.fileStorage.root,
			Directory: f.directory.Repo,
			MaxBytes:  filenode.DefaultMaxBytes,
		}
		w.RegisterActivityWithOptions(
			files.Execute,
			activity.RegisterOptions{Name: "runloom.internal.file"},
		)
	}
	require.NoError(t, w.Start())
	defer w.Stop()
	account := f.account()
	draft, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	draft.Version = 0
	draft.Steps = []model.Step{
		{
			ID:          "verify",
			Type:        "approval",
			Prompt:      "Verify invoice",
			ReviewGroup: "finance",
			ReviewFields: []model.ReviewField{
				{Key: "contact", Label: "Contact", Type: "text", Source: "${input.name}"},
			},
			ReviewUpload: &model.ReviewUpload{Extensions: []string{".csv"}, MaxBytes: 16},
		},
	}
	if connected {
		draft.Steps[0].ReviewUpload.ConnectionID = "receipts"
		draft.Steps[0].ReviewUpload.Folder = "incoming"
		draft.Steps = append(
			draft.Steps,
			model.Step{
				ID:   "read-receipt",
				Type: "file",
				File: &filenode.Operation{
					ConnectionID:      "receipts",
					Action:            "read",
					Path:              "${steps.verify.output.file.path}",
					AllowedExtensions: []string{".csv"},
				},
			},
		)
	}
	draft.Output = "${steps.verify.output}"
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	_, err = tenant.backend.Publish("main")
	require.NoError(t, err)
	require.NoError(t, f.directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		a := s.ServiceAccounts[account.ClientID]
		a.Grants[0].Versions = []int{2}
		s.ServiceAccounts[a.ClientID] = a
		return nil
	}))
	for _, group := range []string{"finance", "ops"} {
		user := access.User{ID: group, Email: group + "@example.test"}
		f.g.Verifier.(testVerifier)[group] = user
		require.NoError(t, f.directory.Update(ctx, func(s *access.State) error {
			o := s.Orgs[f.org]
			team := o.Teams[f.team]
			if team.Reviewers == nil {
				team.Reviewers = map[string]access.ReviewMember{}
			}
			team.Reviewers[user.Email] = access.ReviewMember{
				Email:   user.Email,
				Subject: user.ID,
				Group:   group,
				Role:    "reviewer",
			}
			o.Teams[f.team] = team
			s.Orgs[f.org] = o
			return nil
		}))
	}
	body := startBody()
	body["version"] = 2
	body["tags"] = []string{"invoice", "east", "priority"}
	start := f.call("POST", "/api/v1/runs", account.ClientID, "review-with-tags", body)
	require.Equal(t, 202, start.Code, start.Body.String())
	id := responseID(t, start)
	base := "/api/v1/review/teams/" + f.team + "/"
	var task reviewTask
	require.Eventually(t, func() bool {
		res := f.call("GET", base+"tasks", "finance", "", nil)
		var b struct{ Tasks []reviewTask }
		if json.Unmarshal(res.Body.Bytes(), &b) != nil || len(b.Tasks) != 1 {
			return false
		}
		task = b.Tasks[0]
		return true
	}, 12*time.Second, 150*time.Millisecond)
	require.Equal(t, "Avery", task.Fields[0].Value)
	require.Len(t, task.Tags, 3)
	detail := base + "runs/" + id + "?run=" + task.Run
	require.Equal(t, 404, f.call("GET", detail, "ops", "", nil).Code)
	require.NotContains(t, f.call("GET", detail, "finance", "", nil).Body.String(), "password")
	act := map[string]any{
		"workflow":   id,
		"run":        task.Run,
		"task":       task.TaskID,
		"request_id": uuid.NewString(),
		"operation":  "claim",
	}
	res := f.call("POST", base+"tasks", "finance", "", act)
	require.Equal(t, 200, res.Code, res.Body.String())
	var claim model.ReviewResult
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &claim))
	upload := func(name, group, data string) *httptest.ResponseRecorder {
		q := url.Values{"workflow": {id}, "run": {task.Run}, "task": {task.TaskID}}
		req := httptest.NewRequest("PUT", base+"files?"+q.Encode(), bytes.NewBufferString(data))
		req.Header.Set("Authorization", "Bearer "+group)
		req.Header.Set(
			"Content-Disposition",
			mime.FormatMediaType("attachment", map[string]string{"filename": name}),
		)
		res := httptest.NewRecorder()
		f.g.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, 409, upload("invoice.csv", "ops", "abc").Code)
	require.Equal(t, 422, upload("invoice.exe", "finance", "abc").Code)
	require.Equal(t, 413, upload("invoice.csv", "finance", "this exceeds sixteen bytes").Code)
	act["operation"] = "approve"
	act["reason"] = "Checked"
	act["request_id"] = uuid.NewString()
	act["values"] = map[string]any{"contact": "Alex"}
	require.Equal(t, 409, f.call("POST", base+"tasks", "finance", "", act).Code)
	res = upload("invoice.csv", "finance", "id,amount")
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, 200, upload("invoice.csv", "finance", "id,amount").Code)
	require.Equal(t, 409, upload("invoice.csv", "finance", "replacement").Code)
	act["file_lease"] = claim.ClaimUntil
	act["request_id"] = uuid.NewString()
	res = f.call("POST", base+"tasks", "finance", "", act)
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, 200, f.call("POST", base+"tasks", "finance", "", act).Code)
	act["reason"] = "altered"
	require.Equal(t, 409, f.call("POST", base+"tasks", "finance", "", act).Code)
	var result model.RunResult
	require.NoError(t, c.GetWorkflow(ctx, id, task.Run).Get(ctx, &result))
	value := result.Output.(map[string]any)
	require.Equal(t, "Alex", value["values"].(map[string]any)["contact"])
	ref := value["file"].(map[string]any)
	require.Eventually(t, func() bool {
		return bytes.Contains(
			f.call("GET", detail, "finance", "", nil).Body.Bytes(),
			[]byte(`"status":"completed"`),
		)
	}, 10*time.Second, 100*time.Millisecond)
	require.NoError(
		t,
		tenant.server.buildReviewReport(
			ctx,
			f.team,
			nil,
			reportCutoff(time.Now().Add(24*time.Hour)),
		),
	)
	report := f.call("GET", base+"reports?scope=mine", "finance", "", nil)
	require.Equal(t, 200, report.Code)
	var page struct{ Rows []reviewVisit }
	require.NoError(t, json.Unmarshal(report.Body.Bytes(), &page))
	require.Len(t, page.Rows, 1)
	require.Equal(t, "approve", page.Rows[0].Outcome)
	require.NotEmpty(t, page.Rows[0].FirstClaim)
	require.NotEmpty(t, page.Rows[0].Ended)
	require.NotContains(t, report.Body.String(), "Alex")
	require.NotContains(
		t,
		f.call("GET", base+"reports?scope=mine", "ops", "", nil).Body.String(),
		id,
	)
	archivePath := "review/" + filepath.Base(ref["path"].(string))
	if connected {
		require.Equal(
			t,
			base64.StdEncoding.EncodeToString([]byte("id,amount")),
			result.Steps["read-receipt"].Output.(map[string]any)["content_base64"],
		)
		require.Equal(t, "receipts", ref["connection_id"])
		require.Equal(t, "incoming", filepath.Dir(ref["path"].(string)))
		archivePath = "storage/receipts/" + ref["path"].(string)
		root = filepath.Join(root, task.Run)
	}
	require.Equal(t, map[string]string{archivePath: "id,amount"}, downloadArchive(t, f, id))
	data, err := os.ReadFile(filepath.Join(root, ref["path"].(string)))
	require.NoError(t, err)
	require.Equal(t, "id,amount", string(data))

	res = f.call("GET", detail, "finance", "", nil)
	require.Contains(t, res.Body.String(), `"operation":"approve"`)
	require.NotContains(t, res.Body.String(), "id,amount")
	require.Contains(t, f.call("GET", base+"runs", "finance", "", nil).Body.String(), id)
	require.NotContains(t, f.call("GET", base+"runs", "ops", "", nil).Body.String(), id)
}
