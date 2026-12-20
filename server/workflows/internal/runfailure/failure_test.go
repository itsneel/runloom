package runfailure

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	enum "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
)

func TestCatalogAndFallback(t *testing.T) {
	dc := converter.GetDefaultDataConverter()
	fc := temporal.NewDefaultFailureConverter(
		temporal.DefaultFailureConverterOptions{DataConverter: dc, EncodeCommonAttributes: true},
	)
	private := "private https://internal.invalid/?secret=abcdef"
	last := temporal.NewApplicationError(private, "HTTP_DNS_FAILED")
	for _, tc := range []struct {
		kind, code string
		err        error
	}{
		{"http", "HTTP_DNS_FAILED", last},
		{
			"http",
			"HTTP_RESPONSE_TIMEOUT",
			temporal.NewTimeoutError(enum.TIMEOUT_TYPE_START_TO_CLOSE, last),
		},
		{
			"http",
			"STEP_TIMEOUT",
			temporal.NewTimeoutError(enum.TIMEOUT_TYPE_SCHEDULE_TO_START, last),
		},
		{
			"http",
			"HTTP_STATUS_ERROR",
			temporal.NewNonRetryableApplicationError(
				private,
				"HTTPRequestError",
				nil,
				"HTTP_STATUS_ERROR",
			),
		},
		{
			"approval",
			"APPROVAL_TIMEOUT",
			temporal.NewNonRetryableApplicationError(private, "ApprovalTimeout", nil),
		},
		{"fail", "STEP_FAILED", temporal.NewApplicationError(private, private)},
	} {
		f := fc.ErrorToFailure(Close("check", tc.kind, tc.err))
		summary := Read(f, dc)
		require.Equal(t, "check", summary.StepID)
		require.Equal(t, tc.code, summary.ErrorCode)
		wire, _ := json.Marshal(summary)
		require.NotContains(t, string(wire), "private")
	}
	require.Equal(t, Unknown(), Read(nil, dc))
	require.Equal(t, Unknown(), Read(fc.ErrorToFailure(last), dc))
	for _, d := range []detail{{"valid", private}, {private, "STEP_FAILED"}} {
		require.Equal(
			t,
			Unknown(),
			Read(fc.ErrorToFailure(temporal.NewApplicationError(private, Type, d)), dc),
		)
	}
}
