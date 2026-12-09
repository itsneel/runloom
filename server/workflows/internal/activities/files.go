package activities

import (
	"context"
	"errors"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"go.temporal.io/sdk/temporal"
)

type Files struct {
	MaxBytes  int64
	Directory access.Repository
	Secrets   *access.SecretVault
}

func (f *Files) Execute(ctx context.Context, team string, op filenode.Operation) (filenode.Result, error) {
	var empty filenode.Result
	state, _, err := f.Directory.Module("secrets").ReadOwned(ctx)
	if err != nil {
		return empty, temporal.NewNonRetryableApplicationError("storage settings unavailable", "FileError", nil)
	}
	stored, ok := state.StorageConnections[team+"/"+op.ConnectionID]
	if !ok || team == "" || stored.TeamID != team {
		return empty, temporal.NewNonRetryableApplicationError("storage connection unavailable", "FileError", nil)
	}
	var secret string
	if stored.Connection.Secret != "" {
		if f.Secrets == nil {
			return empty, temporal.NewNonRetryableApplicationError("storage credentials unavailable", "FileError", nil)
		}
		secret, err = f.Secrets.Resolve(ctx, team, stored.Connection.Secret)
		if err != nil {
			return empty, temporal.NewNonRetryableApplicationError("storage credentials unavailable", "FileError", nil)
		}
	}
	result, err := filenode.Execute(ctx, stored.Connection, team, secret, filenode.MountRoot, op, f.MaxBytes)
	if errors.Is(err, filenode.ErrFileSize) {
		return empty, temporal.NewNonRetryableApplicationError(err.Error(), "FileError", nil)
	}
	if err != nil {
		return empty, temporal.NewNonRetryableApplicationError("file operation failed; check connection permissions, path and size limit", "FileError", nil)
	}
	return result, nil
}
