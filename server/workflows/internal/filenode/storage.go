package filenode

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

type Connection struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Container string `json:"container"`
	Region    string `json:"region,omitempty"`
	Account   string `json:"account,omitempty"`
	Secret    string `json:"secret,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
	Writable  bool   `json:"writable"`
}

var cloudName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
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
	Path      string   `json:"path"`
	Content   *string  `json:"content_base64,omitempty"`
	Entries   []string `json:"entries,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

func ReadResult(name string, r io.ReadCloser) (Result, error) {
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return Result{}, err
	}
	if len(data) > MaxBytes {
		return Result{}, errors.New("file exceeds 64 KiB")
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	return Result{Path: name, Content: &encoded}, nil
}
func Execute(ctx context.Context, c Connection, team, secret, root string, op Operation) (Result, error) {
	if err := c.Validate(); err != nil {
		return Result{}, err
	}
	if err := op.Validate(true); err != nil {
		return Result{}, err
	}
	if c.ID != op.ConnectionID || !c.Writable && (op.Action == "write" || op.Action == "delete") {
		return Result{}, errors.New("operation is not permitted by this connection")
	}
	var data []byte
	if op.Action == "write" {
		var err error
		data, err = base64.StdEncoding.DecodeString(op.Content)
		if err != nil || len(data) > MaxBytes {
			return Result{}, errors.New("write requires base64 content up to 64 KiB")
		}
	}
	key := path.Join(c.Prefix, op.Path)
	if c.Provider == "nfs" {
		return local(ctx, c, team, root, op, data)
	}
	if op.Action == "list" {
		if key == "." {
			key = ""
		} else {
			key += "/"
		}
	}
	if c.Provider == "s3" {
		return amazon(ctx, c, secret, key, op, data)
	}
	return azure(ctx, c, secret, key, op, data)
}
