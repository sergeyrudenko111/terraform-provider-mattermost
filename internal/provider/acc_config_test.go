package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

//nolint:gochecknoinits // registering coverage must happen without TF_ACC
func init() {
	registerAccConfig("mattermost_config",
		testAccConfigOne, testAccConfigTwo, testAccConfigUnknownSetting)
}

// The settings the configuration test writes are deliberately harmless ones:
// a support page address and a couple of display defaults, none of which
// changes how the server behaves for anyone using it. The test puts them back
// on destroy, which is the resource's own restore path being exercised.

const testAccConfigOne = `
resource "mattermost_config" "test" {
  settings = jsonencode({
    SupportSettings = {
      AboutLink   = "https://example.com/about"
      HelpLink    = "https://example.com/help"
    }
  })
}
`

const testAccConfigTwo = `
resource "mattermost_config" "test" {
  settings = jsonencode({
    SupportSettings = {
      AboutLink = "https://example.com/about-updated"
      HelpLink  = "https://example.com/help-updated"
    }
    DisplaySettings = {
      MaxMarkdownNodes = 500
    }
  })
}
`

// TestAccConfig covers managing a subset of the server configuration: taking
// settings over, changing them, widening the set that is managed, and putting
// everything back on destroy.
func TestAccConfig(t *testing.T) {
	skipUnlessAcceptance(t)

	// What the settings hold now is what destroying the resource must restore,
	// so it is recorded before Terraform runs and checked after it finishes.
	before := readConfigStrings(t, "SupportSettings", "AboutLink", "HelpLink")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		CheckDestroy:             checkConfigRestored(t, "SupportSettings", before),
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccConfigOne),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("mattermost_config.test", "id", "config"),
					resource.TestCheckResourceAttrSet("mattermost_config.test", "restore"),
					checkConfigString(t, "SupportSettings", "AboutLink",
						"https://example.com/about"),
					checkConfigString(t, "SupportSettings", "HelpLink",
						"https://example.com/help"),
				),
			},
			{
				// Changing the managed settings, and bringing another section
				// under management alongside them.
				Config: accConfig(testAccConfigTwo),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkConfigString(t, "SupportSettings", "AboutLink",
						"https://example.com/about-updated"),
					checkConfigString(t, "DisplaySettings", "MaxMarkdownNodes", "500"),
					// The restore point must still be the values from before
					// the first apply, not the ones the first apply wrote.
					checkRestoreUnchanged(t, before),
				),
			},
		},
	})
}

// testAccConfigUnknownSetting names a setting no server has, to prove the
// provider says so rather than reporting a silent success.
const testAccConfigUnknownSetting = `
resource "mattermost_config" "test" {
  settings = jsonencode({
    SupportSettings = {
      ThisSettingDoesNotExist = "anything"
    }
  })
}
`

// TestAccConfigUnknownSetting covers the guard against a mistyped or
// since-removed setting.
//
// Mattermost's configuration patch takes a whole configuration object and
// ignores anything it does not recognise, so without this check a typo would
// apply cleanly and change nothing.
func TestAccConfigUnknownSetting(t *testing.T) {
	skipUnlessAcceptance(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6Providers,
		Steps: []resource.TestStep{
			{
				Config: accConfig(testAccConfigUnknownSetting),
				// Terraform wraps a diagnostic across lines, so the pattern
				// matches the setting's name rather than the whole sentence.
				ExpectError: regexp.MustCompile(`(?s)no such setting.*ThisSettingDoesNotExist`),
			},
		},
	})
}

// readConfigStrings reads named settings out of one section of the live
// configuration.
func readConfigStrings(t *testing.T, section string, names ...string) map[string]string {
	t.Helper()

	client := testAccClient(t)

	cfg, _, err := client.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("reading the server configuration: %v", err)
	}

	values := configSection(t, cfg, section)
	out := make(map[string]string, len(names))

	for _, name := range names {
		out[name] = fmt.Sprint(values[name])
	}

	return out
}

// configSection renders one section of the configuration as a plain map.
func configSection(t *testing.T, cfg any, section string) map[string]any {
	t.Helper()

	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("encoding the server configuration: %v", err)
	}

	var whole map[string]any
	if err := json.Unmarshal(encoded, &whole); err != nil {
		t.Fatalf("decoding the server configuration: %v", err)
	}

	values, ok := whole[section].(map[string]any)
	if !ok {
		t.Fatalf("the server configuration has no %s section", section)
	}

	return values
}

// checkConfigString asserts a setting holds a value on the live server, rather
// than only in Terraform state.
func checkConfigString(t *testing.T, section, name, want string) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		client := testAccClient(t)

		cfg, _, err := client.GetConfig(context.Background())
		if err != nil {
			return fmt.Errorf("reading the server configuration: %w", err)
		}

		if got := fmt.Sprint(configSection(t, cfg, section)[name]); got != want {
			return fmt.Errorf("%w: %s.%s is %q, want %q",
				ErrConfigNotApplied, section, name, got, want)
		}

		return nil
	}
}

// checkConfigRestored asserts that destroying the resource put the settings
// back to what they held before the test ran.
func checkConfigRestored(
	t *testing.T, section string, before map[string]string,
) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		client := testAccClient(t)

		cfg, _, err := client.GetConfig(context.Background())
		if err != nil {
			return fmt.Errorf("reading the server configuration: %w", err)
		}

		values := configSection(t, cfg, section)

		for name, want := range before {
			if got := fmt.Sprint(values[name]); got != want {
				return fmt.Errorf("%w: %s.%s is %q after destroy, want the original %q",
					ErrConfigNotRestored, section, name, got, want)
			}
		}

		return nil
	}
}

// checkRestoreUnchanged asserts the recorded restore point still describes the
// values from before Terraform first took the settings over.
func checkRestoreUnchanged(t *testing.T, before map[string]string) resource.TestCheckFunc {
	t.Helper()

	return func(state *terraform.State) error {
		raw, err := lookupAttr(state, "mattermost_config.test", "restore")
		if err != nil {
			return err
		}

		var recorded map[string]map[string]any
		if err := json.Unmarshal([]byte(raw), &recorded); err != nil {
			return fmt.Errorf("decoding the recorded restore point: %w", err)
		}

		for name, want := range before {
			if got := fmt.Sprint(recorded["SupportSettings"][name]); got != want {
				return fmt.Errorf("%w: the restore point holds %q for %s, want %q",
					ErrConfigNotRestored, got, name, want)
			}
		}

		return nil
	}
}

// Errors the configuration checks return.
var (
	// ErrConfigNotApplied reports a setting that did not reach the server.
	ErrConfigNotApplied = errors.New("setting was not applied to the server")
	// ErrConfigNotRestored reports a setting left changed after a destroy.
	ErrConfigNotRestored = errors.New("setting was not restored")
)
