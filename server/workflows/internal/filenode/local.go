package filenode

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const MountRoot = "/var/run/runloom-storage"

func local(
	ctx context.Context,
	c Connection,
	team, root string,
	op Operation,
	limit int64,
) (Result, error) {
	result := Result{Path: op.Path}
	if team == "" || team == "." || team == ".." || strings.ContainsAny(team, "/\\") {
		return result, errors.New("invalid storage team")
	}
	volume, err := os.OpenRoot(filepath.Join(root, team, c.Container))
	if err != nil {
		return result, err
	}
	defer volume.Close()
	if c.Prefix != "" {
		if op.Action == "write" {
			if err := volume.MkdirAll(c.Prefix, 0o700); err != nil {
				return result, err
			}
		}
		info, err := volume.Lstat(c.Prefix)
		if errors.Is(err, os.ErrNotExist) && op.Action == "list" && op.Path == "." && !op.probe {
			result.Entries = []string{}
			return result, nil
		}
		if err != nil {
			return result, err
		}
		if !info.IsDir() {
			return result, errors.New("storage folder must be a directory")
		}
		sub, err := volume.OpenRoot(c.Prefix)
		if err != nil {
			return result, err
		}
		defer sub.Close()
		volume = sub
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	switch op.Action {
	case "read", "write":
		open := func(name string) (io.ReadCloser, error) {
			info, err := volume.Stat(name)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, errors.New("expected a regular file")
			}
			if info.Size() > limit {
				return nil, ErrFileSize
			}
			return volume.Open(name)
		}
		put := func(reader io.ReadSeeker) error {
			if err := volume.MkdirAll(path.Dir(op.Path), 0o700); err != nil {
				return err
			}
			name := path.Join(path.Dir(op.Path), ".runloom-"+rand.Text())
			f, err := volume.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			defer volume.Remove(name)
			_, err = io.Copy(f, contextReader{ctx, reader})
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			return volume.Rename(name, op.Path)
		}
		return transfer(ctx, op, limit, open, put)
	case "list":
		result.Entries = []string{}
		d, err := volume.Open(op.Path)
		if err != nil {
			return result, err
		}
		defer d.Close()
		for {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			entries, err := d.ReadDir(MaxEntries)
			if op.probe && (err == nil || errors.Is(err, io.EOF)) {
				return result, nil
			}
			for _, entry := range entries {
				if !result.addEntry(op, path.Join(op.Path, entry.Name())) {
					return result, nil
				}
			}
			if errors.Is(err, io.EOF) {
				return result, nil
			}
			if err != nil {
				return result, err
			}
		}
	default:
		info, err := volume.Stat(op.Path)
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() {
			return result, errors.New("expected a regular file")
		}
		return result, volume.Remove(op.Path)
	}
}
