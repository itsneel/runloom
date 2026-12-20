package api

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// The Studio host proxies the Management and Review dev servers. Browser
// requests use the real Auth handlers and a fresh, isolated membership store.
func TestReviewGroupBrowser(t *testing.T) {
	origin := os.Getenv("RUNLOOM_REVIEW_GROUPS_UI")
	if origin == "" {
		t.Skip("set RUNLOOM_REVIEW_GROUPS_UI to the local Studio dev server")
	}
	server := httptest.NewServer(membershipGateway(t))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		"node",
		"../../../../studio/projects/management/tests/review-groups.browser.mjs",
		origin,
		server.URL,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("review group journey: %v\n%s", err, out)
	}
}
