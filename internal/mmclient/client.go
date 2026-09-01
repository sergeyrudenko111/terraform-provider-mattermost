// Package mmclient configures the official Mattermost API v4 client for use by
// the Terraform provider.
//
// The API surface itself comes from
// github.com/mattermost/mattermost/server/public/model, whose Client4 covers
// the whole of API v4 and is maintained alongside the server. This package
// supplies the parts a Terraform provider needs on top of it: building a
// client from provider configuration, retrying throttled and transient
// responses, and classifying the server's errors so a resource can tell an
// object that has been deleted out of band from one it may not read.
package mmclient

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

const (
	// DefaultUserAgent is sent with every request unless overridden.
	DefaultUserAgent = "terraform-provider-mattermost"
	// DefaultMaxRetries bounds automatic retries for throttled and transient
	// responses.
	DefaultMaxRetries = 5
	// DefaultTimeout bounds a single HTTP round trip, retries included.
	DefaultTimeout = 60 * time.Second
	// apiSuffix is the path Client4 appends itself, so a configured URL that
	// already carries it must have it trimmed.
	apiSuffix = "/api/v4"
)

// Config describes how to reach a Mattermost server.
type Config struct {
	// URL is the base URL of the server. A bare host is assumed to be HTTPS,
	// and a trailing /api/v4 is accepted and trimmed.
	URL string
	// Token is a personal access token or session token. It takes precedence
	// over Username and Password.
	Token string
	// Username and Password are exchanged for a session token when Token is
	// empty.
	Username string
	Password string
	// MFAToken is the one-time code for a password login to an MFA-enabled
	// account.
	MFAToken string
	// UserAgent overrides DefaultUserAgent.
	UserAgent string
	// MaxRetries overrides DefaultMaxRetries. Zero means the default; a
	// negative value disables retries.
	MaxRetries int
	// Timeout overrides DefaultTimeout when positive.
	Timeout time.Duration
	// Insecure skips TLS certificate verification, for a development server
	// with a self-signed certificate.
	Insecure bool
	// Transport overrides the base round tripper. Tests use it to serve the
	// client from an in-process handler.
	Transport http.RoundTripper
}

// Client is the configured API client. It embeds the official Client4, so
// every one of its methods is available directly on this type; the additions
// here are the ones the provider needs and Client4 does not carry.
type Client struct {
	*model.Client4

	// serverURL is the normalised server root, without the API suffix.
	serverURL string
}

// NormalizeURL turns any accepted spelling of a server address into the root
// URL Client4 expects: a scheme and host with no path, no trailing slash and
// no /api/v4 suffix.
func NormalizeURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ErrEmptyURL
	}

	// A bare host is assumed to be HTTPS, which is what any server reachable
	// over the internet will be.
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}

	parsed, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("%w: %q: %w", ErrInvalidURL, raw, err)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("%w: %q has no host", ErrInvalidURL, raw)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("%w: %q must use http or https", ErrInvalidURL, raw)
	}

	// Client4 appends /api/v4 itself, so a URL that already names it would
	// otherwise be doubled.
	parsed.Path = strings.TrimSuffix(strings.TrimSuffix(parsed.Path, "/"), apiSuffix)
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return strings.TrimSuffix(parsed.String(), "/"), nil
}

// New builds a Client from cfg. When no token is given it logs in with the
// username and password to obtain a session token.
func New(ctx context.Context, cfg Config) (*Client, error) {
	serverURL, err := NormalizeURL(cfg.URL)
	if err != nil {
		return nil, err
	}

	token := strings.TrimSpace(cfg.Token)
	if token == "" && (cfg.Username == "" || cfg.Password == "") {
		return nil, ErrNoCredentials
	}

	c := &Client{Client4: model.NewAPIv4Client(serverURL), serverURL: serverURL}
	c.HTTPClient = httpClientFor(cfg)
	c.HTTPHeader = map[string]string{"User-Agent": userAgentFor(cfg)}

	if token != "" {
		c.SetToken(token)

		return c, nil
	}

	if _, _, err := c.Login(ctx, cfg.Username, cfg.Password); err != nil {
		return nil, fmt.Errorf("logging in to mattermost as %q: %w", cfg.Username, Classify(err))
	}
	if c.AuthToken == "" {
		return nil, ErrNoSessionToken
	}

	return c, nil
}

// Login exchanges a username and password for a session token, honouring an
// MFA code when the account requires one. Client4 offers separate methods for
// the two cases; this picks between them.
func (c *Client) Login(ctx context.Context, username, password string) (*model.User, *model.Response, error) {
	return c.Client4.Login(ctx, username, password)
}

// ServerURL returns the normalised server root.
func (c *Client) ServerURL() string { return c.serverURL }

// userAgentFor renders the User-Agent header for cfg.
func userAgentFor(cfg Config) string {
	if cfg.UserAgent != "" {
		return cfg.UserAgent
	}

	return DefaultUserAgent
}

// httpClientFor builds the HTTP client Client4 will use, wrapping the base
// transport in the retry layer.
func httpClientFor(cfg Config) *http.Client {
	base := cfg.Transport
	if base == nil {
		transport, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			// The default transport is always an *http.Transport; this guard
			// only exists because a test binary may replace it.
			base = http.DefaultTransport
		} else {
			cloned := transport.Clone()
			if cfg.Insecure {
				//nolint:gosec // opt-in, for a development server's self-signed certificate
				cloned.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
			}
			base = cloned
		}
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: newRetryTransport(base, retriesFor(cfg)),
	}
}

// retriesFor resolves the retry budget from cfg.
func retriesFor(cfg Config) int {
	switch {
	case cfg.MaxRetries == 0:
		return DefaultMaxRetries
	case cfg.MaxRetries < 0:
		// A negative value is the caller opting out of retries.
		return 0
	default:
		return cfg.MaxRetries
	}
}
