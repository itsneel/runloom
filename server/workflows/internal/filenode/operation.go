package filenode

import (
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// InlineBytes bounds the bytes carried inside workflow history.
const (
	InlineBytes           = 64 * 1024
	DefaultMaxBytes int64 = 100_000_000
	MaxEntries            = 100
)

var connectionID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

var extension = regexp.MustCompile(`^\.[A-Za-z0-9]+(\.[A-Za-z0-9]+)*$`)

type Operation struct {
	upload            *os.File
	probe             bool
	download          io.Writer
	MaxSizeBytes      *int64   `json:"max_size_bytes,omitempty"`
	AllowedExtensions []string `json:"allowed_extensions"`
	SourcePath        string   `json:"source_path,omitempty"`
	ConnectionID      string   `json:"connection_id"`
	Action            string   `json:"operation"`
	Path              string   `json:"path"`
	Content           string   `json:"content,omitempty"`
}

func (o Operation) Validate(resolved bool) error {
	if !connectionID.MatchString(o.ConnectionID) {
		return errors.New("select a storage connection")
	}
	if o.MaxSizeBytes != nil && *o.MaxSizeBytes <= 0 {
		return errors.New("maximum file size must be positive")
	}
	if len(o.AllowedExtensions) == 0 {
		return errors.New("at least one allowed file extension is required")
	}
	if len(o.AllowedExtensions) > 64 {
		return errors.New("use at most 64 file extensions")
	}
	for _, ext := range o.AllowedExtensions {
		if len(ext) > 32 || !extension.MatchString(ext) {
			return errors.New("use dot-prefixed file extensions such as .csv or .tar.gz")
		}
	}
	switch o.Action {
	case "read", "list", "delete":
		if o.Content != "" || o.SourcePath != "" {
			return errors.New("only write accepts content or a source path")
		}
	case "write":
		if o.SourcePath != "" && o.Content != "" {
			return errors.New("choose either inline content or a source file")
		}
		if len(o.Content) > ((InlineBytes+2)/3)*4 {
			return errors.New("use a source file for content above 64 KiB")
		}
	default:
		return errors.New("unsupported file operation")
	}
	if err := o.validatePath(o.Path, resolved); err != nil {
		return err
	}
	if o.SourcePath != "" {
		return o.validatePath(o.SourcePath, resolved)
	}
	return nil
}

func (o Operation) allows(name string) bool {
	name = strings.ToLower(name)
	for _, ext := range o.AllowedExtensions {
		if strings.HasSuffix(name, strings.ToLower(ext)) {
			return true
		}
	}
	return false
}

func (o Operation) validatePath(name string, resolved bool) error {
	if name == "" || len(name) > 1024 {
		return errors.New("a relative file path is required")
	}
	if resolved || !strings.Contains(name, "${") {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") ||
			(name == "." && o.Action != "list") {
			return errors.New("path must stay within the storage connection")
		}
		if o.Action != "list" && !o.allows(name) {
			return errors.New("file extension is not allowed by this node")
		}
	}
	return nil
}

func DeploymentLimit(value string) (int64, error) {
	if value == "" {
		return DefaultMaxBytes, nil
	}
	mb, err := strconv.ParseInt(value, 10, 64)
	if err != nil || mb < 1 || mb > math.MaxInt64/1_000_000 {
		return 0, errors.New(
			"RUNLOOM_FILE_MAX_SIZE_MB must be a positive whole number of MB within int64 capacity",
		)
	}
	return mb * 1_000_000, nil
}

// Reference contains only a successfully observed file and the policy used to access it.
type Reference struct {
	ConnectionID string `json:"connection_id"`
	Location     string `json:"location"`
	Path         string `json:"path"`
	Extension    string `json:"extension"`
	MaxBytes     int64  `json:"max_bytes,omitempty"`
}

func (o Operation) References(location string, result map[string]any) []Reference {
	names := []string{o.Path, o.SourcePath}
	if o.Action == "list" {
		names = nil
		entries, _ := result["entries"].([]any)
		for _, entry := range entries {
			if name, ok := entry.(string); ok {
				names = append(names, name)
			}
		}
	}
	var refs []Reference
	for _, name := range names {
		if name == "" || name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
			continue
		}
		for _, ext := range o.AllowedExtensions {
			if strings.HasSuffix(strings.ToLower(name), strings.ToLower(ext)) {
				ref := Reference{
					ConnectionID: o.ConnectionID,
					Location:     location,
					Path:         name,
					Extension:    ext,
				}
				if o.MaxSizeBytes != nil {
					ref.MaxBytes = *o.MaxSizeBytes
				}
				refs = append(refs, ref)
				break
			}
		}
	}
	return refs
}
