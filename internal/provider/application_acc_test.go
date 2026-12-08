// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	testingterraform "github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccApplicationResource(t *testing.T) {
	projectName := "tf-acc-" + acctest.RandString(10)
	appName := "app-" + acctest.RandString(10)
	resourceName := "dadispace_application.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccApplicationConfig(projectName, appName, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", appName),
					resource.TestCheckResourceAttr(resourceName, "region", testAccRegion()),
					resource.TestCheckResourceAttr(resourceName, "source_type", "image"),
					resource.TestCheckResourceAttr(resourceName, "replicas", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config: testAccApplicationConfig(projectName, appName, 2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "replicas", "2"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(state *testingterraform.State) (string, error) {
					instance := state.RootModule().Resources[resourceName]
					return instance.Primary.Attributes["project_id"] + "/" + instance.Primary.ID, nil
				},
				ImportStateVerifyIgnore: []string{
					"build_env",
					"project_id",
					"timeouts",
				},
			},
		},
	})
}

func testAccApplicationConfig(projectName, appName string, replicas int) string {
	return fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform AppSpace acceptance"
}

resource "dadispace_application" "test" {
  project_id  = dadispace_project.test.id
  name        = %[2]q
  display_name = "Terraform acceptance application"
  region      = %[4]q
  source_type = "image"
  image       = "nginxinc/nginx-unprivileged"
  tag         = "1.27-alpine"
  replicas    = %[3]d
  memory_bytes = 134217728
  nano_cpus    = 250000000

  ports = [{
    name           = "http"
    container_port = 8080
    protocol       = "tcp"
    scheme         = "http"
  }]

  healthcheck_type             = "http"
  healthcheck_http_path        = "/"
  healthcheck_port             = 8080
  healthcheck_interval_seconds = 30
  healthcheck_timeout_seconds  = 5
  healthcheck_retries          = 3
}

data "dadispace_application" "test" {
  project_id = dadispace_project.test.id
  id         = dadispace_application.test.id
}
`, projectName, appName, replicas, testAccRegion())
}
