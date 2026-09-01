package mmclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// countingTransport records how many attempts reached it, and answers each
// with the next status in its list.
type countingTransport struct {
	statuses []int
	attempts atomic.Int32
	// err, when set, is returned instead of a response.
	err error
}

func (t *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	n := int(t.attempts.Add(1)) - 1

	if t.err != nil {
		return nil, t.err
	}

	status := t.statuses[len(t.statuses)-1]
	if n < len(t.statuses) {
		status = t.statuses[n]
	}

	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Retry-After": []string{"0"}},
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

// noSleep replaces the backoff so the tests do not wait.
func noSleep(*retryTransport) func(context.Context, time.Duration) error {
	return func(context.Context, time.Duration) error { return nil }
}

func TestRetryTransportRetriesThrottledAndTransient(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		statuses     []int
		wantAttempts int32
	}{
		"a 429 is retried until it succeeds": {
			statuses: []int{429, 429, 200}, wantAttempts: 3,
		},
		"a 500 is retried": {
			statuses: []int{500, 200}, wantAttempts: 2,
		},
		"a 502 is retried": {
			statuses: []int{502, 200}, wantAttempts: 2,
		},
		"a 503 is retried": {
			statuses: []int{503, 200}, wantAttempts: 2,
		},
		"a 504 is retried": {
			statuses: []int{504, 200}, wantAttempts: 2,
		},
		"a 200 is not retried": {
			statuses: []int{200}, wantAttempts: 1,
		},
		"a 400 is not retried: the request is what is wrong": {
			statuses: []int{400}, wantAttempts: 1,
		},
		"a 404 is not retried": {
			statuses: []int{404}, wantAttempts: 1,
		},
		"a 403 is not retried": {
			statuses: []int{403}, wantAttempts: 1,
		},
		"retries stop at the budget": {
			statuses: []int{429, 429, 429, 429, 429, 429, 429, 429}, wantAttempts: 6,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			base := &countingTransport{statuses: tc.statuses}
			transport := newRetryTransport(base, DefaultMaxRetries)
			transport.sleep = noSleep(transport)

			req, err := http.NewRequestWithContext(
				context.Background(), http.MethodGet, "http://example.invalid/", nil)
			if err != nil {
				t.Fatalf("building the request: %v", err)
			}

			resp, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatalf("RoundTrip: %v", err)
			}
			defer func() { _ = resp.Body.Close() }()

			if got := base.attempts.Load(); got != tc.wantAttempts {
				t.Errorf("attempts = %d, want %d", got, tc.wantAttempts)
			}
		})
	}
}

func TestRetryTransportRetriesATransportFailure(t *testing.T) {
	t.Parallel()

	base := &countingTransport{err: errors.New("connection refused")}
	transport := newRetryTransport(base, 2)
	transport.sleep = noSleep(transport)

	req, _ := http.NewRequestWithContext(
		context.Background(), http.MethodGet, "http://example.invalid/", nil)

	resp, err := transport.RoundTrip(req)
	if err == nil {
		t.Fatal("RoundTrip: want the transport failure to surface")
	}
	drain(resp)

	// The first attempt plus the budget.
	if got := base.attempts.Load(); got != 3 {
		t.Errorf("attempts = %d, want 3", got)
	}
}

func TestRetryTransportHonoursADisabledBudget(t *testing.T) {
	t.Parallel()

	base := &countingTransport{statuses: []int{429, 200}}
	transport := newRetryTransport(base, 0)
	transport.sleep = noSleep(transport)

	req, _ := http.NewRequestWithContext(
		context.Background(), http.MethodGet, "http://example.invalid/", nil)

	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if got := base.attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want 1 with retries disabled", got)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("status = %d, want the throttled response to be handed back", resp.StatusCode)
	}
}

func TestRetryTransportReplaysTheBody(t *testing.T) {
	t.Parallel()

	var bodies []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 64)
		n, _ := r.Body.Read(buf)
		bodies = append(bodies, string(buf[:n]))

		if len(bodies) < 2 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)

			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"OK"}`))
	}))
	t.Cleanup(server.Close)

	transport := newRetryTransport(http.DefaultTransport, 2)
	transport.sleep = noSleep(transport)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
		server.URL, strings.NewReader(`{"hello":"world"}`))
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}

	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if len(bodies) != 2 {
		t.Fatalf("attempts = %d, want 2", len(bodies))
	}

	// The retry has to send the same body; a rewound request that arrived
	// empty would be a silently corrupted write.
	if bodies[0] != bodies[1] {
		t.Errorf("the retried body was %q, want the original %q", bodies[1], bodies[0])
	}
}

func TestRetryTransportStopsWhenTheContextIsCancelled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	base := &countingTransport{statuses: []int{429, 200}}
	transport := newRetryTransport(base, 2)

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid/", nil)

	resp, err := transport.RoundTrip(req)
	if err == nil {
		t.Fatal("RoundTrip: want a cancelled context to stop the retries")
	}
	drain(resp)
}

func TestBackoff(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		attempt    int
		retryAfter string
		want       time.Duration
	}{
		"the first retry waits a second":       {attempt: 0, want: time.Second},
		"the second waits two":                 {attempt: 1, want: 2 * time.Second},
		"the third waits four":                 {attempt: 2, want: 4 * time.Second},
		"the wait is capped":                   {attempt: 20, want: maxBackoff},
		"Retry-After wins over the backoff":    {attempt: 5, retryAfter: "2", want: 2 * time.Second},
		"a zero Retry-After means no wait":     {attempt: 3, retryAfter: "0", want: 0},
		"a huge Retry-After is capped":         {attempt: 0, retryAfter: "100000", want: maxRetryAfter},
		"an unreadable Retry-After is ignored": {attempt: 0, retryAfter: "soon", want: time.Second},
		"a date-shaped Retry-After is ignored": {
			attempt: 0, retryAfter: "Wed, 21 Oct 2026 07:28:00 GMT", want: time.Second,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := backoff(tc.attempt, tc.retryAfter); got != tc.want {
				t.Errorf("backoff(%d, %q) = %v, want %v",
					tc.attempt, tc.retryAfter, got, tc.want)
			}
		})
	}
}

func TestSleepCtx(t *testing.T) {
	t.Parallel()

	if err := sleepCtx(context.Background(), 0); err != nil {
		t.Errorf("sleepCtx with no delay: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := sleepCtx(ctx, time.Hour); err == nil {
		t.Error("sleepCtx with a cancelled context should not wait")
	}
}

func TestShouldRetry(t *testing.T) {
	t.Parallel()

	if retry, _ := shouldRetry(nil, errors.New("boom")); !retry {
		t.Error("a transport failure should be retried")
	}
	if retry, _ := shouldRetry(nil, nil); retry {
		t.Error("no response and no error should not be retried")
	}

	resp := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{"Retry-After": []string{"7"}},
	}

	retry, after := shouldRetry(resp, nil)
	if !retry {
		t.Error("a 429 should be retried")
	}
	if after != "7" {
		t.Errorf("Retry-After = %q, want %q", after, "7")
	}
}
