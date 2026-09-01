package provider

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"
)

func TestOptString(t *testing.T) {
	t.Parallel()

	if got := optString(""); !got.IsNull() {
		t.Errorf("optString(\"\") = %v, want null so an unset attribute stays unset", got)
	}
	if got := optString("x"); got.ValueString() != "x" {
		t.Errorf("optString(\"x\") = %v, want x", got)
	}
}

func TestPtrString(t *testing.T) {
	t.Parallel()

	if got := ptrString(nil); !got.IsNull() {
		t.Errorf("ptrString(nil) = %v, want null", got)
	}
	// A pointer to the empty string means "set to empty", which is not the
	// same as unset, so it must survive.
	if got := ptrString(model.NewPointer("")); got.IsNull() {
		t.Error("ptrString(&\"\") should be the empty string, not null")
	}
	if got := ptrString(model.NewPointer("x")); got.ValueString() != "x" {
		t.Errorf("ptrString(&\"x\") = %v, want x", got)
	}
}

func TestPtrBool(t *testing.T) {
	t.Parallel()

	if got := ptrBool(nil); !got.IsNull() {
		t.Errorf("ptrBool(nil) = %v, want null", got)
	}
	if got := ptrBool(model.NewPointer(true)); !got.ValueBool() {
		t.Error("ptrBool(&true) should be true")
	}
}

func TestOptInt64(t *testing.T) {
	t.Parallel()

	if got := optInt64(0); !got.IsNull() {
		t.Errorf("optInt64(0) = %v, want null: Mattermost writes an unset number as zero", got)
	}
	if got := optInt64(7); got.ValueInt64() != 7 {
		t.Errorf("optInt64(7) = %v, want 7", got)
	}
}

func TestMillisString(t *testing.T) {
	t.Parallel()

	if got := millisString(0); !got.IsNull() {
		t.Errorf("millisString(0) = %v, want null: zero means never", got)
	}

	// 2026-01-31T15:04:05Z
	want := "2026-01-31T15:04:05Z"

	when, err := time.Parse(time.RFC3339, want)
	if err != nil {
		t.Fatalf("parsing the fixture: %v", err)
	}

	if got := millisString(when.UnixMilli()); got.ValueString() != want {
		t.Errorf("millisString = %q, want %q", got.ValueString(), want)
	}
}

func TestMillisFromString(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics

	if got := millisFromString(types.StringNull(), "when", &diags); got != 0 {
		t.Errorf("millisFromString(null) = %d, want 0", got)
	}
	if got := millisFromString(types.StringValue(""), "when", &diags); got != 0 {
		t.Errorf("millisFromString(\"\") = %d, want 0", got)
	}
	if diags.HasError() {
		t.Errorf("an unset timestamp should not be an error: %v", diags)
	}

	got := millisFromString(types.StringValue("2026-01-31T15:04:05Z"), "when", &diags)
	if got != 1769871845000 {
		t.Errorf("millisFromString = %d, want 1769871845000", got)
	}

	millisFromString(types.StringValue("half past three"), "when", &diags)
	if !diags.HasError() {
		t.Error("an unreadable timestamp should be reported against its attribute")
	}
}

func TestScalarsToAPIValues(t *testing.T) {
	t.Parallel()

	if got := strValue(types.StringNull()); got != "" {
		t.Errorf("strValue(null) = %q, want empty", got)
	}
	if got := strValue(types.StringUnknown()); got != "" {
		t.Errorf("strValue(unknown) = %q, want empty", got)
	}
	if got := strValue(types.StringValue("x")); got != "x" {
		t.Errorf("strValue = %q, want x", got)
	}

	if strPtr(types.StringNull()) != nil {
		t.Error("strPtr(null) should be nil, so the field is omitted")
	}
	if got := strPtr(types.StringValue("x")); got == nil || *got != "x" {
		t.Error("strPtr should point at the value")
	}

	if boolValue(types.BoolNull()) {
		t.Error("boolValue(null) should be false")
	}
	if !boolValue(types.BoolValue(true)) {
		t.Error("boolValue(true) should be true")
	}
	if boolPtr(types.BoolUnknown()) != nil {
		t.Error("boolPtr(unknown) should be nil")
	}
	if got := boolPtr(types.BoolValue(false)); got == nil || *got {
		t.Error("boolPtr(false) should point at false, not be nil")
	}

	if got := int64Value(types.Int64Null()); got != 0 {
		t.Errorf("int64Value(null) = %d, want 0", got)
	}
	if got := intValue(types.Int64Value(5)); got != 5 {
		t.Errorf("intValue = %d, want 5", got)
	}
	if int64Ptr(types.Int64Null()) != nil {
		t.Error("int64Ptr(null) should be nil")
	}
	if got := int64Ptr(types.Int64Value(9)); got == nil || *got != 9 {
		t.Error("int64Ptr should point at the value")
	}
}

func TestStringCollections(t *testing.T) {
	t.Parallel()

	if got := stringSet(nil); !got.IsNull() {
		t.Error("stringSet(nil) should be null")
	}
	if got := stringList(nil); !got.IsNull() {
		t.Error("stringList(nil) should be null")
	}
	if got := stringMap(nil); !got.IsNull() {
		t.Error("stringMap(nil) should be null")
	}

	set := stringSet([]string{"b", "a"})
	if len(set.Elements()) != 2 {
		t.Errorf("stringSet: %d elements, want 2", len(set.Elements()))
	}

	list := stringList([]string{"b", "a"})
	if len(list.Elements()) != 2 {
		t.Errorf("stringList: %d elements, want 2", len(list.Elements()))
	}

	m := stringMap(map[string]string{"k": "v"})
	if len(m.Elements()) != 1 {
		t.Errorf("stringMap: %d elements, want 1", len(m.Elements()))
	}
}

func TestToStringSlice(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var diags diag.Diagnostics

	if got := toStringSlice(ctx, types.SetNull(types.StringType), &diags); got != nil {
		t.Errorf("toStringSlice(null) = %v, want nil", got)
	}

	set := types.SetValueMust(types.StringType,
		[]attr.Value{types.StringValue("a"), types.StringValue("b")})
	if got := toStringSlice(ctx, set, &diags); len(got) != 2 {
		t.Errorf("toStringSlice(set) = %v, want two elements", got)
	}

	list := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a")})
	if got := toStringSlice(ctx, list, &diags); len(got) != 1 {
		t.Errorf("toStringSlice(list) = %v, want one element", got)
	}

	// A collection type the helper does not know about is a bug, and must be
	// reported rather than silently producing nothing.
	toStringSlice(ctx, types.BoolValue(true), &diags)
	if !diags.HasError() {
		t.Error("an unexpected collection type should be reported")
	}
}

func TestJSONString(t *testing.T) {
	t.Parallel()

	if got := jsonString(nil); !got.IsNull() {
		t.Error("jsonString(nil) should be null")
	}
	// An empty object carries no information, and reading as null keeps it out
	// of state rather than showing an attribute nobody set.
	if got := jsonString(map[string]any{}); !got.IsNull() {
		t.Errorf("jsonString({}) = %v, want null", got)
	}
	if got := jsonString([]string{}); !got.IsNull() {
		t.Errorf("jsonString([]) = %v, want null", got)
	}

	got := jsonString(map[string]any{"a": 1})
	if got.ValueString() != `{"a":1}` {
		t.Errorf("jsonString = %q, want the encoded object", got.ValueString())
	}

	// A value that cannot be encoded must not panic.
	if got := jsonString(make(chan int)); !got.IsNull() {
		t.Error("jsonString of an unencodable value should be null")
	}
}

func TestJSONObject(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics

	if got := jsonObject(types.StringNull(), "props", &diags); got != nil {
		t.Errorf("jsonObject(null) = %v, want nil", got)
	}
	if got := jsonObject(types.StringValue("  "), "props", &diags); got != nil {
		t.Errorf("jsonObject(blank) = %v, want nil", got)
	}
	if diags.HasError() {
		t.Errorf("an unset object should not be an error: %v", diags)
	}

	got := jsonObject(types.StringValue(`{"a":1}`), "props", &diags)
	if len(got) != 1 {
		t.Errorf("jsonObject = %v, want one key", got)
	}

	jsonObject(types.StringValue("not json"), "props", &diags)
	if !diags.HasError() {
		t.Error("unparseable JSON should be reported against its attribute")
	}
}

func TestApplyStringSet(t *testing.T) {
	t.Parallel()

	// Never configured and still empty: leave it unset, so an attribute
	// nobody wrote does not appear in state as an empty collection.
	if got := applyStringSet(types.SetNull(types.StringType), nil); !got.IsNull() {
		t.Error("applyStringSet(null, empty) should stay null")
	}

	// Configured but empty at the server: an empty set, so the difference from
	// what was configured stays visible.
	configured := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("a")})
	got := applyStringSet(configured, nil)

	if got.IsNull() {
		t.Error("applyStringSet(configured, empty) should be an empty set, not null")
	}
	if len(got.Elements()) != 0 {
		t.Errorf("applyStringSet(configured, empty) = %v, want empty", got)
	}

	// The server's values are sorted, so a reordering is not a change.
	got = applyStringSet(configured, []string{"c", "a", "b"})
	if len(got.Elements()) != 3 {
		t.Errorf("applyStringSet = %v, want three elements", got)
	}
}

func TestApplyStringListKeepsOrder(t *testing.T) {
	t.Parallel()

	if got := applyStringList(types.ListNull(types.StringType), nil); !got.IsNull() {
		t.Error("applyStringList(null, empty) should stay null")
	}

	configured := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a")})
	if got := applyStringList(configured, nil); got.IsNull() {
		t.Error("applyStringList(configured, empty) should be an empty list")
	}

	// Order is meaningful in a list, so it must not be sorted away.
	got := applyStringList(configured, []string{"c", "a", "b"})
	first, ok := got.Elements()[0].(types.String)

	if !ok || first.ValueString() != "c" {
		t.Errorf("applyStringList reordered the server's values: %v", got)
	}
}

func TestApplyManagedMap(t *testing.T) {
	t.Parallel()

	server := map[string]string{"desktop": "all", "email": "true", "extra": "set-by-server"}

	// A map absent from the configuration manages nothing and stays null,
	// rather than filling up with the server's defaults.
	if got := applyManagedMap(types.MapNull(types.StringType), server); !got.IsNull() {
		t.Errorf("applyManagedMap(null, server) = %v, want null", got)
	}

	configured := types.MapValueMust(types.StringType, map[string]attr.Value{
		"desktop": types.StringValue("mention"),
	})

	got := applyManagedMap(configured, server)
	elements := got.Elements()

	if len(elements) != 1 {
		t.Fatalf("applyManagedMap = %v, want only the managed key", got)
	}

	desktop, ok := elements["desktop"].(types.String)
	if !ok || desktop.ValueString() != "all" {
		t.Errorf("applyManagedMap kept %v, want the server's value for the managed key", elements)
	}
	if _, present := elements["extra"]; present {
		t.Error("applyManagedMap should not adopt keys the configuration never named")
	}

	// A key the configuration names but the server does not have drops out
	// rather than being invented.
	missing := types.MapValueMust(types.StringType, map[string]attr.Value{
		"nonexistent": types.StringValue("x"),
	})
	if got := applyManagedMap(missing, server); len(got.Elements()) != 0 {
		t.Errorf("applyManagedMap = %v, want nothing for a key the server lacks", got)
	}

	// An empty but present map stays as it is.
	empty := types.MapValueMust(types.StringType, map[string]attr.Value{})
	if got := applyManagedMap(empty, server); len(got.Elements()) != 0 {
		t.Errorf("applyManagedMap(empty, server) = %v, want empty", got)
	}
}

func TestApplyManagedJSON(t *testing.T) {
	t.Parallel()

	server := map[string]any{"mine": "kept", "from_webhook": "true"}

	if got := applyManagedJSON(types.StringNull(), server); !got.IsNull() {
		t.Errorf("applyManagedJSON(null, server) = %v, want null", got)
	}

	got := applyManagedJSON(types.StringValue(`{"mine":"anything"}`), server)
	if got.ValueString() != `{"mine":"kept"}` {
		t.Errorf("applyManagedJSON = %q, want only the managed key with the server's value",
			got.ValueString())
	}

	// A configuration that is not an object at all is left alone; the
	// validator reports it.
	if got := applyManagedJSON(types.StringValue("nonsense"), server); got.ValueString() != "nonsense" {
		t.Errorf("applyManagedJSON of an unparseable value = %q, want it unchanged",
			got.ValueString())
	}
}

func TestRoleString(t *testing.T) {
	t.Parallel()

	if got := roleString(""); !got.IsNull() {
		t.Error("roleString(\"\") should be null")
	}
	if got := roleString("   "); !got.IsNull() {
		t.Error("roleString(blank) should be null")
	}

	// Sorted, so a server that reorders the roles does not read as a change.
	if got := roleString("team_user team_admin"); got.ValueString() != "team_admin team_user" {
		t.Errorf("roleString = %q, want the roles sorted", got.ValueString())
	}
}

func TestHasRole(t *testing.T) {
	t.Parallel()

	if !hasRole("system_user system_admin", "system_admin") {
		t.Error("hasRole should find a role in the list")
	}
	if hasRole("system_user", "system_admin") {
		t.Error("hasRole should not find a role that is absent")
	}
	// A prefix match would be wrong: system_user is not system_user_access_token.
	if hasRole("system_user", "system_user_access_token") {
		t.Error("hasRole must match whole roles, not prefixes")
	}
}

func TestSortedStrings(t *testing.T) {
	t.Parallel()

	if got := sortedStrings(nil); got != nil {
		t.Errorf("sortedStrings(nil) = %v, want nil", got)
	}

	in := []string{"c", "a", "b"}
	got := sortedStrings(in)

	if got[0] != "a" || got[2] != "c" {
		t.Errorf("sortedStrings = %v, want sorted", got)
	}
	// The input must not be disturbed: it is often the server's own slice.
	if in[0] != "c" {
		t.Error("sortedStrings should not sort its argument in place")
	}
}

func TestFirstNonEmpty(t *testing.T) {
	t.Parallel()

	if got := firstNonEmpty("", "", "third"); got != "third" {
		t.Errorf("firstNonEmpty = %q, want third", got)
	}
	if got := firstNonEmpty(); got != "" {
		t.Errorf("firstNonEmpty() = %q, want empty", got)
	}
}

func TestParseInt64(t *testing.T) {
	t.Parallel()

	got, err := parseInt64(" 42 ")
	if err != nil || got != 42 {
		t.Errorf("parseInt64(\" 42 \") = %d, %v, want 42", got, err)
	}

	if _, err := parseInt64("many"); err == nil {
		t.Error("parseInt64 should report an unreadable number")
	}
}

func TestEnvBool(t *testing.T) {
	// No t.Parallel: this test sets environment variables, which are process
	// state that a parallel test would race against.
	t.Setenv("MM_TEST_BOOL", "")

	if envBool("MM_TEST_BOOL") {
		t.Error("an unset variable should be false")
	}

	t.Setenv("MM_TEST_BOOL", "1")

	if !envBool("MM_TEST_BOOL") {
		t.Error("1 should be true")
	}

	t.Setenv("MM_TEST_BOOL", "maybe")

	if envBool("MM_TEST_BOOL") {
		t.Error("an unreadable value should be false rather than an error")
	}
}
