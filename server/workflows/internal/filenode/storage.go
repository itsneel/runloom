package filenode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

type Connection struct {
	managedTeam   string
	existingFiles bool
	AuthMode      string `json:"auth_mode,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	Provider      string `json:"provider"`
	Container     string `json:"container"`
	Region        string `json:"region,omitempty"`
	Account       string `json:"account,omitempty"`
	Secret        string `json:"secret,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	Writable      bool   `json:"writable"`
}

var cloudName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

// Google permits dotted bucket names of up to 222 characters with 63-character labels.
var googleBucketLabel = regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)

func validGoogleBucket(name string) bool {
	if len(name) < 3 || len(name) > 222 || strings.Trim(name, "._-") != name {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !googleBucketLabel.MatchString(label) {
			return false
		}
	}
	return true
}

var (
	regionName  = regexp.MustCompile(`^[a-z]{2}(-[a-z0-9]+)+-[0-9]+$`)
	accountName = regexp.MustCompile(`^[a-z0-9]{3,24}$`)
)

func (c Connection) Validate() error {
	if !connectionID.MatchString(c.ID) ||
		(c.Prefix != "" && (!fs.ValidPath(c.Prefix) || strings.ContainsAny(c.Prefix, "\\\x00") ||
			c.Prefix == ".")) {
		return errors.New("invalid connection ID or base path")
	}
	if c.AuthMode == WorkloadIdentity {
		if c.Provider == "nfs" || c.Secret != "" {
			return errors.New("workload identity requires cloud storage without a team secret")
		}
	} else if c.AuthMode != "" && c.AuthMode != "secret" {
		return errors.New("unknown storage authentication mode")
	} else if c.Provider != "nfs" && c.Secret == "" {
		return errors.New("select a team credential secret or workload identity")
	}
	switch c.Provider {
	case "s3":
		if !cloudName.MatchString(c.Container) || !regionName.MatchString(c.Region) {
			return errors.New("S3 requires a bucket and region")
		}
	case "gcs":
		if !validGoogleBucket(c.Container) {
			return errors.New("Google Cloud Storage requires a bucket")
		}
	case "azure":
		if !cloudName.MatchString(c.Container) || !accountName.MatchString(c.Account) {
			return errors.New("Azure requires a storage account and container")
		}
	case "nfs":
		if !connectionID.MatchString(c.Container) || c.Secret != "" {
			return errors.New("NFS requires an operator-mounted volume name")
		}
	default:
		return errors.New("unsupported storage provider")
	}
	return nil
}

// Probe lists at most one page at the configured base path without returning object names.
func Probe(ctx context.Context, c Connection, team, secret, root string) error {
	op := Operation{
		ConnectionID:      c.ID,
		Action:            "list",
		Path:              ".",
		AllowedExtensions: []string{".probe"},
		probe:             true,
	}
	_, err := Execute(ctx, c, team, secret, root, op, DefaultMaxBytes)
	return err
}

// ForManagedTeam binds a platform-owned record to the authenticated team.
func (c Connection) ForManagedTeam(team string, global, existingFiles bool) (Connection, bool) {
	if team == "" || team == "." || !fs.ValidPath(team) || strings.ContainsAny(team, "/\\") ||
		c.AuthMode != WorkloadIdentity ||
		(existingFiles && (global || c.Writable)) {
		return Connection{}, false
	}
	if global {
		c.Prefix = path.Join(c.Prefix, team)
	}
	c.managedTeam, c.existingFiles = team, existingFiles
	return c, true
}

// ForRun appends the execution ID unless an assigned read-only feed uses existing files.
func (c Connection) ForRun(run string) (Connection, error) {
	if err := c.Validate(); err != nil {
		return c, err
	}
	id, err := uuid.Parse(run)
	if err != nil || id.String() != run {
		return c, errors.New("invalid storage run ID")
	}
	if !c.existingFiles {
		c.Prefix = path.Join(c.Prefix, run)
	}
	return c, nil
}

// WritePath generates a stable UUID filename for the same destination in one run.
// Preserve the longest allowed suffix so compound extensions still validate.
func (o Operation) WritePath(run string) string {
	extension := ""
	for _, ext := range o.AllowedExtensions {
		if len(ext) > len(extension) &&
			strings.HasSuffix(strings.ToLower(o.Path), strings.ToLower(ext)) {
			extension = o.Path[len(o.Path)-len(ext):]
		}
	}
	name := uuid.NewSHA1(uuid.NameSpaceURL, []byte(run+"\x00"+o.ConnectionID+"\x00"+o.Path))
	return path.Join(path.Dir(o.Path), name.String()+extension)
}

// Location identifies a physical destination without binding it to a display name or credential.
func (c Connection) Location() string {
	raw, _ := json.Marshal([]string{c.Provider, c.Container, c.Account, c.Region, c.Prefix})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Download shares the file node's provider, path validation and byte limit.
func Download(
	ctx context.Context,
	c Connection,
	team, secret, root string,
	op Operation,
	limit int64,
	dst io.Writer,
) error {
	if op.Action != "read" || dst == nil {
		return errors.New("expected a file read")
	}
	op.download = dst
	_, err := Execute(ctx, c, team, secret, root, op, limit)
	return err
}

// Upload writes a staged reviewer file through the same provider and scope checks as a File node.
func Upload(
	ctx context.Context,
	c Connection,
	team, secret, root string,
	op Operation,
	limit int64,
	file *os.File,
) error {
	if file == nil || op.Action != "write" || op.SourcePath != "" || op.Content != "" {
		return errors.New("expected a file upload")
	}
	op.upload = file
	_, err := Execute(ctx, c, team, secret, root, op, limit)
	return err
}

type Result struct {
	Location     string   `json:"storage_location,omitempty"`
	Path         string   `json:"path"`
	ConnectionID string   `json:"connection_id,omitempty"`
	SizeBytes    int64    `json:"size_bytes,omitempty"`
	Content      *string  `json:"content_base64,omitempty"`
	Entries      []string `json:"entries,omitzero"`
	Truncated    bool     `json:"truncated"`
}

func Execute(
	ctx context.Context,
	c Connection,
	team, secret, root string,
	op Operation,
	deploymentLimit int64,
) (Result, error) {
	if err := c.Validate(); err != nil {
		return Result{}, err
	}
	if err := c.AuthorizeIdentity(team); err != nil {
		return Result{}, err
	}
	if err := op.Validate(true); err != nil {
		return Result{}, err
	}
	if c.ID != op.ConnectionID || !c.Writable && (op.Action == "write" || op.Action == "delete") {
		return Result{}, errors.New("operation is not permitted by this connection")
	}
	if deploymentLimit <= 0 {
		return Result{}, errors.New("invalid deployment file limit")
	}
	limit := deploymentLimit
	if op.MaxSizeBytes != nil {
		limit = min(limit, *op.MaxSizeBytes)
	}
	key := path.Join(c.Prefix, op.Path)
	if c.Provider == "nfs" {
		return local(ctx, c, team, root, op, limit)
	}
	if op.Action == "list" {
		if key == "." {
			key = ""
		} else {
			key += "/"
		}
	}
	if c.Provider == "s3" {
		return amazon(ctx, c, secret, key, op, limit)
	}
	if c.Provider == "gcs" {
		return googleStorage(ctx, c, secret, key, op, limit)
	}
	return azure(ctx, c, secret, key, op, limit)
}
