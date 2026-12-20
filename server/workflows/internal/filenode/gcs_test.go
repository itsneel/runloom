package filenode

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

type storageTransport func(*http.Request) (*http.Response, error)

func (f storageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleStorageFileOperations(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	encoded, err := json.Marshal(map[string]string{
		"type":           "service_account",
		"client_email":   "files@example.test",
		"private_key_id": "test-key",
		"token_uri":      googleTokenURL,
		"private_key": string(
			pem.EncodeToMemory(
				&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)},
			),
		),
	})
	require.NoError(t, err)
	data := "abc"
	deleted := false
	resp := func(body string) *http.Response {
		return &http.Response{
			StatusCode:    200,
			Header:        http.Header{"Content-Type": {"application/json"}},
			Body:          io.NopCloser(strings.NewReader(body)),
			ContentLength: int64(len(body)),
		}
	}
	client := &http.Client{
		Transport: storageTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() == googleTokenURL {
				require.Equal(t, "POST", r.Method)
				require.NotEmpty(t, r.FormValue("assertion"))
				return resp(
					`{"access_token":"test-only","token_type":"Bearer","expires_in":3600}`,
				), nil
			}
			require.Equal(t, "storage.googleapis.com", r.URL.Host)
			require.Equal(t, "Bearer test-only", r.Header.Get("Authorization"))
			q := r.URL.Query()
			switch r.Method {
			case "GET":
				if q.Get("alt") == "media" {
					require.Equal(
						t,
						"/storage/v1/b/demo.bucket/o/reports%2Fdata.txt",
						r.URL.EscapedPath(),
					)
					return resp(data), nil
				}
				require.Equal(t, "reports/", q.Get("prefix"))
				if q.Get("pageToken") == "" {
					return resp(
						`{"nextPageToken":"next","items":[{"name":"reports/ignore.bin"}]}`,
					), nil
				}
				require.Equal(t, "next", q.Get("pageToken"))
				return resp(`{"items":[{"name":"reports/data.txt"}]}`), nil
			case "POST":
				require.Equal(t, "/upload/storage/v1/b/demo.bucket/o", r.URL.Path)
				require.Equal(t, "media", q.Get("uploadType"))
				require.Equal(t, "reports/copy.txt", q.Get("name"))
				b, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				data = string(b)
			case "DELETE":
				require.Equal(
					t,
					"/storage/v1/b/demo.bucket/o/reports%2Fcopy.txt",
					r.URL.EscapedPath(),
				)
				deleted = true
			default:
				t.Fatalf("unexpected method %s", r.Method)
			}
			return resp("{}"), nil
		}),
	}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	c := Connection{
		ID:        "reports",
		Provider:  "gcs",
		Container: "demo.bucket",
		Prefix:    "reports",
		Secret:    "bucket-key",
		Writable:  true,
	}
	op := Operation{
		ConnectionID:      c.ID,
		Action:            "list",
		Path:              ".",
		AllowedExtensions: []string{".txt"},
	}
	run := func(limit int64) (Result, error) {
		return Execute(ctx, c, "team", string(encoded), "", op, limit)
	}
	result, err := run(100)
	require.NoError(t, err)
	require.Equal(t, []string{"data.txt"}, result.Entries)
	op.Action, op.Path = "read", "data.txt"
	result, err = run(100)
	require.NoError(t, err)
	require.Equal(t, "YWJj", *result.Content)
	_, err = run(2)
	require.ErrorIs(t, err, ErrFileSize)
	op.Action, op.Path, op.SourcePath = "write", "copy.txt", "data.txt"
	_, err = run(100)
	require.NoError(t, err)
	require.Equal(t, "abc", data)
	op.SourcePath, op.Content = "", "bmV3"
	_, err = run(100)
	require.NoError(t, err)
	require.Equal(t, "new", data)
	op.Action, op.Content = "delete", ""
	c.Writable = false
	_, err = run(100)
	require.Error(t, err)
	require.False(t, deleted)
	c.Writable = true
	_, err = run(100)
	require.NoError(t, err)
	require.True(t, deleted)
	_, err = Execute(
		ctx,
		c,
		"team",
		strings.Replace(string(encoded), googleTokenURL, "https://example.test/token", 1),
		"",
		op,
		100,
	)
	require.EqualError(t, err, "invalid Google Cloud service account credential")
}
