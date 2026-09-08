package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// A good deal of the provider can only be reached on a server with a licence
// the acceptance suite may not have: permission schemes, data retention,
// connected deployments, LDAP group links. Those paths are exercised here
// instead, against a server that answers with whatever the test says.
//
// This is not a substitute for the acceptance suite — a mock cannot tell you
// what Mattermost really does, which is the whole point of running against a
// live server — but it does keep the licensed code paths from rotting
// unnoticed between the rare occasions somebody runs the suite against a
// licensed instance.

// mockRoute answers one request.
type mockRoute struct {
	// status is the HTTP status to answer with. Zero means 200.
	status int
	// body is the JSON body, as a Go value that will be encoded.
	body any
	// raw, when set, is written verbatim instead of encoding body.
	raw string
}

// mockServer is a stand-in Mattermost server.
type mockServer struct {
	*httptest.Server

	mu sync.Mutex
	// routes maps "METHOD /path" to the answer.
	routes map[string]mockRoute
	// requests records what was asked for, in order.
	requests []string
	// bodies records the request bodies, keyed by "METHOD /path".
	bodies map[string]string
	// queries records the query strings, keyed by "METHOD /path", for the few
	// endpoints whose behaviour a query parameter decides.
	queries map[string]string
}

// newMockServer starts a stand-in server with the given routes.
func newMockServer(t *testing.T, routes map[string]mockRoute) *mockServer {
	t.Helper()

	mock := &mockServer{
		routes:  routes,
		bodies:  map[string]string{},
		queries: map[string]string{},
	}

	mock.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v4")

		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}

		mock.mu.Lock()
		mock.requests = append(mock.requests, key)
		mock.bodies[key] = string(body)
		mock.queries[key] = r.URL.RawQuery
		route, known := mock.routes[key]
		mock.mu.Unlock()

		if !known {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"id":"api.context.404.app_error",` +
				`"message":"Sorry, we could not find the page.","status_code":404}`))

			return
		}

		w.Header().Set("Content-Type", "application/json")

		if route.status != 0 {
			w.WriteHeader(route.status)
		}

		if route.raw != "" {
			_, _ = w.Write([]byte(route.raw))

			return
		}

		if route.body != nil {
			_ = json.NewEncoder(w).Encode(route.body)
		}
	}))

	t.Cleanup(mock.Close)

	return mock
}

// client builds a client pointed at the stand-in server.
func (m *mockServer) client(t *testing.T) *mmclient.Client {
	t.Helper()

	client, err := mmclient.New(context.Background(), mmclient.Config{
		URL: m.URL, Token: "mock-token",
		// A mock that answers 500 on purpose should not be retried five times.
		MaxRetries: -1,
	})
	if err != nil {
		t.Fatalf("building the mock client: %v", err)
	}

	return client
}

// asked reports whether the server saw a request.
func (m *mockServer) asked(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Contains(m.requests, key)
}

// bodyFor returns the request body sent to one route.
func (m *mockServer) bodyFor(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.bodies[key]
}

// queryFor returns the query string sent to one route.
func (m *mockServer) queryFor(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.queries[key]
}

// seen returns every request the server received, in order.
func (m *mockServer) seen() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([]string(nil), m.requests...)
}

// statusOK is the envelope Mattermost returns from the endpoints that report
// nothing but success.
//
//nolint:gochecknoglobals // an immutable fixture shared by the drive tests
var statusOK = map[string]any{"status": "OK"}

// notFoundRoute is the answer for an object that has been deleted.
func notFoundRoute() mockRoute {
	return mockRoute{
		status: http.StatusNotFound,
		raw: `{"id":"app.object.not_found","message":"Not found.",` +
			`"status_code":404}`,
	}
}

// licenceRoute is the answer a server gives when its licence does not cover
// what was asked for.
func licenceRoute() mockRoute {
	return mockRoute{
		status: http.StatusNotImplemented,
		raw: `{"id":"api.license_disable.app_error",` +
			`"message":"Your license does not support this.","status_code":501}`,
	}
}
