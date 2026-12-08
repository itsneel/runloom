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

func local(ctx context.Context, c Connection, team, root string, op Operation, data []byte) (Result, error) {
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
	case "write":
		name := path.Join(path.Dir(op.Path), ".runloom-"+rand.Text())
		f, err := volume.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return result, err
		}
		defer volume.Remove(name)
		_, err = f.Write(data)
		closeErr := f.Close()
		if err != nil {
			return result, err
		}
		if closeErr != nil {
			return result, closeErr
		}
		return result, volume.Rename(name, op.Path)
	case "list":
		result.Entries = []string{}
		d, err := volume.Open(op.Path)
		if err != nil {
			return result, err
		}
		defer d.Close()
		entries, err := d.ReadDir(MaxEntries + 1)
		if err != nil && !errors.Is(err, io.EOF) {
			return result, err
		}
		for _, entry := range entries {
			if len(result.Entries) == MaxEntries {
				result.Truncated = true
				break
			}
			result.Entries = append(result.Entries, path.Join(op.Path, entry.Name()))
		}
		return result, nil
	default:
		info, err := volume.Stat(op.Path)
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() {
			return result, errors.New("expected a regular file")
		}
		if op.Action == "delete" {
			return result, volume.Remove(op.Path)
		}
		f, err := volume.Open(op.Path)
		if err != nil {
			return result, err
		}
		return ReadResult(op.Path, f)
	}
}
