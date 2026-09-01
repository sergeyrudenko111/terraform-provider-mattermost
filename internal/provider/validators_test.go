package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// runStringValidator applies a validator and reports whether it complained.
func runStringValidator(v validatorString, value types.String) bool {
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{
		Path:        path.Root("attr"),
		ConfigValue: value,
	}, resp)

	return resp.Diagnostics.HasError()
}

// runInt64Validator applies an integer validator.
func runInt64Validator(v validatorInt64, value types.Int64) bool {
	resp := &validator.Int64Response{}
	v.ValidateInt64(context.Background(), validator.Int64Request{
		Path:        path.Root("attr"),
		ConfigValue: value,
	}, resp)

	return resp.Diagnostics.HasError()
}

func TestValidatorsIgnoreUnsetValues(t *testing.T) {
	t.Parallel()

	// A validator must say nothing about a value that is not there: an
	// optional attribute left out, or one that will only be known after apply.
	validators := map[string]validatorString{
		"oneOf":            oneOf("thing", "a"),
		"pattern":          teamNameValidator(),
		"json":             isJSONObject(),
		"notEmpty":         notEmpty("thing"),
		"timestamp":        isTimestamp(),
		"id":               idValidator("thing"),
		"username":         usernameValidator(),
		"profileAttribute": profileAttributeNameValidator(),
	}

	for name, v := range validators {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if runStringValidator(v, types.StringNull()) {
				t.Error("a null value should not be validated")
			}
			if runStringValidator(v, types.StringUnknown()) {
				t.Error("an unknown value should not be validated")
			}
		})
	}
}

func TestOneOfValidator(t *testing.T) {
	t.Parallel()

	v := oneOf("channel type", "O", "P")

	if runStringValidator(v, types.StringValue("O")) {
		t.Error("O should be accepted")
	}
	if !runStringValidator(v, types.StringValue("D")) {
		t.Error("D should be rejected")
	}

	// The description has to name the accepted values, since that is what a
	// practitioner reads when the plan fails.
	if got := v.Description(context.Background()); got == "" {
		t.Error("the validator should describe what it accepts")
	}
	if got := v.MarkdownDescription(context.Background()); got == "" {
		t.Error("the validator should describe what it accepts in Markdown too")
	}
}

func TestSlugValidators(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"acme":      true,
		"acme-team": true,
		"acme_team": true,
		"a1":        true,
		"Acme":      false,
		"-acme":     false,
		"acme-":     false,
		"acme team": false,
		"acme.team": false,
		"":          false,
	}

	for value, want := range tests {
		if got := !runStringValidator(teamNameValidator(), types.StringValue(value)); got != want {
			t.Errorf("team name %q: accepted = %v, want %v", value, got, want)
		}
		if got := !runStringValidator(channelNameValidator(), types.StringValue(value)); got != want {
			t.Errorf("channel name %q: accepted = %v, want %v", value, got, want)
		}
	}
}

func TestUsernameValidator(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"acc":      true,
		"acc.name": true,
		"acc-name": true,
		"acc_name": true,
		"1acc":     true,
		"Acc":      false,
		".acc":     false,
		"acc name": false,
	}

	for value, want := range tests {
		if got := !runStringValidator(usernameValidator(), types.StringValue(value)); got != want {
			t.Errorf("username %q: accepted = %v, want %v", value, got, want)
		}
	}
}

func TestIDValidator(t *testing.T) {
	t.Parallel()

	v := idValidator("team ID")

	if runStringValidator(v, types.StringValue("abcdefghijklmnopqrstuvwxyz")) {
		t.Error("a 26-character identifier should be accepted")
	}
	if !runStringValidator(v, types.StringValue("too-short")) {
		t.Error("a short identifier should be rejected")
	}
	if !runStringValidator(v, types.StringValue("ABCDEFGHIJKLMNOPQRSTUVWXYZ")) {
		t.Error("an upper-case identifier should be rejected")
	}
}

func TestProfileAttributeNameValidator(t *testing.T) {
	t.Parallel()

	v := profileAttributeNameValidator()

	// The name becomes a CEL identifier, so a dash is not allowed however
	// natural it looks.
	for _, ok := range []string{"Location", "_private", "team_name", "a1"} {
		if runStringValidator(v, types.StringValue(ok)) {
			t.Errorf("%q should be accepted", ok)
		}
	}

	for _, bad := range []string{"my-field", "1st", "my field", "field!"} {
		if !runStringValidator(v, types.StringValue(bad)) {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestJSONObjectValidator(t *testing.T) {
	t.Parallel()

	v := isJSONObject()

	if runStringValidator(v, types.StringValue(`{"a":1}`)) {
		t.Error("an object should be accepted")
	}
	if runStringValidator(v, types.StringValue("   ")) {
		t.Error("a blank value should be left to the required-ness of the attribute")
	}
	if !runStringValidator(v, types.StringValue("not json")) {
		t.Error("unparseable JSON should be rejected")
	}
	if !runStringValidator(v, types.StringValue(`["a"]`)) {
		t.Error("an array is not an object and should be rejected")
	}
}

func TestNotEmptyValidator(t *testing.T) {
	t.Parallel()

	v := notEmpty("name")

	if runStringValidator(v, types.StringValue("x")) {
		t.Error("a value should be accepted")
	}
	if !runStringValidator(v, types.StringValue("   ")) {
		t.Error("a blank value should be rejected, rather than reaching the API")
	}
}

func TestTimestampValidator(t *testing.T) {
	t.Parallel()

	v := isTimestamp()

	if runStringValidator(v, types.StringValue("2026-01-31T15:04:05Z")) {
		t.Error("an RFC 3339 timestamp should be accepted")
	}
	if !runStringValidator(v, types.StringValue("2026-01-31")) {
		t.Error("a date alone should be rejected")
	}
}

func TestTriggerWhenValidator(t *testing.T) {
	t.Parallel()

	v := triggerWhenValidator()

	for _, ok := range []int64{0, 1} {
		if runInt64Validator(v, types.Int64Value(ok)) {
			t.Errorf("%d should be accepted", ok)
		}
	}
	for _, bad := range []int64{-1, 2} {
		if !runInt64Validator(v, types.Int64Value(bad)) {
			t.Errorf("%d should be rejected", bad)
		}
	}
	if runInt64Validator(v, types.Int64Null()) {
		t.Error("a null value should not be validated")
	}

	if v.Description(context.Background()) == "" ||
		v.MarkdownDescription(context.Background()) == "" {
		t.Error("the validator should describe what it accepts")
	}
}

func TestFixedValueValidators(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		v    validatorString
		good string
		bad  string
	}{
		{"team type", teamTypeValidator(), "O", "X"},
		{"channel type", channelTypeValidator(), "P", "D"},
		{"scheme scope", schemeScopeValidator(), "channel", "server"},
		{"notify level", notifyLevelValidator(), "mention", "sometimes"},
		{"content type", contentTypeValidator(), "application/json", "text/plain"},
		{"command method", commandMethodValidator(), "G", "DELETE"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if runStringValidator(tc.v, types.StringValue(tc.good)) {
				t.Errorf("%q should be accepted", tc.good)
			}
			if !runStringValidator(tc.v, types.StringValue(tc.bad)) {
				t.Errorf("%q should be rejected", tc.bad)
			}
		})
	}
}

func TestStringValueOrEmpty(t *testing.T) {
	t.Parallel()

	if got := stringValueOrEmpty(types.StringNull()); got != "" {
		t.Errorf("stringValueOrEmpty(null) = %q, want empty", got)
	}
	if got := stringValueOrEmpty(types.StringValue("x")); got != "x" {
		t.Errorf("stringValueOrEmpty = %q, want x", got)
	}
}
