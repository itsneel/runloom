package activities

import (
	"context"
	"errors"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/filenode"
)

type Files struct {
	MountRoot string
	MaxBytes  int64
	Directory access.Repository
	Secrets   *access.SecretVault
}

func (f *Files) Execute(
	ctx context.Context,
	team string,
	op filenode.Operation,
) (filenode.Result, error) {
	var empty filenode.Result
	state, _, err := f.Directory.Module("secrets").ReadOwned(ctx)
	if err != nil {
		return empty, temporal.NewNonRetryableApplicationError(
			"storage settings unavailable",
			"FileError",
			nil,
		)
	}
	stored, ok := state.ResolveStorage(team, op.ConnectionID)
	if !ok || team == "" || stored.TeamID != team {
		return empty, temporal.NewNonRetryableApplicationError(
			"storage connection unavailable",
			"FileError",
			nil,
		)
	}
	var secret string
	if stored.Connection.Secret != "" {
		if f.Secrets == nil {
			return empty, temporal.NewNonRetryableApplicationError(
				"storage credentials unavailable",
				"FileError",
				nil,
			)
		}
		secret, err = f.Secrets.Resolve(ctx, team, stored.Connection.Secret)
		if err != nil {
			return empty, temporal.NewNonRetryableApplicationError(
				"storage credentials unavailable",
				"FileError",
				nil,
			)
		}
	}
	scoped, err := stored.Connection.ForRun(activity.GetInfo(ctx).WorkflowExecution.RunID)
	if err != nil {
		return empty, temporal.NewNonRetryableApplicationError(
			"invalid run storage location",
			"FileError",
			nil,
		)
	}
	result, err := filenode.Execute(ctx, scoped, team, secret, f.MountRoot, op, f.MaxBytes)
	if errors.Is(err, filenode.ErrFileSize) {
		return empty, temporal.NewNonRetryableApplicationError(err.Error(), "FileError", nil)
	}
	if err != nil {
		return empty, temporal.NewNonRetryableApplicationError(
			"file operation failed; check connection permissions, path and size limit",
			"FileError",
			nil,
		)
	}
	result.Location = scoped.Location()
	return result, nil
}
