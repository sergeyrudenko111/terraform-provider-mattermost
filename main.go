// terraform-provider-mattermost is the Terraform provider for Mattermost.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/slop-place/terraform-provider-mattermost/internal/provider"
)

// version is set at build time with -ldflags.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false,
		"run the provider with support for debuggers such as delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/slop-place/mattermost",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
