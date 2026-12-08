// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccProjectResource(t *testing.T) {
	name := "tf-acc-" + acctest.RandString(10)
	resourceName := "dadispace_project.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProjectConfig(name, "Terraform acceptance project"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "display_name", "Terraform acceptance project"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config: testAccProjectConfig(name, "Terraform acceptance project updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "display_name", "Terraform acceptance project updated"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"timeouts",
				},
			},
		},
	})
}

func TestAccRegionsDataSource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "dadispace_regions" "test" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.dadispace_regions.test", "items.#"),
				),
			},
		},
	})
}

func TestAccRegionalCatalogDataSources(t *testing.T) {
	name := "tf-acc-" + acctest.RandString(10)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform regional catalog acceptance"
}

data "dadispace_machine_types" "test" {
  region = %[2]q
}

data "dadispace_images" "test" {
  region = %[2]q
}

data "dadispace_storage_classes" "test" {
  project_id = dadispace_project.test.id
  region     = %[2]q
}
`, name, testAccRegion()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.dadispace_machine_types.test", "items.#"),
					resource.TestCheckResourceAttrSet("data.dadispace_images.test", "items.#"),
					resource.TestCheckResourceAttrSet("data.dadispace_storage_classes.test", "items.#"),
				),
			},
		},
	})
}

func testAccProjectConfig(name, displayName string) string {
	return fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = %[2]q
  description  = "Managed by terraform-provider-dadispace acceptance tests."

  timeouts = {
    create = "2m"
    read   = "30s"
    update = "2m"
    delete = "2m"
  }
}

data "dadispace_project" "test" {
  id = dadispace_project.test.id
}
`, name, displayName)
}
