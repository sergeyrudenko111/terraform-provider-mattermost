package provider

import (
	"reflect"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

// The configuration resource manages a subset of several hundred settings, and
// the projection is what makes that possible: the shape comes from the
// practitioner's document, the values from the server's. Getting it wrong
// would mean either reporting settings nobody asked to manage, or silently
// dropping ones they did.

func TestProjectJSON(t *testing.T) {
	t.Parallel()

	server := map[string]any{
		"TeamSettings": map[string]any{
			"SiteName":        "Acme",
			"MaxUsersPerTeam": float64(50),
			"Unmanaged":       "left alone",
		},
		"ServiceSettings": map[string]any{"EnableCustomEmoji": true},
		"SqlSettings":     map[string]any{"DataSource": "secret"},
	}

	shape := map[string]any{
		"TeamSettings": map[string]any{"SiteName": nil, "MaxUsersPerTeam": nil},
	}

	got := projectJSON(server, shape)

	want := map[string]any{
		"TeamSettings": map[string]any{"SiteName": "Acme", "MaxUsersPerTeam": float64(50)},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("projectJSON = %#v, want %#v", got, want)
	}
}

func TestProjectJSONIgnoresWhatTheServerDoesNotHave(t *testing.T) {
	t.Parallel()

	got := projectJSON(
		map[string]any{"TeamSettings": map[string]any{"SiteName": "Acme"}},
		map[string]any{
			"TeamSettings":  map[string]any{"SiteName": nil, "Gone": nil},
			"MissingEntire": map[string]any{"X": nil},
		},
	)

	section, ok := got["TeamSettings"].(map[string]any)
	if !ok {
		t.Fatalf("projectJSON = %#v, want a TeamSettings section", got)
	}

	if _, present := section["Gone"]; present {
		t.Error("a setting the server does not have must not be invented")
	}
	if _, present := got["MissingEntire"]; present {
		t.Error("a whole section the server does not have must not be invented")
	}
}

func TestProjectJSONHandlesAScalarAgainstASection(t *testing.T) {
	t.Parallel()

	// If the practitioner writes a section where the server has a scalar, or
	// the other way about, the server's value is what is reported: the
	// mismatch then shows up as a plan difference rather than as a panic.
	got := projectJSON(
		map[string]any{"TeamSettings": "not a section"},
		map[string]any{"TeamSettings": map[string]any{"SiteName": nil}},
	)

	if got["TeamSettings"] != "not a section" {
		t.Errorf("projectJSON = %#v, want the server's value", got)
	}
}

func TestMissingSettings(t *testing.T) {
	t.Parallel()

	stored := map[string]any{
		"TeamSettings": map[string]any{"SiteName": "Acme"},
	}

	wanted := map[string]any{
		"TeamSettings":   map[string]any{"SiteName": nil, "Typo": nil},
		"MissingSection": map[string]any{"X": nil},
	}

	got := missingSettings(stored, wanted, "")

	want := []string{"MissingSection", "TeamSettings.Typo"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("missingSettings = %v, want %v", got, want)
	}

	if len(missingSettings(stored, map[string]any{
		"TeamSettings": map[string]any{"SiteName": nil},
	}, "")) != 0 {
		t.Error("a document the server has in full should report nothing missing")
	}
}

func TestUnknownSettingsErrorNamesThem(t *testing.T) {
	t.Parallel()

	err := &unknownSettingsError{paths: []string{"A.B", "C"}}

	message := err.Error()
	for _, want := range []string{"A.B", "C", "no such setting"} {
		if !contains(message, want) {
			t.Errorf("Error() = %q, want it to mention %q", message, want)
		}
	}
}

func TestWithoutRedacted(t *testing.T) {
	t.Parallel()

	in := map[string]any{
		"SqlSettings": map[string]any{
			"DataSource":   model.FakeSetting,
			"QueryTimeout": float64(30),
		},
		"EmailSettings": map[string]any{"SMTPPassword": model.FakeSetting},
		"TeamSettings":  map[string]any{"SiteName": "Acme"},
	}

	got := withoutRedacted(in)

	sql, ok := got["SqlSettings"].(map[string]any)
	if !ok {
		t.Fatalf("withoutRedacted = %#v, want SqlSettings kept for its readable setting", got)
	}
	if _, present := sql["DataSource"]; present {
		t.Error("a redacted value must not be written back: it would replace a real credential")
	}
	if sql["QueryTimeout"] != float64(30) {
		t.Error("a readable setting beside a redacted one must survive")
	}

	// A section with nothing left in it drops out entirely, rather than being
	// sent as an empty object.
	if _, present := got["EmailSettings"]; present {
		t.Error("a section of nothing but redacted values should be dropped")
	}

	team, ok := got["TeamSettings"].(map[string]any)
	if !ok || team["SiteName"] != "Acme" {
		t.Error("an untouched section should survive")
	}
}

func TestConfigModelApplyRecordsTheRestorePointOnce(t *testing.T) {
	t.Parallel()

	var m configModel

	m.Apply(&serverConfig{
		Managed: map[string]any{"TeamSettings": map[string]any{"SiteName": "New"}},
		Restore: map[string]any{"TeamSettings": map[string]any{"SiteName": "Original"}},
	})

	first := m.Restore.ValueString()
	if first == "" {
		t.Fatal("the restore point should be recorded when the resource is created")
	}

	// A later apply must not move the restore point: it is what the server
	// held before Terraform took the settings over, not what it holds now.
	m.Apply(&serverConfig{
		Managed: map[string]any{"TeamSettings": map[string]any{"SiteName": "Newer"}},
		Restore: map[string]any{"TeamSettings": map[string]any{"SiteName": "New"}},
	})

	if m.Restore.ValueString() != first {
		t.Errorf("Restore = %q, want the original %q", m.Restore.ValueString(), first)
	}
	if m.Settings.ValueString() == "" {
		t.Error("Settings should report what the server now holds")
	}
	if m.GetID().ValueString() != "config" {
		t.Errorf("ID = %v, want the singleton identifier", m.ID)
	}
}

func TestMergeSettings(t *testing.T) {
	t.Parallel()

	got := mergeSettings(
		map[string]any{"a": 1, "b": 2},
		map[string]any{"b": 3},
	)

	if got["a"] != 1 || got["b"] != 3 {
		t.Errorf("mergeSettings = %#v, want the later value to win", got)
	}
}

// contains reports whether s holds sub.
func contains(s, sub string) bool {
	return len(s) >= len(sub) && (len(sub) == 0 || indexOf(s, sub) >= 0)
}

// indexOf is strings.Index, spelled out so the test file needs no import for
// one call.
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}

	return -1
}
