package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// The provider's claim to cover the Mattermost API is kept honest in two
// halves. internal/apispec/coverage.py checks that every documented operation
// is classified; this checks that the classification's account of the provider
// matches the provider itself.
//
// Between them: no endpoint goes unaccounted for, no resource claims an
// endpoint that does not exist, and no resource exists without being claimed.

// classificationPath is where the classification lives, relative to this
// package.
const classificationPath = "../apispec/classification.json"

// apiClassification is one operation's entry in classification.json.
type apiClassification struct {
	// Kind is what the operation means to Terraform.
	Kind string `json:"kind"`
	// Op is the operation's identifier in Mattermost's own documentation.
	Op string `json:"op"`
	// Target names the resource or data source that drives it, when one does.
	Target string `json:"target"`
	// Reason says why an operation is not surfaced, when it is not.
	Reason string `json:"reason"`
}

// Targets returns the resources and data sources an operation backs.
func (c apiClassification) Targets() []string {
	if c.Target == "" {
		return nil
	}

	out := strings.Split(c.Target, ",")
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}

	return out
}

// loadClassification reads the classification.
func loadClassification(t *testing.T) map[string]apiClassification {
	t.Helper()

	raw, err := os.ReadFile(filepath.Clean(classificationPath))
	if err != nil {
		t.Fatalf("reading the API classification: %v", err)
	}

	var out map[string]apiClassification
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decoding the API classification: %v", err)
	}

	if len(out) == 0 {
		t.Fatal("the API classification is empty")
	}

	return out
}

// providerTypeNames returns every type name the provider offers.
func providerTypeNames(t *testing.T) map[string]bool {
	t.Helper()

	ctx := context.Background()
	names := map[string]bool{}

	for _, newResource := range providerResources() {
		resp := &resource.MetadataResponse{}
		newResource().Metadata(ctx,
			resource.MetadataRequest{ProviderTypeName: "mattermost"}, resp)
		names[resp.TypeName] = true
	}

	for _, newDataSource := range providerDataSources() {
		resp := &datasource.MetadataResponse{}
		newDataSource().Metadata(ctx,
			datasource.MetadataRequest{ProviderTypeName: "mattermost"}, resp)
		names[resp.TypeName] = true
	}

	return names
}

// TestAPIClassificationMatchesProvider reconciles the API classification with
// what the provider actually offers.
func TestAPIClassificationMatchesProvider(t *testing.T) {
	t.Parallel()

	classification := loadClassification(t)
	declared := providerTypeNames(t)

	// An endpoint may back more than one resource or data source — reading a
	// user by identifier is what both mattermost_user and mattermost_me are
	// made of — so a target is a comma-separated list.
	claimed := map[string]bool{}
	for _, entry := range classification {
		for _, name := range entry.Targets() {
			claimed[name] = true
		}
	}

	for _, name := range sortedNames(claimed) {
		if !declared[name] {
			t.Errorf("the API classification says %s covers an endpoint, but the provider "+
				"does not offer it; fix internal/apispec/classify.py", name)
		}
	}

	for _, name := range sortedNames(declared) {
		if !claimed[name] {
			t.Errorf("the provider offers %s, but no endpoint is classified against it; "+
				"add it to internal/apispec/classify.py", name)
		}
	}

	t.Logf("%d resources and data sources, %d classified operations",
		len(declared), len(classification))
}

// TestAPIClassificationIsWellFormed checks that every entry says something.
func TestAPIClassificationIsWellFormed(t *testing.T) {
	t.Parallel()

	kinds := map[string]bool{
		"resource": true, "datasource": true, "internal": true,
		"not-configuration": true, "client-only": true,
	}

	for key, entry := range loadClassification(t) {
		switch {
		case !kinds[entry.Kind]:
			t.Errorf("%s: unknown class %q", key, entry.Kind)
		case entry.Op == "":
			t.Errorf("%s: no operation identifier", key)
		case (entry.Kind == "resource" || entry.Kind == "datasource") && entry.Target == "":
			t.Errorf("%s: a %s must name its target", key, entry.Kind)
		case (entry.Kind == "not-configuration" || entry.Kind == "client-only") &&
			entry.Reason == "":
			t.Errorf("%s: a %s must give a reason", key, entry.Kind)
		}
	}
}

// sortedNames returns a set's members in order.
func sortedNames(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)

	return out
}
