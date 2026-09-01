package provider

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// TestMain runs the suite, cleans up after it, and then checks that every
// configuration the suite registered was actually applied.
//
// The sweep comes first and runs whatever the outcome: a failed run is exactly
// the one that leaves objects behind, so cleaning up only after a success
// would clean up only when there was nothing to clean.
//
// The registry check is the other half of the coverage claim. Registering a
// configuration is what makes the option-coverage gate pass, so without it a
// resource could be given full marks by a template no test ever runs. Together
// the two say: the registry covers every option, and the run covers the whole
// registry.
func TestMain(m *testing.M) {
	code := m.Run()

	if os.Getenv("TF_ACC") != "" && !testing.Short() {
		sweepAfterRun()
	}

	// Only a whole run can be held to the whole registry: a run narrowed with
	// -run legitimately leaves most configurations unapplied.
	if code == 0 && os.Getenv("TF_ACC") != "" && !testing.Short() && !runWasFiltered() {
		if unapplied := unappliedConfigs(accRequirementMet); len(unapplied) > 0 {
			fmt.Fprintf(os.Stderr,
				"\nacceptance run finished without applying %d registered configuration(s):\n  %s\n"+
					"Every registered configuration must be applied by a test, or the "+
					"option-coverage gate is measuring something the suite never runs.\n",
				len(unapplied), strings.Join(unapplied, "\n  "))

			code = 1
		}
	}

	os.Exit(code)
}

// sweepAfterRun removes whatever the run left on the server.
//
// It is deliberately quiet about a failure to build a client: by this point
// the tests have already reported anything that matters, and a sweep that
// cannot connect has nothing to say that the run did not say first.
func sweepAfterRun() {
	client, err := mmclient.New(context.Background(), mmclient.Config{
		URL:      os.Getenv("MATTERMOST_URL"),
		Token:    os.Getenv("MATTERMOST_TOKEN"),
		Username: os.Getenv("MATTERMOST_USERNAME"),
		Password: os.Getenv("MATTERMOST_PASSWORD"),
		Insecure: os.Getenv("MATTERMOST_INSECURE") == "1",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nsweep: could not connect to clean up: %v\n", err)

		return
	}

	result := sweepAcceptanceObjects(context.Background(), client)
	fmt.Fprintf(os.Stderr, "\nsweep: %s\n", result)
}

// runWasFiltered reports whether -run narrowed the suite to a subset of its
// tests, in which case the registry check would be measuring a run that was
// never meant to be complete.
func runWasFiltered() bool {
	f := flag.Lookup("test.run")
	if f == nil {
		return false
	}

	value := f.Value.String()

	return value != "" && value != ".*"
}
