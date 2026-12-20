package activities

import (
	"context"

	"go.temporal.io/sdk/temporal"

	"github.com/itsneel/runloom/workflows/internal/mailnode"
	"github.com/itsneel/runloom/workflows/internal/model"
)

type Email struct{ Sender *mailnode.Sender }

func (a *Email) Send(ctx context.Context, input model.EmailActivityInput) (mailnode.Result, error) {
	result, err := a.Sender.Send(ctx, input.Message)
	if err != nil {
		if _, rejected := err.(mailnode.RejectedBeforeData); rejected {
			return result, temporal.NewNonRetryableApplicationError(
				err.Error(),
				"EmailError",
				nil,
				"rejected-before-data",
			)
		}
		return result, temporal.NewNonRetryableApplicationError(err.Error(), "EmailError", nil)
	}
	return result, nil
}
