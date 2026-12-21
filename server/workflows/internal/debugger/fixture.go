// Package debugger contains simulation-only workflow helpers. Values passed to
// Studio or retained by a session must be bounded and sanitized first.
package debugger

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/definition"
)

// MaxBytes bounds a single retained occurrence or pin.
const MaxBytes = 16 << 10

var privateText = regexp.MustCompile(
	`(?i)(?:bearer\s|basic\s|-----BEGIN .*PRIVATE KEY|data:[^,]*;base64,|` +
		`://[^ ]*[?@]|\b(?:password|token|secret|api[_-]?key)\s*[=:])`,
)

// Binding associates a temporary fixture with the authenticated editor and
// graph fingerprint. The server derives these fields from the current request.
type Binding struct {
	Owner, Team, Draft, Occurrence, Fingerprint string
}

// Fixture is a sanitized copy, never a pointer into an editor's sample.
type Fixture struct {
	Binding Binding
	Result  map[string]any
}

// Matches verifies ownership, node identity and dependency freshness.
func (f Fixture) Matches(b Binding) bool {
	return f.Binding == b && b.Owner != "" && b.Team != "" && b.Draft != "" && b.Occurrence != "" &&
		b.Fingerprint != ""
}

// Pin rejects incomplete results so a redaction marker cannot become real input.
func Pin(b Binding, result map[string]any) (Fixture, error) {
	safe, err := Sanitize(result)
	f := Fixture{Binding: b, Result: safe}
	if err != nil || result == nil || !f.Matches(b) || hasMask(safe) {
		return Fixture{}, errors.New("use a complete synthetic response for this node")
	}
	return f, nil
}

// Sanitize applies the same rules at every object and array depth.
func Sanitize(v map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > MaxBytes {
		return nil, errors.New("debug values must fit in 16 KiB")
	}
	var copyValue map[string]any
	if err = json.Unmarshal(raw, &copyValue); err != nil {
		return nil, err
	}
	if copyValue == nil {
		return nil, nil
	}
	mask(copyValue)
	return copyValue, nil
}

func mask(v any) any {
	switch a := v.(type) {
	case map[string]any:
		for k, child := range a {
			key := strings.ToLower(k)
			if definition.IsBlockedUnredactedKey(k) || definition.IsHeuristicRedactedKey(k) ||
				strings.Contains(key, "attachment") ||
				strings.Contains(key, "base64") {
				a[k] = "[REDACTED]"
			} else {
				a[k] = mask(child)
			}
		}
	case []any:
		for i, child := range a {
			a[i] = mask(child)
		}
	case string:
		if privateText.MatchString(a) {
			return "[REDACTED]"
		}
	}
	return v
}

func hasMask(v any) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, "[REDACTED]") || strings.Contains(x, "[TRUNCATED]")
	case map[string]any:
		for _, child := range x {
			if hasMask(child) {
				return true
			}
		}
	case []any:
		for _, child := range x {
			if hasMask(child) {
				return true
			}
		}
	}
	return false
}
