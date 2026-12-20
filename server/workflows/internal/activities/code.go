package activities

import (
	"context"
	"errors"

	"go.temporal.io/sdk/temporal"

	"github.com/itsneel/runloom/workflows/internal/codeexec"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func Code(ctx context.Context, input model.CodeActivityInput) (any, error) {
	output, err := codeexec.Execute(ctx, input)
	if err == nil {
		return output, nil
	}
	if errors.Is(err, codeexec.ErrBusy) || errors.Is(err, codeexec.ErrUnavailable) {
		return nil, err
	}
	return nil, temporal.NewNonRetryableApplicationError(err.Error(), "JavaScriptError", nil)
}
