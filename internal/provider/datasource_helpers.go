package provider

import (
	"context"
	"errors"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// errDiagnostics stands in for a framework diagnostic collection that a helper
// could not pass back directly.
var errDiagnostics = errors.New("the configuration could not be read")

// lookupKey is the context key under which a lookup's extra inputs travel to
// the selector that needs them.
type lookupKey struct{}

// withLookup carries a lookup's context attributes to the selector.
func withLookup(ctx context.Context, lookup *lookupRequest) context.Context {
	return context.WithValue(ctx, lookupKey{}, lookup)
}

// lookupValue reads one of the context attributes a selector was given.
func lookupValue(ctx context.Context, name string) string {
	lookup, ok := ctx.Value(lookupKey{}).(*lookupRequest)
	if !ok {
		return ""
	}

	return lookup.values[name]
}

// --- shared attribute helpers --------------------------------------------

// computedString is a read-only string attribute.
func computedString(description string) dschema.StringAttribute {
	return dschema.StringAttribute{Computed: true, MarkdownDescription: description}
}

// computedInt64 is a read-only integer attribute.
func computedInt64(description string) dschema.Int64Attribute {
	return dschema.Int64Attribute{Computed: true, MarkdownDescription: description}
}

// computedBool is a read-only boolean attribute.
func computedBool(description string) dschema.BoolAttribute {
	return dschema.BoolAttribute{Computed: true, MarkdownDescription: description}
}

// computedStringSet is a read-only set of strings.
func computedStringSet(description string) dschema.SetAttribute {
	return dschema.SetAttribute{
		Computed:            true,
		ElementType:         types.StringType,
		MarkdownDescription: description,
	}
}

// computedStringMap is a read-only map of strings.
func computedStringMap(description string) dschema.MapAttribute {
	return dschema.MapAttribute{
		Computed:            true,
		ElementType:         types.StringType,
		MarkdownDescription: description,
	}
}

// requiredString is an input the practitioner must supply.
func requiredString(description string) dschema.StringAttribute {
	return dschema.StringAttribute{Required: true, MarkdownDescription: description}
}

// optionalString is an input the practitioner may supply.
func optionalString(description string) dschema.StringAttribute {
	return dschema.StringAttribute{Optional: true, MarkdownDescription: description}
}

// timestampDataAttributes are the created/updated pair on a read-only object.
func timestampDataAttributes(label string) map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"create_at": computedString("When the " + label + " was created (RFC 3339)."),
		"update_at": computedString("When the " + label + " was last changed (RFC 3339)."),
	}
}

// timestampValues renders the created/updated pair.
func timestampValues(created, updated int64) map[string]attrValue {
	return map[string]attrValue{
		"create_at": millisString(created),
		"update_at": millisString(updated),
	}
}

// attrValue aliases the framework's attribute value interface.
type attrValue = attr.Value

// mergeAttrs combines attribute maps into a new map.
func mergeAttrs(sources ...map[string]dschema.Attribute) map[string]dschema.Attribute {
	out := map[string]dschema.Attribute{}
	for _, m := range sources {
		maps.Copy(out, m)
	}

	return out
}

// mergeValues combines attribute value maps into a new map.
func mergeValues(sources ...map[string]attrValue) map[string]attrValue {
	out := map[string]attrValue{}
	for _, m := range sources {
		maps.Copy(out, m)
	}

	return out
}

// errChannelNeedsTeam reports a channel looked up by slug without a team.
var errChannelNeedsTeam = errors.New(
	"looking a channel up by name needs team_id as well, because a channel slug is only unique " +
		"within its team")

// pathRoot names a top-level attribute, for a diagnostic that points at one.
func pathRoot(name string) path.Path { return path.Root(name) }
