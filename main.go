// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"flag"
	"log"

	"github.com/dadispace/terraform-provider-dadispace/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with debugger support")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.NewBuild(version, commit), providerserver.ServeOpts{
		Address: "registry.terraform.io/dadispace/dadispace",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
