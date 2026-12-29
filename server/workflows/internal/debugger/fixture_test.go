package debugger

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNestedPreviewRedaction(t *testing.T) {
	safe, err := Sanitize(
		map[string]any{
			"items": []any{
				map[string]any{
					"AWSSECRETKEY":  "never",
					"session_token": "never",
					"attachment":    "never",
					"text":          "Bearer never",
					"url":           "https://test.example/?x=never",
					"count":         42,
				},
			},
		},
	)
	require.NoError(t, err)
	require.NotContains(t, fmt.Sprint(safe), "never")
	require.Contains(t, fmt.Sprint(safe), "42")
	_, err = Sanitize(map[string]any{"raw": strings.Repeat("x", MaxBytes+1)})
	require.Error(t, err)
}

func TestPinScopeAndInvalidation(t *testing.T) {
	key := Binding{
		Owner:       "editor",
		Team:        "a",
		Draft:       "invoice",
		Occurrence:  "charge",
		Fingerprint: "v1",
	}
	f, err := Pin(key, map[string]any{"ok": true})
	require.NoError(t, err)
	require.True(t, f.Matches(key))
	changed := key
	changed.Team = "b"
	require.False(t, f.Matches(changed))
	changed = key
	changed.Fingerprint = "v2"
	require.False(t, f.Matches(changed))
	_, err = Pin(key, map[string]any{"secret": "never"})
	require.Error(t, err)
}
