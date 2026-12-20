package engine

import (
	"errors"
	"fmt"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
)

// Carry the leaf step with the error, never on shared interpreter state.
// A recovered parallel branch or a failed cleanup can finish after the cause.
type failedStep struct {
	error
	id, kind string
}

func (e *failedStep) Unwrap() error { return e.error }

func atStep(step model.Step, err error) error {
	var leaf *failedStep
	if errors.As(err, &leaf) || temporal.IsCanceledError(err) ||
		errors.Is(err, workflow.ErrCanceled) {
		return err
	}
	return &failedStep{err, step.ID, step.Type}
}

func terminalFailure(err error) error {
	var leaf *failedStep
	if !errors.As(err, &leaf) {
		return err
	}
	if err == leaf {
		err = leaf.error
	}
	return runfailure.Close(leaf.id, leaf.kind, err)
}

// Preserve node and signal webhook filter values for enclosing steps.
func failureType(err error) string {
	if leaf, ok := err.(*failedStep); ok {
		err = leaf.error
	}
	return fmt.Sprintf("%T", err)
}
