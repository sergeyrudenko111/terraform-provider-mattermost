package mmclient

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// Sentinel errors for configuration faults, so callers can match them with
// errors.Is.
var (
	// ErrEmptyURL is returned when no server URL was supplied.
	ErrEmptyURL = errors.New("mattermost url is empty")
	// ErrInvalidURL is returned for a server URL that cannot be parsed.
	ErrInvalidURL = errors.New("invalid mattermost url")
	// ErrNoCredentials is returned when neither a token nor a username and
	// password were supplied.
	ErrNoCredentials = errors.New(
		"mattermost credentials are missing: set a token, or a username and password")
	// ErrNoSessionToken is returned when a login succeeds but no session
	// token comes back with it.
	ErrNoSessionToken = errors.New("mattermost login returned no session token")
)

// APIError is the provider's view of a failure the server reported.
//
// Client4 returns *model.AppError, whose Error method renders the developer
// detail ahead of the message and says nothing about the status. Wrapping it
// gives diagnostics a stable, readable rendering and gives the provider a
// single place to ask the questions it cares about.
type APIError struct {
	// StatusCode is the HTTP status of the response.
	StatusCode int
	// ID is the server's machine-readable error identifier, for example
	// "api.context.permissions.app_error". It is the stable thing to match
	// on; the message is translated and may change between releases.
	ID string
	// Message is the server's human-readable description.
	Message string
	// DetailedError carries the extra detail admins are shown.
	DetailedError string
	// RequestID identifies the request in the server log.
	RequestID string

	// err is the underlying error, kept for errors.As and errors.Is.
	err error
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "mattermost api error: %d %s", e.StatusCode, http.StatusText(e.StatusCode))

	if e.ID != "" {
		fmt.Fprintf(&b, " (%s)", e.ID)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	if e.DetailedError != "" {
		fmt.Fprintf(&b, "\n  detail: %s", e.DetailedError)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, "\n  request-id: %s", e.RequestID)
	}

	return b.String()
}

// Unwrap exposes the underlying *model.AppError.
func (e *APIError) Unwrap() error { return e.err }

// Classify converts an error from Client4 into an *APIError when the server
// reported one, and returns it unchanged otherwise. A nil error stays nil.
func Classify(err error) error {
	if err == nil {
		return nil
	}

	appErr, ok := errors.AsType[*model.AppError](err)
	if !ok {
		return err
	}

	return &APIError{
		StatusCode:    appErr.StatusCode,
		ID:            appErr.Id,
		Message:       appErr.Message,
		DetailedError: appErr.DetailedError,
		RequestID:     appErr.RequestId,
		err:           err,
	}
}

// StatusCode returns the HTTP status the server answered with, or zero when
// err did not come from the server.
func StatusCode(err error) int {
	if appErr, ok := errors.AsType[*model.AppError](err); ok {
		return appErr.StatusCode
	}

	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr.StatusCode
	}

	return 0
}

// ErrorID returns the server's error identifier, or "" when err did not come
// from the server.
func ErrorID(err error) string {
	if appErr, ok := errors.AsType[*model.AppError](err); ok {
		return appErr.Id
	}

	if apiErr, ok := errors.AsType[*APIError](err); ok {
		return apiErr.ID
	}

	return ""
}

// NotFound reports whether err is a 404. Resource Read implementations use it
// to detect an object deleted outside Terraform.
func NotFound(err error) bool { return StatusCode(err) == http.StatusNotFound }

// Unauthorized reports whether err is a 401 or 403.
func Unauthorized(err error) bool {
	status := StatusCode(err)

	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// NotLicensed reports whether err is the refusal the server returns when its
// licence does not cover the feature being asked for.
//
// Most such endpoints answer 501 with an identifier ending in
// "license_disable.app_error", but several answer 403 with a licence-specific
// identifier instead, so both are recognised.
func NotLicensed(err error) bool {
	if StatusCode(err) == http.StatusNotImplemented {
		return true
	}

	return strings.Contains(ErrorID(err), "license")
}

// Gone reports whether err says the object no longer exists, by any of the
// spellings the server uses. A deleted team or channel is answered with a 404
// on most routes, but a few answer 400 with a "does not exist" identifier.
func Gone(err error) bool {
	if NotFound(err) {
		return true
	}

	id := ErrorID(err)

	return strings.Contains(id, "missing_account") ||
		strings.Contains(id, "does_not_exist") ||
		strings.Contains(id, ".not_found")
}
