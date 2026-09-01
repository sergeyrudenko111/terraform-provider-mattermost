package mmclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestNormalizeURL(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		in      string
		want    string
		wantErr error
	}{
		"bare host is assumed to be https": {
			in: "mattermost.example.com", want: "https://mattermost.example.com",
		},
		"a full url is kept": {
			in: "https://mattermost.example.com", want: "https://mattermost.example.com",
		},
		"http is allowed, for a development server": {
			in: "http://localhost:8065", want: "http://localhost:8065",
		},
		"a trailing slash is trimmed": {
			in: "https://mattermost.example.com/", want: "https://mattermost.example.com",
		},
		"the api suffix is trimmed, because Client4 appends its own": {
			in: "https://mattermost.example.com/api/v4", want: "https://mattermost.example.com",
		},
		"the api suffix is trimmed with a trailing slash too": {
			in: "https://mattermost.example.com/api/v4/", want: "https://mattermost.example.com",
		},
		"a subpath deployment keeps its path": {
			in: "https://example.com/mattermost", want: "https://example.com/mattermost",
		},
		"a query string is dropped": {
			in: "https://mattermost.example.com?a=b", want: "https://mattermost.example.com",
		},
		"surrounding space is ignored": {
			in: "  https://mattermost.example.com  ", want: "https://mattermost.example.com",
		},
		"an empty url is rejected": {
			in: "", wantErr: ErrEmptyURL,
		},
		"a blank url is rejected": {
			in: "   ", wantErr: ErrEmptyURL,
		},
		"a url with no host is rejected": {
			in: "https://", wantErr: ErrInvalidURL,
		},
		"a scheme other than http is rejected": {
			in: "ftp://example.com", wantErr: ErrInvalidURL,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := NormalizeURL(tc.in)

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("NormalizeURL(%q) error = %v, want %v", tc.in, err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("NormalizeURL(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("NormalizeURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNewRequiresCredentials(t *testing.T) {
	t.Parallel()

	_, err := New(context.Background(), Config{URL: "https://example.com"})
	if !errors.Is(err, ErrNoCredentials) {
		t.Errorf("New with no credentials: error = %v, want %v", err, ErrNoCredentials)
	}
}

func TestNewRejectsBadURL(t *testing.T) {
	t.Parallel()

	_, err := New(context.Background(), Config{URL: "", Token: "t"})
	if !errors.Is(err, ErrEmptyURL) {
		t.Errorf("New with no url: error = %v, want %v", err, ErrEmptyURL)
	}
}

func TestNewSetsTokenAndUserAgent(t *testing.T) {
	t.Parallel()

	var seen http.Header

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"OK"}`))
	}))
	t.Cleanup(server.Close)

	client, err := New(context.Background(), Config{
		URL: server.URL, Token: "a-token", UserAgent: "test-agent",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, _, err := client.GetPingWithFullServerStatus(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}

	// Client4 spells the scheme "BEARER". HTTP auth schemes are
	// case-insensitive, so this is only worth noting rather than working
	// around, but the assertion has to match what is actually sent.
	if got := seen.Get("Authorization"); !strings.EqualFold(got, "Bearer a-token") {
		t.Errorf("Authorization = %q, want a bearer token", got)
	}
	if got := seen.Get("User-Agent"); got != "test-agent" {
		t.Errorf("User-Agent = %q, want %q", got, "test-agent")
	}
	if got := client.ServerURL(); got != server.URL {
		t.Errorf("ServerURL() = %q, want %q", got, server.URL)
	}
}

func TestNewLogsInWithPassword(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/users/login") {
			w.WriteHeader(http.StatusNotFound)

			return
		}
		w.Header().Set("Token", "session-token")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"abc","username":"acc"}`))
	}))
	t.Cleanup(server.Close)

	client, err := New(context.Background(), Config{
		URL: server.URL, Username: "acc", Password: "secret",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if client.AuthToken != "session-token" {
		t.Errorf("AuthToken = %q, want the token from the login response", client.AuthToken)
	}
}

func TestNewReportsALoginFailure(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(
			`{"id":"api.user.login.invalid_credentials","message":"Wrong password.",` +
				`"status_code":401}`))
	}))
	t.Cleanup(server.Close)

	_, err := New(context.Background(), Config{
		URL: server.URL, Username: "acc", Password: "wrong",
	})
	if err == nil {
		t.Fatal("New with bad credentials: want an error")
	}
	if !strings.Contains(err.Error(), "Wrong password") {
		t.Errorf("New error = %v, want the server's own message", err)
	}
}

func TestRetriesFor(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		in   int
		want int
	}{
		"zero means the default":            {in: 0, want: DefaultMaxRetries},
		"a positive value is used":          {in: 3, want: 3},
		"a negative value disables retries": {in: -1, want: 0},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := retriesFor(Config{MaxRetries: tc.in}); got != tc.want {
				t.Errorf("retriesFor(%d) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestUserAgentFor(t *testing.T) {
	t.Parallel()

	if got := userAgentFor(Config{}); got != DefaultUserAgent {
		t.Errorf("userAgentFor(zero) = %q, want %q", got, DefaultUserAgent)
	}
	if got := userAgentFor(Config{UserAgent: "custom"}); got != "custom" {
		t.Errorf("userAgentFor(custom) = %q, want %q", got, "custom")
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()

	if Classify(nil) != nil {
		t.Error("Classify(nil) should stay nil")
	}

	plain := errors.New("not from the server")
	if got := Classify(plain); !errors.Is(got, plain) {
		t.Errorf("Classify(plain) = %v, want the error unchanged", got)
	}

	appErr := &model.AppError{
		StatusCode: http.StatusForbidden,
		Id:         "api.context.permissions.app_error",
		Message:    "You do not have the appropriate permissions.",
		RequestId:  "req-1",
	}

	var apiErr *APIError
	if !errors.As(Classify(appErr), &apiErr) {
		t.Fatal("Classify(*model.AppError) should produce an *APIError")
	}

	if apiErr.StatusCode != http.StatusForbidden {
		t.Errorf("StatusCode = %d, want 403", apiErr.StatusCode)
	}
	if apiErr.ID != appErr.Id {
		t.Errorf("ID = %q, want %q", apiErr.ID, appErr.Id)
	}

	rendered := apiErr.Error()
	for _, want := range []string{"403", "Forbidden", appErr.Id, appErr.Message, "req-1"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("Error() = %q, want it to mention %q", rendered, want)
		}
	}

	if !errors.Is(apiErr.Unwrap(), appErr) {
		t.Error("Unwrap should reach the underlying AppError")
	}
}

func TestErrorPredicates(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		err            error
		notFound, gone bool
		unauthorized   bool
		notLicensed    bool
	}{
		"a 404 is not found, and gone": {
			err:      &model.AppError{StatusCode: http.StatusNotFound, Id: "app.x.missing"},
			notFound: true, gone: true,
		},
		"a 403 is unauthorized": {
			err:          &model.AppError{StatusCode: http.StatusForbidden, Id: "api.context.permissions"},
			unauthorized: true,
		},
		"a 401 is unauthorized": {
			err:          &model.AppError{StatusCode: http.StatusUnauthorized, Id: "api.context.session"},
			unauthorized: true,
		},
		"a 501 is a licence refusal": {
			err:         &model.AppError{StatusCode: http.StatusNotImplemented, Id: "api.x.disabled"},
			notLicensed: true,
		},
		"a licence identifier is a licence refusal whatever the status": {
			err:          &model.AppError{StatusCode: http.StatusForbidden, Id: "api.scheme.license.error"},
			unauthorized: true, notLicensed: true,
		},
		"a does-not-exist identifier counts as gone": {
			err:  &model.AppError{StatusCode: http.StatusBadRequest, Id: "app.team.does_not_exist"},
			gone: true,
		},
		"a missing-account identifier counts as gone": {
			err:  &model.AppError{StatusCode: http.StatusBadRequest, Id: "store.sql_user.missing_account"},
			gone: true,
		},
		"an unrelated error is none of them": {
			err: errors.New("dial tcp: connection refused"),
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := NotFound(tc.err); got != tc.notFound {
				t.Errorf("NotFound = %v, want %v", got, tc.notFound)
			}
			if got := Gone(tc.err); got != tc.gone {
				t.Errorf("Gone = %v, want %v", got, tc.gone)
			}
			if got := Unauthorized(tc.err); got != tc.unauthorized {
				t.Errorf("Unauthorized = %v, want %v", got, tc.unauthorized)
			}
			if got := NotLicensed(tc.err); got != tc.notLicensed {
				t.Errorf("NotLicensed = %v, want %v", got, tc.notLicensed)
			}
		})
	}
}

func TestErrorAccessorsOnAnAPIError(t *testing.T) {
	t.Parallel()

	// The predicates have to work on an already-classified error too, since
	// that is what a resource passes around.
	classified := Classify(&model.AppError{
		StatusCode: http.StatusNotFound, Id: "app.channel.not_found",
	})

	if StatusCode(classified) != http.StatusNotFound {
		t.Errorf("StatusCode = %d, want 404", StatusCode(classified))
	}
	if ErrorID(classified) != "app.channel.not_found" {
		t.Errorf("ErrorID = %q, want the server's identifier", ErrorID(classified))
	}
	if !NotFound(classified) {
		t.Error("NotFound should hold for a classified 404")
	}

	if StatusCode(errors.New("x")) != 0 {
		t.Error("StatusCode of a non-API error should be zero")
	}
	if ErrorID(errors.New("x")) != "" {
		t.Error("ErrorID of a non-API error should be empty")
	}
}

func TestTimeoutIsApplied(t *testing.T) {
	t.Parallel()

	client := httpClientFor(Config{Timeout: 3 * time.Second})
	if client.Timeout != 3*time.Second {
		t.Errorf("Timeout = %v, want 3s", client.Timeout)
	}

	if got := httpClientFor(Config{}).Timeout; got != DefaultTimeout {
		t.Errorf("default Timeout = %v, want %v", got, DefaultTimeout)
	}
}
