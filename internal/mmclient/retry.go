package mmclient

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// maxBackoff caps the exponential delay between retries.
	maxBackoff = 30 * time.Second
	// maxRetryAfter caps how long a server-supplied Retry-After may hold us.
	maxRetryAfter = 5 * time.Minute
	// backoffBase is the multiplier of the exponential retry delay.
	backoffBase = 2
)

// retryTransport retries throttled and transient responses.
//
// Retrying here rather than around each API call is what lets the official
// Client4 be used unchanged: the transport sees the raw response before
// Client4 reads the body and turns it into an AppError, so a 429 never
// reaches the caller as a failure it would have to interpret.
type retryTransport struct {
	base       http.RoundTripper
	maxRetries int

	// sleep is swappable so tests do not pay real backoff delays.
	sleep func(context.Context, time.Duration) error
}

// newRetryTransport wraps base with a retry budget.
func newRetryTransport(base http.RoundTripper, maxRetries int) *retryTransport {
	return &retryTransport{base: base, maxRetries: maxRetries, sleep: sleepCtx}
}

// RoundTrip implements http.RoundTripper.
func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()

	for attempt := 0; ; attempt++ {
		// A retried request needs its body again. http.NewRequest populates
		// GetBody for the in-memory body types Client4 uses, so a replay is
		// available; a body without one cannot be retried.
		attemptReq, err := cloneRequest(req)
		if err != nil {
			return nil, err
		}

		resp, err := t.base.RoundTrip(attemptReq)

		retry, retryAfter := shouldRetry(resp, err)
		if !retry || attempt >= t.maxRetries || (req.Body != nil && req.GetBody == nil) {
			return resp, err //nolint:wrapcheck // the transport contract is to pass the error through
		}

		// The body of a response we are discarding must be drained so the
		// connection can be reused for the retry.
		drain(resp)

		if serr := t.sleep(ctx, backoff(attempt, retryAfter)); serr != nil {
			return nil, serr
		}
	}
}

// cloneRequest returns a copy of req with a fresh body, ready to be sent.
func cloneRequest(req *http.Request) (*http.Request, error) {
	out := req.Clone(req.Context())
	if req.Body == nil || req.GetBody == nil {
		return out, nil
	}

	body, err := req.GetBody()
	if err != nil {
		return nil, fmt.Errorf("rewinding request body to retry: %w", err)
	}
	out.Body = body

	return out, nil
}

// shouldRetry reports whether an attempt is worth repeating, and returns the
// server's Retry-After header when it sent one.
func shouldRetry(resp *http.Response, err error) (bool, string) {
	// A transport failure never reached the server, or did not get an answer;
	// either way the request is worth sending again.
	if err != nil {
		return true, ""
	}
	if resp == nil {
		return false, ""
	}

	switch resp.StatusCode {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true, resp.Header.Get("Retry-After")
	default:
		return false, ""
	}
}

// drain reads and closes a response body so its connection can be reused.
func drain(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrain))
	_ = resp.Body.Close()
}

// maxDrain caps how much of a discarded body is read before giving up on
// reusing the connection.
const maxDrain = 1 << 16

// backoff returns the delay before the next attempt, honouring Retry-After.
func backoff(attempt int, retryAfter string) time.Duration {
	if retryAfter != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && secs >= 0 {
			return min(time.Duration(secs)*time.Second, maxRetryAfter)
		}
	}

	// Exponential: 1s, 2s, 4s, 8s, 16s, capped at maxBackoff.
	return min(time.Duration(math.Pow(backoffBase, float64(attempt)))*time.Second, maxBackoff)
}

// sleepCtx waits for d, or until ctx is cancelled.
//
// Cancellation is checked before the delay as well as during it: a server that
// answers Retry-After: 0 would otherwise have the provider retry a request
// whose context has already been cancelled.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("waiting to retry mattermost request: %w", err)
	}

	if d <= 0 {
		return nil
	}

	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return fmt.Errorf("waiting to retry mattermost request: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}
