package filenode

import (
	"errors"
	"io/fs"
	"regexp"
	"strings"
)

const MaxBytes = 64 * 1024
const MaxEntries = 100

var connectionID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

type Operation struct {
	ConnectionID string `json:"connection_id"`
	Action       string `json:"operation"`
	Path         string `json:"path"`
	Content      string `json:"content,omitempty"`
}

func (o Operation) Validate(resolved bool) error {
	if !connectionID.MatchString(o.ConnectionID) {
		return errors.New("select a storage connection")
	}
	switch o.Action {
	case "read", "list", "delete":
		if o.Content != "" {
			return errors.New("only write accepts content")
		}
	case "write":
		if len(o.Content) > ((MaxBytes+2)/3)*4 {
			return errors.New("file content exceeds 64 KiB")
		}
	default:
		return errors.New("unsupported file operation")
	}
	if o.Path == "" || len(o.Path) > 1024 {
		return errors.New("a relative file path is required")
	}
	if resolved || !strings.Contains(o.Path, "${") {
		if !fs.ValidPath(o.Path) || strings.ContainsAny(o.Path, "\\\x00") || (o.Path == "." && o.Action != "list") {
			return errors.New("path must stay within the storage connection")
		}
	}
	return nil
}
