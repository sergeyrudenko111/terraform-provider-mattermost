package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// --- generic validators --------------------------------------------------

// oneOfValidator restricts a string attribute to a fixed set of values.
type oneOfValidator struct {
	// allowed lists the accepted values.
	allowed []string
	// what names the thing being validated, for the error message.
	what string
}

func (v oneOfValidator) Description(_ context.Context) string {
	return "must be one of: " + strings.Join(quoteAll(v.allowed), ", ")
}

func (v oneOfValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v oneOfValidator) ValidateString(
	ctx context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if slices.Contains(v.allowed, value) {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Invalid "+v.what,
		fmt.Sprintf("%q is not a valid %s. %s.", value, v.what, v.Description(ctx)))
}

// oneOf builds a validator restricting a string to the given values.
func oneOf(what string, allowed ...string) validatorString {
	return oneOfValidator{allowed: allowed, what: what}
}

// quoteAll renders values in backticks for a diagnostic.
func quoteAll(vals []string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = append(out, "`"+v+"`")
	}

	return out
}

// patternValidator restricts a string attribute to a regular expression.
type patternValidator struct {
	// re is the pattern the value must match.
	re *regexp.Regexp
	// what names the thing being validated.
	what string
	// explanation states the rule in prose, since a regular expression is a
	// poor thing to put in front of a practitioner.
	explanation string
}

func (v patternValidator) Description(_ context.Context) string { return v.explanation }

func (v patternValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v patternValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if !v.re.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid "+v.what,
			fmt.Sprintf("%q is not a valid %s. %s.",
				req.ConfigValue.ValueString(), v.what, v.explanation))
	}
}

// jsonObjectValidator requires a string attribute to hold a JSON object.
type jsonObjectValidator struct{}

func (jsonObjectValidator) Description(_ context.Context) string {
	return "must be a JSON object"
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jsonObjectValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	raw := strings.TrimSpace(req.ConfigValue.ValueString())
	if raw == "" {
		return
	}

	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON",
			fmt.Sprintf("This attribute must hold a JSON object: %s", err))
	}
}

// isJSONObject requires a string attribute to parse as a JSON object.
func isJSONObject() validatorString { return jsonObjectValidator{} }

// --- Mattermost-specific validators --------------------------------------

// slugPattern is the URL-safe name Mattermost requires of a team or channel:
// lower-case letters, numbers, dashes and underscores, starting with a letter
// or number.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+([a-z0-9\-_]*[a-z0-9])?$`)

// idPattern is a Mattermost identifier: 26 characters of its base-32 alphabet.
var idPattern = regexp.MustCompile(`^[a-z0-9]{26}$`)

// teamNameValidator restricts a team's URL slug.
func teamNameValidator() validatorString {
	return patternValidator{
		re:   slugPattern,
		what: "team name",
		explanation: "A team name is the slug that appears in URLs: lower-case letters, numbers, " +
			"dashes and underscores only, beginning and ending with a letter or number",
	}
}

// channelNameValidator restricts a channel's URL slug.
func channelNameValidator() validatorString {
	return patternValidator{
		re:   slugPattern,
		what: "channel name",
		explanation: "A channel name is the slug that appears in URLs: lower-case letters, numbers, " +
			"dashes and underscores only, beginning and ending with a letter or number",
	}
}

// usernameValidator restricts a username to the characters Mattermost accepts.
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9\.\-_]*$`)

func usernameValidator() validatorString {
	return patternValidator{
		re:   usernamePattern,
		what: "username",
		explanation: "A username may contain lower-case letters, numbers, periods, dashes and " +
			"underscores, and must begin with a letter or number",
	}
}

// celIdentifierPattern is the name a custom profile attribute must carry.
// Mattermost compiles these names into CEL expressions for its access-control
// rules, so a name has to be a legal CEL identifier: no dashes, no spaces, and
// not starting with a digit.
var celIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// profileAttributeNameValidator restricts a custom profile attribute's name.
func profileAttributeNameValidator() validatorString {
	return patternValidator{
		re:   celIdentifierPattern,
		what: "custom profile attribute name",
		explanation: "The name becomes an identifier in Mattermost's access-control expressions, " +
			"so it may contain only letters, numbers and underscores, and may not begin with a " +
			"number",
	}
}

// idValidator restricts an attribute to a Mattermost identifier.
func idValidator(what string) validatorString {
	return patternValidator{
		re:          idPattern,
		what:        what,
		explanation: "A Mattermost identifier is 26 lower-case letters and numbers",
	}
}

// teamTypeValidator restricts a team's type.
func teamTypeValidator() validatorString {
	return oneOf("team type", "O", "I")
}

// channelTypeValidator restricts a channel's type to the two kinds Terraform
// can manage. Direct and group messages are created from their members rather
// than declared, so they are not offered here.
func channelTypeValidator() validatorString {
	return oneOf("channel type", "O", "P")
}

// schemeScopeValidator restricts a permission scheme's scope.
func schemeScopeValidator() validatorString {
	return oneOf("scheme scope", "team", "channel", "playbook", "run")
}

// notifyLevelValidator restricts a notification level.
func notifyLevelValidator() validatorString {
	return oneOf("notification level", "default", "all", "mention", "none")
}

// webhookMethodValidator restricts an outgoing webhook's content type.
func contentTypeValidator() validatorString {
	return oneOf("content type", "application/x-www-form-urlencoded", "application/json")
}

// commandMethodValidator restricts a slash command's HTTP method.
func commandMethodValidator() validatorString {
	return oneOf("command method", "P", "G")
}

// nonEmptyValidator rejects an attribute that is present but blank, which the
// API would answer with a confusing error about a missing parameter.
type nonEmptyValidator struct{ what string }

func (v nonEmptyValidator) Description(_ context.Context) string {
	return "must not be empty"
}

func (v nonEmptyValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nonEmptyValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if strings.TrimSpace(req.ConfigValue.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty "+v.what,
			"This attribute must not be blank when it is set.")
	}
}

// notEmpty rejects a blank value for an attribute that is present.
func notEmpty(what string) validatorString { return nonEmptyValidator{what: what} }

// rfc3339Validator restricts a string attribute to an RFC 3339 timestamp.
type rfc3339Validator struct{}

func (rfc3339Validator) Description(_ context.Context) string {
	return "must be an RFC 3339 timestamp"
}

func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (rfc3339Validator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if _, err := parseRFC3339(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp",
			fmt.Sprintf("This attribute must be an RFC 3339 timestamp, for example "+
				"2026-01-31T15:04:05Z: %s", err))
	}
}

// isTimestamp restricts a string attribute to an RFC 3339 timestamp.
func isTimestamp() validatorString { return rfc3339Validator{} }

// stringValueOrEmpty renders a possibly-null string for a diagnostic.
func stringValueOrEmpty(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}

	return v.ValueString()
}

// rangeInt64Validator restricts an integer attribute to a closed range.
type rangeInt64Validator struct {
	// low and high bound the accepted values, inclusive.
	low, high int64
	// what names the thing being validated.
	what string
	// explanation states what the values mean.
	explanation string
}

func (v rangeInt64Validator) Description(_ context.Context) string { return v.explanation }

func (v rangeInt64Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v rangeInt64Validator) ValidateInt64(
	_ context.Context,
	req validator.Int64Request,
	resp *validator.Int64Response,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if value := req.ConfigValue.ValueInt64(); value < v.low || value > v.high {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid "+v.what,
			fmt.Sprintf("%d is not a valid %s. %s.", value, v.what, v.explanation))
	}
}

// triggerWhenValidator restricts an outgoing webhook's trigger mode.
func triggerWhenValidator() validatorInt64 {
	return rangeInt64Validator{
		low: 0, high: 1,
		what: "trigger mode",
		explanation: "Use 0 to fire when a message starts with a trigger word, or 1 to fire only " +
			"when a message is exactly a trigger word",
	}
}

// validatorSet is the framework's set validator interface.
type validatorSet = validator.Set

// nonEmptySetValidator rejects an empty set for an attribute whose whole
// purpose is what it lists, where the API would either fail obscurely or
// succeed and do nothing.
type nonEmptySetValidator struct{ what string }

func (v nonEmptySetValidator) Description(_ context.Context) string {
	return "must list at least one value"
}

func (v nonEmptySetValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nonEmptySetValidator) ValidateSet(
	_ context.Context,
	req validator.SetRequest,
	resp *validator.SetResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if len(req.ConfigValue.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty "+v.what,
			"This attribute must list at least one value.")
	}
}

// nonEmptySet rejects a set attribute that is set but lists nothing.
func nonEmptySet(what string) validatorSet { return nonEmptySetValidator{what: what} }
