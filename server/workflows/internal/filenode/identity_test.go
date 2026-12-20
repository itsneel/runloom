package filenode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkloadIdentityBoundary(t *testing.T) {
	c := Connection{
		ID:        "files",
		AuthMode:  WorkloadIdentity,
		Provider:  "s3",
		Container: "example-files",
		Region:    "us-east-1",
		Prefix:    "reports",
	}
	require.NoError(t, c.Validate())
	t.Setenv("RUNLOOM_STORAGE_IDENTITY_GRANTS", "")
	require.Error(t, c.AuthorizeIdentity("general"))
	t.Setenv(
		"RUNLOOM_STORAGE_IDENTITY_GRANTS",
		`[{"provider":"s3","team":"general","container":"example-files",`+
			`"region":"us-east-1","basePath":"reports"}]`,
	)
	require.NoError(t, c.AuthorizeIdentity("general"))
	require.Error(t, c.AuthorizeIdentity("other"))
	scoped, err := c.ForRun("00000000-0000-4000-8000-000000000001")
	require.NoError(t, err)
	require.NoError(t, scoped.AuthorizeIdentity("general"))
	for _, prefix := range []string{"", "reports-old"} {
		outside := c
		outside.Prefix = prefix
		require.Error(t, outside.AuthorizeIdentity("general"))
	}
	c.Writable = true
	require.Error(t, c.AuthorizeIdentity("general"))
	c.Secret = "team-key"
	require.Error(t, c.Validate())
	c.AuthMode = ""
	require.NoError(t, c.Validate())
	require.NoError(t, c.AuthorizeIdentity("general"))
	c.Secret = ""
	require.Error(t, c.Validate())
}

func TestKeylessS3ProbeAndFileRead(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).
			Encode(map[string]string{
				"AccessKeyId":     "local-test",
				"SecretAccessKey": "local-secret",
				"Token":           "local-token",
				"Expiration":      "2099-01-01T00:00:00Z",
			})
	}))
	defer provider.Close()
	requests := 0
	var prefixes []string
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Contains(t, r.Header.Get("Authorization"), "Credential=local-test/")
		requests++
		if r.URL.Query().Get("list-type") == "2" {
			prefixes = append(prefixes, r.URL.Query().Get("prefix"))
			w.Header().Set("Content-Type", "application/xml")
			w.Write([]byte("<ListBucketResult/>"))
			return
		}
		w.Write([]byte("abc"))
	}))
	defer storage.Close()
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{
		"AWS_ACCESS_KEY_ID",
		"AWS_SECRET_ACCESS_KEY",
		"AWS_PROFILE",
		"AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_ROLE_ARN",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", provider.URL)
	t.Setenv("AWS_ENDPOINT_URL_S3", storage.URL)
	t.Setenv(
		"RUNLOOM_STORAGE_IDENTITY_GRANTS",
		`[{"team":"general","provider":"s3","region":"us-east-1","container":"bucket",`+
			`"basePath":"/"}]`,
	)
	c := Connection{
		ID:        "files",
		AuthMode:  WorkloadIdentity,
		Provider:  "s3",
		Container: "bucket",
		Region:    "us-east-1",
	}
	require.NoError(t, Probe(context.Background(), c, "general", "", ""))
	op := Operation{
		ConnectionID:      "files",
		Action:            "read",
		Path:              "example.txt",
		AllowedExtensions: []string{".txt"},
	}
	result, err := Execute(context.Background(), c, "general", "", "", op, 100)
	require.NoError(t, err)
	require.Equal(t, "YWJj", *result.Content)
	require.Error(t, Probe(context.Background(), c, "other", "", ""))
	require.Equal(t, 2, requests)
	// Platform-owned records authorize just the saved location, even with no Helm grants.
	t.Setenv("RUNLOOM_STORAGE_IDENTITY_GRANTS", "")
	c.Prefix = "incoming"
	managed, ok := c.ForManagedTeam("finance", true, false)
	require.True(t, ok)
	require.NoError(t, Probe(t.Context(), managed, "finance", "", ""))
	require.Equal(t, "incoming/finance/", prefixes[len(prefixes)-1])
	require.ErrorIs(t, Probe(t.Context(), managed, "other", "", ""), errIdentityGrant)
	scoped, err := managed.ForRun("00000000-0000-4000-8000-000000000001")
	require.NoError(t, err)
	require.NoError(t, Probe(t.Context(), scoped, "finance", "", ""))
	require.Equal(
		t,
		"incoming/finance/00000000-0000-4000-8000-000000000001/",
		prefixes[len(prefixes)-1],
	)
}
