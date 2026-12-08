// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	testingterraform "github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestCatalogRevisionAloneDoesNotPlanAnUpdate(t *testing.T) {
	requireTerraformForFixtures(t)
	api, server := newFixtureAPI(t)
	api.collection("/functions", "id", true)
	config := func(revision string, maxInstances int) string {
		return fixtureProvider(server.URL) + fmt.Sprintf(`
resource "dadispace_function" "f" {
  region           = "eu-central-1"
  catalog_revision = %q
  name             = "resize"
  runtime          = "node22"
  resource_class   = "256mb"
  artifact_ref     = "registry.example.com/acme/resize@sha256:bbbb"
  max_instances    = %d
}
`, revision, maxInstances)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("rev-1", 2)},
			{
				// The catalog moved on; nothing else changed: no update.
				Config:           config("rev-2", 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				// A real change carries the current revision.
				Config: config("rev-2", 4),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dadispace_function.f", "catalog_revision", "rev-2"),
					func(*testingterraform.State) error {
						body := api.lastBody(http.MethodPut, "/functions/")
						if body == nil || body["catalog_revision"] != "rev-2" || body["max_instances"] != float64(4) {
							return fmt.Errorf("update did not carry the current revision: %#v", body)
						}
						return nil
					},
				),
			},
		},
	})
}
