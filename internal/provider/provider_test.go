// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"dadispace": providerserver.NewProtocol6WithError(New("test")()),
}

func testAccPreCheck(t *testing.T) {
	t.Helper()
	for _, name := range []string{"DADISPACE_ENDPOINT", "DADISPACE_TOKEN"} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests", name)
		}
	}
}

func TestProviderSchema(t *testing.T) {
	t.Parallel()
	factory := providerserver.NewProtocol6WithError(New("test")())
	if _, err := factory(); err != nil {
		t.Fatalf("instantiate protocol v6 provider server: %v", err)
	}
}

func TestNewBuildCarriesReleaseProvenance(t *testing.T) {
	t.Parallel()
	configured, ok := NewBuild("1.2.3", "abc123")().(*dadiSpaceProvider)
	if !ok {
		t.Fatal("NewBuild returned an unexpected provider implementation")
	}
	if configured.version != "1.2.3" || configured.commit != "abc123" {
		t.Fatalf("release provenance = %q/%q", configured.version, configured.commit)
	}
}
