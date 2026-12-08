// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	testingterraform "github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccComputeInstanceResource(t *testing.T) {
	if os.Getenv("DADISPACE_ACC_REGIONAL") == "" {
		t.Skip("set DADISPACE_ACC_REGIONAL=1 to run regional workload acceptance tests")
	}
	projectName := "tf-acc-" + acctest.RandString(10)
	instanceName := "vm-" + acctest.RandString(10)
	resourceName := "dadispace_compute_instance.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform ComputeSpace acceptance"
}

data "dadispace_machine_types" "local" {
  region = %[3]q
}

data "dadispace_images" "local" {
  region = %[3]q
}

resource "dadispace_compute_instance" "test" {
  project_id   = dadispace_project.test.id
  name         = %[2]q
  display_name = "Terraform acceptance VM"
  region       = %[3]q
  machine_type = data.dadispace_machine_types.local.items[0].code
  image_id     = data.dadispace_images.local.items[0].id
  root_disk_mib = max(
    data.dadispace_images.local.items[0].min_disk_mib,
    data.dadispace_images.local.items[0].min_disk_gib * 1024,
  )
  public_ipv4   = false

  timeouts = {
    create = "15m"
    delete = "15m"
  }
}

data "dadispace_compute_instance" "test" {
  project_id = dadispace_project.test.id
  id         = dadispace_compute_instance.test.id
}
`, projectName, instanceName, testAccRegion()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", instanceName),
					resource.TestCheckResourceAttr(resourceName, "region", testAccRegion()),
					resource.TestCheckResourceAttrSet(resourceName, "root_disk_mib"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "status"),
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
					"project_id",
					"timeouts",
					"user_data",
				},
			},
		},
	})
}
