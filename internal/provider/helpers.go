package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattermost/mattermost/server/public/model"
)

// --- scalars: API value -> Terraform value -------------------------------

// optString maps an API string to a Terraform string, treating "" as null so
// that an unset optional attribute stays unset in state.
func optString(s string) types.String {
	if s == "" {
		return types.StringNull()
	}

	return types.StringValue(s)
}

// ptrString maps an API string pointer to a Terraform string. Mattermost uses
// a pointer where "set to empty" and "not set" differ, so a nil pointer maps
// to null and a pointer to "" maps to the empty string.
func ptrString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}

	return types.StringValue(*s)
}

// ptrBool maps an API bool pointer to a Terraform bool.
func ptrBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}

	return types.BoolValue(*b)
}

// optInt64 maps an API integer to a Terraform integer, treating 0 as null.
// Mattermost writes an unset numeric field as zero rather than as null.
func optInt64(v int64) types.Int64 {
	if v == 0 {
		return types.Int64Null()
	}

	return types.Int64Value(v)
}

// millisString renders a Mattermost timestamp — milliseconds since the Unix
// epoch, with zero standing for "never" — as RFC 3339, or null when unset.
func millisString(ms int64) types.String {
	if ms == 0 {
		return types.StringNull()
	}

	return types.StringValue(time.UnixMilli(ms).UTC().Format(time.RFC3339))
}

// millisFromString parses an RFC 3339 attribute into a Mattermost timestamp.
func millisFromString(v types.String, attrName string, diags *diagnostics) int64 {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return 0
	}

	parsed, err := time.Parse(time.RFC3339, v.ValueString())
	if err != nil {
		diags.AddError("Invalid timestamp in "+attrName,
			fmt.Sprintf("The value of %s must be an RFC 3339 timestamp, "+
				"for example 2026-01-31T15:04:05Z: %s", attrName, err))

		return 0
	}

	return parsed.UnixMilli()
}

// --- scalars: Terraform value -> API value -------------------------------

// strValue returns the value of a known string, or "" otherwise.
func strValue(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}

	return v.ValueString()
}

// strPtr returns a pointer to the value of a known, non-null string.
func strPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	return model.NewPointer(v.ValueString())
}

// boolValue returns the value of a known bool, or false otherwise.
func boolValue(v types.Bool) bool {
	if v.IsNull() || v.IsUnknown() {
		return false
	}

	return v.ValueBool()
}

// boolPtr returns a pointer to the value of a known, non-null bool.
func boolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	return model.NewPointer(v.ValueBool())
}

// int64Value returns the value of a known integer, or 0 otherwise.
func int64Value(v types.Int64) int64 {
	if v.IsNull() || v.IsUnknown() {
		return 0
	}

	return v.ValueInt64()
}

// intValue returns the value of a known integer as an int.
func intValue(v types.Int64) int { return int(int64Value(v)) }

// int64Ptr returns a pointer to the value of a known, non-null integer.
func int64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	return model.NewPointer(v.ValueInt64())
}

// --- collections ---------------------------------------------------------

// stringSet converts a slice of API strings into a Terraform set.
func stringSet(vals []string) types.Set {
	if vals == nil {
		return types.SetNull(types.StringType)
	}

	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}

	return types.SetValueMust(types.StringType, elems)
}

// stringList converts a slice of API strings into a Terraform list, keeping
// the server's ordering for the collections where it is meaningful.
func stringList(vals []string) types.List {
	if vals == nil {
		return types.ListNull(types.StringType)
	}

	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}

	return types.ListValueMust(types.StringType, elems)
}

// toStringSlice reads a Terraform set or list of strings into a Go slice.
func toStringSlice(ctx context.Context, v attr.Value, diags *diag.Diagnostics) []string {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return nil
	}

	var out []string

	switch tv := v.(type) {
	case types.Set:
		diags.Append(tv.ElementsAs(ctx, &out, false)...)
	case types.List:
		diags.Append(tv.ElementsAs(ctx, &out, false)...)
	default:
		diags.AddError("Unexpected collection type",
			fmt.Sprintf("cannot read %T as a collection of strings", v))
	}

	return out
}

// stringMap converts an API string map into a Terraform map.
func stringMap(m map[string]string) types.Map {
	if m == nil {
		return types.MapNull(types.StringType)
	}

	elems := make(map[string]attr.Value, len(m))
	for k, v := range m {
		elems[k] = types.StringValue(v)
	}

	return types.MapValueMust(types.StringType, elems)
}

// toStringMap reads a Terraform map into an API string map.
func toStringMap(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}

	out := map[string]string{}
	diags.Append(m.ElementsAs(ctx, &out, false)...)

	return out
}

// --- open-ended JSON -----------------------------------------------------
//
// Several Mattermost fields — a post's props, a channel's props, a plugin's
// settings — are open-ended JSON objects whose shape the API does not fix.
// Terraform needs a concrete type, so they are surfaced as a JSON-encoded
// string: nothing is lost, and the value round-trips.

// jsonString renders an arbitrary API value as a JSON string attribute.
func jsonString(v any) types.String {
	if v == nil {
		return types.StringNull()
	}

	b, err := json.Marshal(v)
	if err != nil {
		return types.StringNull()
	}
	if s := string(b); s == "null" || s == "{}" || s == "[]" {
		return types.StringNull()
	}

	return types.StringValue(string(b))
}

// jsonObject parses a JSON string attribute into an open-ended API object.
func jsonObject(v types.String, attrName string, diags *diagnostics) map[string]any {
	if v.IsNull() || v.IsUnknown() || strings.TrimSpace(v.ValueString()) == "" {
		return nil
	}

	out := map[string]any{}
	if err := json.Unmarshal([]byte(v.ValueString()), &out); err != nil {
		diags.AddError("Invalid JSON in "+attrName,
			fmt.Sprintf("The value of %s must be a JSON object: %s", attrName, err))

		return nil
	}

	return out
}

// --- drift-free collections ----------------------------------------------

// applyStringSet writes an API collection into state without inventing a value
// the practitioner never wrote.
//
// Mattermost answers with an empty array for a collection that was never set,
// so copying it straight into state would turn a null attribute into an empty
// set and fail Terraform's consistency check. Keeping null when both sides are
// empty leaves the two representations in agreement.
func applyStringSet(current types.Set, vals []string) types.Set {
	if len(vals) == 0 {
		// Never configured, and still empty: leave it unset.
		if current.IsNull() {
			return current
		}

		// Configured but empty at the API: an empty set, not a null one, so
		// the difference from the configured value stays visible.
		return types.SetValueMust(types.StringType, []attr.Value{})
	}

	return stringSet(sortedStrings(vals))
}

// applyStringList is applyStringSet for an ordered collection.
func applyStringList(current types.List, vals []string) types.List {
	if len(vals) == 0 {
		if current.IsNull() {
			return current
		}

		return types.ListValueMust(types.StringType, []attr.Value{})
	}

	return stringList(vals)
}

// applyManagedMap writes back only the keys a configuration actually manages.
//
// Mattermost fills in every key it knows about on the settings maps — a user's
// notification properties and timezone, a channel membership's notification
// properties — so writing the server's whole map into state would add keys the
// configuration never mentioned, and Terraform would reject the apply as
// inconsistent with the plan. Keeping the managed subset lets a practitioner
// set the handful of settings they care about and leave the rest to the
// server, which is how these maps are meant to be used.
//
// A map that is absent from the configuration manages nothing, and stays
// null: that is the same statement as an empty one, and it keeps an attribute
// the practitioner removed from reappearing filled with the server's defaults.
// An imported resource therefore starts with these maps unset, and the
// practitioner names the keys they want to manage.
func applyManagedMap(current types.Map, server map[string]string) types.Map {
	if current.IsNull() || current.IsUnknown() {
		return types.MapNull(types.StringType)
	}

	managed := current.Elements()
	if len(managed) == 0 {
		return current
	}

	kept := make(map[string]string, len(managed))
	for key := range managed {
		if value, ok := server[key]; ok {
			kept[key] = value
		}
	}

	return applyStringMap(current, kept)
}

// applyStringMap is applyStringSet for a map.
func applyStringMap(current types.Map, m map[string]string) types.Map {
	if len(m) == 0 {
		if current.IsNull() {
			return current
		}

		return types.MapValueMust(types.StringType, map[string]attr.Value{})
	}

	return stringMap(m)
}

// --- misc ----------------------------------------------------------------

// sortedStrings returns a copy of vals in ascending order, so that state
// written from an API response does not churn on ordering alone.
func sortedStrings(vals []string) []string {
	if vals == nil {
		return nil
	}

	out := slices.Clone(vals)
	sort.Strings(out)

	return out
}

// roleString renders a role list. Mattermost stores the roles held on a
// membership as a space-separated string; sorting it keeps state stable when
// the server reorders them.
func roleString(roles string) types.String {
	fields := strings.Fields(roles)
	if len(fields) == 0 {
		return types.StringNull()
	}
	sort.Strings(fields)

	return types.StringValue(strings.Join(fields, " "))
}

// hasRole reports whether a space-separated role list contains name.
func hasRole(roles, name string) bool {
	return slices.Contains(strings.Fields(roles), name)
}

// firstNonEmpty returns the first argument that is not the empty string.
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}

	return ""
}

// parseRFC3339 parses an RFC 3339 timestamp, for the validator and for the
// attributes that carry one.
func parseRFC3339(s string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parsing timestamp %q: %w", s, err)
	}

	return parsed, nil
}

// applyManagedJSON is applyManagedMap for an open-ended JSON object held as a
// string attribute.
//
// A post's props are the case that needs it: Mattermost adds its own
// bookkeeping — the username an integration posted under, a "from_webhook"
// marker — so reporting the server's whole object would add keys the
// configuration never wrote.
func applyManagedJSON(current types.String, server map[string]any) types.String {
	if current.IsNull() || current.IsUnknown() {
		return types.StringNull()
	}

	managed := map[string]any{}
	if err := json.Unmarshal([]byte(current.ValueString()), &managed); err != nil {
		// The configuration holds something that is not an object; the
		// validator will have said so already.
		return current
	}

	kept := make(map[string]any, len(managed))
	for key := range managed {
		if value, ok := server[key]; ok {
			kept[key] = value
		}
	}

	return jsonString(kept)
}

// parseInt64 reads a base-10 integer the API reported as a string.
func parseInt64(s string) (int64, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parsing %q as a number: %w", s, err)
	}

	return parsed, nil
}

// stringsFromList reads a Terraform list of strings that is already known,
// for the resources that carry a value forward rather than re-reading it.
func stringsFromList(v types.List) []string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	out := make([]string, 0, len(v.Elements()))

	for _, element := range v.Elements() {
		if s, ok := element.(types.String); ok {
			out = append(out, s.ValueString())
		}
	}

	return out
}

// nowRFC3339 renders the current moment, for the resources that record when
// something was done because the API keeps no record of it.
func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }
