package api

import (
	"context"
	"time"

	enum "go.temporal.io/api/enums/v1"

	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
)

// Call only after authorization. Never follow a workflow ID to its latest
// execution. Expired history or an unavailable converter must not break status.
func (s *Server) failedRun(ctx context.Context, id, runID string) runfailure.Summary {
	if runID == "" {
		return runfailure.Unknown()
	}
	dc, err := protection.DataConverter()
	if err != nil {
		return runfailure.Unknown()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	it := s.temporal.GetWorkflowHistory(
		ctx,
		id,
		runID,
		false,
		enum.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
	)
	if it.HasNext() {
		event, err := it.Next()
		if err == nil {
			return runfailure.Read(
				event.GetWorkflowExecutionFailedEventAttributes().GetFailure(),
				dc,
			)
		}
	}
	return runfailure.Unknown()
}
