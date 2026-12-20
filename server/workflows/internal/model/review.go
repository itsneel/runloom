package model

import (
	"fmt"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strings"
)

type ReviewDeadline struct {
	DueSeconds          int    `json:"due_seconds"`
	RemindBeforeSeconds int    `json:"remind_before_seconds,omitempty"`
	RemindWho           string `json:"remind_who,omitempty"`
	EscalateTo          string `json:"escalate_to,omitempty"`
}

type ReviewField struct {
	Section  string           `json:"section,omitempty"`
	Optional bool             `json:"optional,omitempty"`
	ReadOnly bool             `json:"read_only,omitempty"`
	Choices  []string         `json:"choices,omitempty"`
	When     *ReviewCondition `json:"when,omitempty"`
	Key      string           `json:"key"`
	Label    string           `json:"label"`
	Type     string           `json:"type"`
	Source   string           `json:"source,omitempty"`
	Value    any              `json:"value,omitempty"`
}

var reviewKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")

func ValidateReviewFields(fields []ReviewField, group string) error {
	if len(fields) > 16 || len(fields) > 0 && group == "" {
		return fmt.Errorf("review fields require a group and allow up to 16 fields")
	}
	seen := map[string]bool{}
	for _, f := range fields {
		if !reviewKey.MatchString(f.Key) || seen[f.Key] || strings.TrimSpace(f.Label) == "" ||
			len(f.Label) > 120 ||
			len(f.Source) > 1024 ||
			f.Value != nil {
			return fmt.Errorf("invalid or duplicate review field %q", f.Key)
		}
		switch f.Type {
		case "text", "number", "boolean", "multiline", "choice":
		default:
			return fmt.Errorf("unsupported review field type %q", f.Type)
		}
		seen[f.Key] = true
	}
	return nil
}

func (f ReviewField) Accepts(v any) bool {
	switch f.Type {
	case "choice":
		s, ok := v.(string)
		return ok && slices.Contains(f.Choices, s)
	case "text", "multiline":
		s, ok := v.(string)
		return ok && len(s) <= 2000 && strings.TrimSpace(s) != ""
	case "number":
		switch n := v.(type) {
		case float64:
			return !math.IsInf(n, 0) && !math.IsNaN(n)
		case int, int32, int64:
			return true
		}
	case "boolean":
		_, ok := v.(bool)
		return ok
	}
	return false
}

func ValidReviewValues(fields []ReviewField, values map[string]any) bool {
	if len(fields) != len(values) {
		return false
	}
	for _, f := range fields {
		if !f.Accepts(values[f.Key]) {
			return false
		}
	}
	return true
}

type ReviewNode struct {
	Sequence   int    `json:"sequence"`
	Parent     int    `json:"parent,omitempty"`
	StepID     string `json:"step_id"`
	Name       string `json:"name,omitempty"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// ReviewActivity is operational metadata only. Never include answers, evidence,
// file names, reasons or the text of a prompt in a reporting event.
type ReviewActivity struct {
	Task       string `json:"task"`
	Group      string `json:"group"`
	Action     string `json:"action"`
	At         string `json:"at"`
	Actor      string `json:"actor,omitempty"`
	DueAt      string `json:"due_at,omitempty"`
	ClaimUntil string `json:"claim_until,omitempty"`
}

type ReviewEvent struct {
	FromGroup string   `json:"from_group,omitempty"`
	Changed   []string `json:"changed_fields,omitempty"`
	Task      string   `json:"task"`
	Group     string   `json:"group"`
	Sequence  int      `json:"sequence,omitempty"`
	Operation string   `json:"operation"`
	Actor     string   `json:"actor"`
	At        string   `json:"at"`
}

type ReviewUpload struct {
	ConnectionID string   `json:"connection_id,omitempty"`
	Folder       string   `json:"folder,omitempty"`
	Extensions   []string `json:"extensions"`
	MaxBytes     int64    `json:"max_size_bytes,omitempty"`
}
type ReviewFile struct {
	ConnectionID string `json:"connection_id,omitempty"`
	Name         string `json:"name"`
	Path         string `json:"path"`
	Size         int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
}

var extensionPattern = regexp.MustCompile(`^\.[a-z0-9]{1,12}(\.[a-z0-9]{1,12})?$`)

var uploadConnectionID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func (u ReviewUpload) Valid() bool {
	if u.ConnectionID != "" && !uploadConnectionID.MatchString(u.ConnectionID) {
		return false
	}
	if u.Folder != "" &&
		(u.ConnectionID == "" || len(u.Folder) > 900 || !fs.ValidPath(u.Folder) ||
			strings.ContainsAny(u.Folder, "\\\x00") || strings.Contains(u.Folder, "${")) {
		return false
	}

	if len(u.Extensions) == 0 || len(u.Extensions) > 16 || u.MaxBytes < 0 {
		return false
	}
	seen := map[string]bool{}
	for _, ext := range u.Extensions {
		if !extensionPattern.MatchString(ext) || seen[ext] {
			return false
		}
		seen[ext] = true
	}
	return true
}

func (u ReviewUpload) Extension(name string) string {
	var longest string
	for _, ext := range u.Extensions {
		if len(ext) > len(longest) && len(name) > len(ext) &&
			strings.HasSuffix(strings.ToLower(name), ext) {
			longest = ext
		}
	}
	return longest
}
