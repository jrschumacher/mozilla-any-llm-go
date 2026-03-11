package codex

import (
	"context"
	"fmt"
	"math/rand"
	"time"
)

// RetryPolicy defines how operations should be retried on failure.
type RetryPolicy struct {
	MaxAttempts         int
	InitialDelay        time.Duration
	MaxDelay            time.Duration
	Multiplier          float64
	Jitter              bool
	RetryableCategories map[ErrorCategory]bool
}

// NewRetryPolicy creates a new retry policy with sensible defaults.
func NewRetryPolicy() *RetryPolicy {
	return &RetryPolicy{
		MaxAttempts:  3,
		InitialDelay: time.Second,
		MaxDelay:     60 * time.Second,
		Multiplier:   2.0,
		Jitter:       true,
		RetryableCategories: map[ErrorCategory]bool{
			CategoryRateLimited:        true,
			CategoryServiceUnavailable: true,
			CategoryProcessFailure:     true,
		},
	}
}

// Execute runs a function with retry logic according to the policy.
func (p *RetryPolicy) Execute(ctx context.Context, fn func() error) error {
	var lastErr error
	delay := p.InitialDelay

	for attempt := 1; attempt <= p.MaxAttempts; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}

		lastErr = err

		if !p.shouldRetry(err) {
			return WrapError(err)
		}

		if attempt >= p.MaxAttempts {
			break
		}

		actualDelay := delay
		if p.Jitter {
			jitter := time.Duration(rand.Int63n(int64(delay) / 2))
			actualDelay = delay/2 + jitter
		}

		select {
		case <-time.After(actualDelay):
		case <-ctx.Done():
			return ctx.Err()
		}

		delay = time.Duration(float64(delay) * p.Multiplier)
		if delay > p.MaxDelay {
			delay = p.MaxDelay
		}
	}

	return &ErrorInfo{
		Category:      CategoryUnknown,
		UserMessage:   fmt.Sprintf("operation failed after %d attempts", p.MaxAttempts),
		OriginalError: lastErr,
	}
}

func (p *RetryPolicy) shouldRetry(err error) bool {
	errInfo := ClassifyError(err)
	if errInfo.Retryable {
		if retryable, ok := p.RetryableCategories[errInfo.Category]; ok {
			return retryable
		}
		return true
	}
	return false
}
