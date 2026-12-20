// Package runfailure defines the public, bounded projection of a failed run.
// The public detail carries only the step ID and a catalog key. Neither raw
// Temporal errors nor workflow-provided messages are public failure text.
package runfailure

import (
	"errors"
	"regexp"

	enum "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
)

const Type = "RunloomStepFailure"

type Summary struct {
	StepID    string `json:"step_id,omitempty"`
	ErrorCode string `json:"error_code"`
	Message   string `json:"message"`
}

type detail struct {
	StepID string `json:"step_id"`
	Code   string `json:"error_code"`
}

var (
	validID  = regexp.MustCompile("^[a-z][a-z0-9-]{0,63}$")
	messages = map[string]string{
		"HTTP_RESPONSE_TIMEOUT": "The external API did not finish responding before the step " +
			"deadline.",
		"HTTP_CONNECTION_TIMEOUT": "The connection to the external API timed out.",
		"HTTP_CONNECTION_FAILED":  "The connection to the external API failed.",
		"HTTP_TLS_FAILED":         "The external API certificate could not be verified.",
		"HTTP_DNS_FAILED":         "The external API host could not be resolved.",
		"HTTP_STATUS_ERROR":       "The external API returned an unhandled HTTP status.",
		"HTTP_REQUEST_ERROR":      "The external API request or response was invalid.",
		"APPROVAL_TIMEOUT":        "The approval deadline expired.",
		"CALLBACK_TIMEOUT":        "The callback deadline expired.",
		"SIGNAL_TIMEOUT":          "The signal deadline expired.",
		"PAUSE_TIMEOUT":           "The pause deadline expired.",
		"STEP_TIMEOUT":            "The step deadline expired.",
		"STEP_FAILED":             "The workflow step failed.",
		"EMAIL_BEFORE_DATA":       "The mail server refused the message before transmission.",
	}
)

func Unknown() Summary {
	return Summary{ErrorCode: "RUN_FAILED", Message: "The workflow run failed."}
}

func classify(kind string, err error) string {
	// A deadline may have a previous attempt's application error as its cause.
	for e := err; e != nil; e = errors.Unwrap(e) {
		switch v := e.(type) {
		case *temporal.ChildWorkflowExecutionError:
			return "STEP_FAILED"
		case *temporal.TimeoutError:
			if kind == "http" && v.TimeoutType() == enum.TIMEOUT_TYPE_START_TO_CLOSE {
				return "HTTP_RESPONSE_TIMEOUT"
			}
			return "STEP_TIMEOUT"
		case *temporal.ApplicationError:
			switch v.Type() {
			case "HTTP_RESPONSE_TIMEOUT",
				"HTTP_CONNECTION_TIMEOUT",
				"HTTP_CONNECTION_FAILED",
				"HTTP_DNS_FAILED",
				"HTTP_TLS_FAILED",
				"HTTP_STATUS_ERROR":
				if kind == "http" {
					return v.Type()
				}
			case "EmailError":
				var marker string
				if kind == "email" && v.HasDetails() && v.Details(&marker) == nil &&
					marker == "rejected-before-data" {
					return "EMAIL_BEFORE_DATA"
				}
			case "HTTPRequestError":
				if kind == "http" {
					var code string
					if v.HasDetails() && v.Details(&code) == nil && code == "HTTP_STATUS_ERROR" {
						return code
					}
					return "HTTP_REQUEST_ERROR"
				}
			case "ApprovalTimeout":
				return "APPROVAL_TIMEOUT"
			case "CallbackTimeout":
				return "CALLBACK_TIMEOUT"
			case "SignalTimeout":
				return "SIGNAL_TIMEOUT"
			case "PauseTimeout":
				return "PAUSE_TIMEOUT"
			}
			return "STEP_FAILED"
		}
	}
	return "STEP_FAILED"
}

// Close attaches the failing definition step after retries and error handlers
// finish. Keep the original error chain for internal diagnostics.
func Close(id, kind string, err error) error {
	code := classify(kind, err)
	app, ok := err.(*temporal.ApplicationError)
	return temporal.NewApplicationErrorWithOptions(
		messages[code],
		Type,
		temporal.ApplicationErrorOptions{
			Cause: err, NonRetryable: ok && app.NonRetryable(), Details: []any{detail{id, code}},
		},
	)
}

// Read only the execution's own close event. An inner cause might belong to a
// child workflow that the caller does not have permission to inspect.
func Read(f *failurepb.Failure, dc converter.DataConverter) Summary {
	info := f.GetApplicationFailureInfo()
	var d detail
	if info.GetType() != Type || info.GetDetails() == nil ||
		dc.FromPayloads(info.GetDetails(), &d) != nil ||
		!validID.MatchString(d.StepID) {
		return Unknown()
	}
	message, ok := messages[d.Code]
	if !ok {
		return Unknown()
	}
	return Summary{StepID: d.StepID, ErrorCode: d.Code, Message: message}
}
