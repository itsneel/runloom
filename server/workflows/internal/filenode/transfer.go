package filenode

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
)

// Public policy errors contain no provider response, credentials or object path.
var ErrFileSize = errors.New("file exceeds the node or deployment size limit")

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// Copy at most limit bytes and probe one extra byte without staging it.
func copyLimited(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit))
	if err != nil || n < limit {
		return n, err
	}
	var extra [1]byte
	if _, err = io.ReadFull(src, extra[:]); err == io.EOF {
		return n, nil
	}
	if err != nil {
		return n, err
	}
	return n, ErrFileSize
}

func transfer(
	ctx context.Context,
	op Operation,
	limit int64,
	open func(string) (io.ReadCloser, error),
	put func(io.ReadSeeker) error,
) (Result, error) {
	result := Result{Path: op.Path}
	if op.Action == "write" && op.upload != nil {
		info, err := op.upload.Stat()
		if err != nil {
			return result, err
		}
		if info.Size() < 1 || info.Size() > limit {
			return result, ErrFileSize
		}
		if _, err := op.upload.Seek(0, io.SeekStart); err != nil {
			return result, err
		}
		result.SizeBytes = info.Size()
		return result, put(op.upload)
	}
	if op.Action == "write" && op.SourcePath == "" {
		data, err := base64.StdEncoding.DecodeString(op.Content)
		if err != nil {
			return result, errors.New("invalid base64 file content")
		}
		if len(data) > InlineBytes || int64(len(data)) > limit {
			return result, ErrFileSize
		}
		return result, put(bytes.NewReader(data))
	}
	source := op.Path
	if op.Action == "write" {
		source = op.SourcePath
	}
	f, err := open(source)
	if err != nil {
		return result, err
	}
	defer f.Close()
	reader := contextReader{ctx, f}
	if op.Action == "read" {
		if op.download != nil {
			_, err := copyLimited(op.download, reader, limit)
			return result, err
		}
		head, err := io.ReadAll(io.LimitReader(reader, min(limit, InlineBytes)+1))
		if err != nil {
			return result, err
		}
		if int64(len(head)) > limit {
			return result, ErrFileSize
		}
		if len(head) <= InlineBytes {
			encoded := base64.StdEncoding.EncodeToString(head)
			result.SizeBytes = int64(len(head))
			result.Content = &encoded
			return result, nil
		}
		tail, err := copyLimited(io.Discard, reader, limit-int64(len(head)))
		if err != nil {
			return result, err
		}
		result.ConnectionID = op.ConnectionID
		result.SizeBytes = int64(len(head)) + tail
		return result, nil
	}
	// Verify a complete source before replacing the destination, including when both paths are
	// equal.
	tmp, err := os.CreateTemp("", "runloom-file-*")
	if err != nil {
		return result, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = copyLimited(tmp, reader, limit); err != nil {
		return result, err
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return result, err
	}
	return result, put(tmp)
}

func (r *Result) addEntry(op Operation, name string) bool {
	if !op.allows(name) {
		return true
	}
	if len(r.Entries) == MaxEntries {
		r.Truncated = true
		return false
	}
	r.Entries = append(r.Entries, name)
	return true
}
