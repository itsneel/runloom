package filenode

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

type Connection struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Provider  string `json:"provider"`
	Container string `json:"container"`
	Region    string `json:"region,omitempty"`
	Account   string `json:"account,omitempty"`
	Secret    string `json:"secret,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
	Writable  bool   `json:"writable"`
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

var regionName = regexp.MustCompile(`^[a-z]{2}(-[a-z0-9]+)+-[0-9]+$`)
var accountName = regexp.MustCompile(`^[a-z0-9]{3,24}$`)

func (c Connection) Validate() error {
	if !connectionID.MatchString(c.ID) || (c.Prefix != "" && (!fs.ValidPath(c.Prefix) || strings.ContainsAny(c.Prefix, "\\\x00") || c.Prefix == ".")) {
		return errors.New("invalid connection ID or relative prefix")
	}
	switch c.Provider {
	case "s3":
		if !cloudName.MatchString(c.Container) || !regionName.MatchString(c.Region) || c.Secret == "" {
			return errors.New("S3 requires a bucket, region and credential secret")
		}
	case "gcs":
		if !validGoogleBucket(c.Container) || c.Secret == "" {
			return errors.New("Google Cloud Storage requires a bucket and a team credential secret")
		}
	case "azure":
		if !cloudName.MatchString(c.Container) || !accountName.MatchString(c.Account) || c.Secret == "" {
			return errors.New("Azure requires a storage account, container and credential secret")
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

type Result struct {
	Path         string   `json:"path"`
	ConnectionID string   `json:"connection_id,omitempty"`
	SizeBytes    int64    `json:"size_bytes,omitempty"`
	Content      *string  `json:"content_base64,omitempty"`
	Entries      []string `json:"entries,omitzero"`
	Truncated    bool     `json:"truncated"`
}

func Execute(ctx context.Context, c Connection, team, secret, root string, op Operation, deploymentLimit int64) (Result, error) {
	if err := c.Validate(); err != nil {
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
