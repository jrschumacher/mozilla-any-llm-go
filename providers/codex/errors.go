package codex

import (
	"fmt"
	"strings"
	"time"

	"github.com/mozilla-ai/any-llm-go/providers/codex/jsonrpc"
)

// ErrorCategory classifies the type of error for appropriate handling.
type ErrorCategory string

const (
	CategoryQuotaExceeded        ErrorCategory = "quota_exceeded"
	CategoryRateLimited          ErrorCategory = "rate_limited"
	CategoryServiceUnavailable   ErrorCategory = "service_unavailable"
	CategoryAuthenticationFailed ErrorCategory = "authentication_failed"
	CategoryInvalidRequest       ErrorCategory = "invalid_request"
	CategoryModelNotAvailable    ErrorCategory = "model_not_available"
	CategoryProcessFailure       ErrorCategory = "process_failure"
	CategoryUnknown              ErrorCategory = "unknown"
)

// ErrorInfo provides detailed information about an error.
type ErrorInfo struct {
	Category        ErrorCategory
	UserMessage     string
	SuggestedAction string
	Retryable       bool
	RetryAfter      time.Duration
	OriginalError   error
}

// Error implements the error interface.
func (e *ErrorInfo) Error() string {
	if e.SuggestedAction != "" {
		return fmt.Sprintf("%s. %s", e.UserMessage, e.SuggestedAction)
	}
	return e.UserMessage
}

// Unwrap returns the original error.
func (e *ErrorInfo) Unwrap() error {
	return e.OriginalError
}

// ClassifyError analyzes an error and returns detailed error information.
func ClassifyError(err error) *ErrorInfo {
	if err == nil {
		return nil
	}

	if errInfo, ok := err.(*ErrorInfo); ok {
		return errInfo
	}

	if jsonrpcErr, ok := err.(*jsonrpc.Error); ok {
		return classifyJSONRPCError(jsonrpcErr)
	}

	errMsg := strings.ToLower(err.Error())

	if strings.Contains(errMsg, "quota") || strings.Contains(errMsg, "billing") || strings.Contains(errMsg, "credits") {
		return &ErrorInfo{
			Category:        CategoryQuotaExceeded,
			UserMessage:     "OpenAI API quota exceeded",
			SuggestedAction: "Add credits at https://platform.openai.com/account/billing or wait for quota reset",
			OriginalError:   err,
		}
	}

	if strings.Contains(errMsg, "rate limit") || strings.Contains(errMsg, "too many requests") || strings.Contains(errMsg, "429") {
		return &ErrorInfo{
			Category:        CategoryRateLimited,
			UserMessage:     "OpenAI API rate limit exceeded",
			SuggestedAction: "Wait before retrying or reduce request frequency",
			Retryable:       true,
			RetryAfter:      time.Minute,
			OriginalError:   err,
		}
	}

	if strings.Contains(errMsg, "authentication") || strings.Contains(errMsg, "unauthorized") || strings.Contains(errMsg, "401") {
		return &ErrorInfo{
			Category:        CategoryAuthenticationFailed,
			UserMessage:     "OpenAI authentication failed",
			SuggestedAction: "Run 'codex login' to authenticate",
			OriginalError:   err,
		}
	}

	if strings.Contains(errMsg, "service unavailable") || strings.Contains(errMsg, "503") || strings.Contains(errMsg, "timeout") {
		return &ErrorInfo{
			Category:        CategoryServiceUnavailable,
			UserMessage:     "OpenAI service temporarily unavailable",
			SuggestedAction: "Retry in a few moments",
			Retryable:       true,
			RetryAfter:      30 * time.Second,
			OriginalError:   err,
		}
	}

	if strings.Contains(errMsg, "failed to start") || strings.Contains(errMsg, "codex app-server") {
		return &ErrorInfo{
			Category:        CategoryProcessFailure,
			UserMessage:     "Failed to start Codex CLI process",
			SuggestedAction: "Ensure 'codex' CLI is installed and accessible",
			Retryable:       true,
			RetryAfter:      5 * time.Second,
			OriginalError:   err,
		}
	}

	return &ErrorInfo{
		Category:      CategoryUnknown,
		UserMessage:   fmt.Sprintf("Unexpected error: %s", err.Error()),
		OriginalError: err,
	}
}

func classifyJSONRPCError(err *jsonrpc.Error) *ErrorInfo {
	switch err.Code {
	case 429:
		if strings.Contains(strings.ToLower(err.Message), "quota") {
			return &ErrorInfo{
				Category:        CategoryQuotaExceeded,
				UserMessage:     "OpenAI API quota exceeded",
				SuggestedAction: "Add credits at https://platform.openai.com/account/billing",
				OriginalError:   err,
			}
		}
		return &ErrorInfo{
			Category:        CategoryRateLimited,
			UserMessage:     "OpenAI API rate limit exceeded",
			Retryable:       true,
			RetryAfter:      time.Minute,
			OriginalError:   err,
		}
	case 401:
		return &ErrorInfo{
			Category:      CategoryAuthenticationFailed,
			UserMessage:   "OpenAI authentication failed",
			OriginalError: err,
		}
	case 503, jsonrpc.CodeInternalError:
		return &ErrorInfo{
			Category:      CategoryServiceUnavailable,
			UserMessage:   "OpenAI service temporarily unavailable",
			Retryable:     true,
			RetryAfter:    30 * time.Second,
			OriginalError: err,
		}
	default:
		return &ErrorInfo{
			Category:      CategoryUnknown,
			UserMessage:   fmt.Sprintf("OpenAI error: %s", err.Message),
			OriginalError: err,
		}
	}
}

// WrapError wraps an error with classification.
func WrapError(err error) error {
	if err == nil {
		return nil
	}
	return ClassifyError(err)
}
