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

func TestAccSecretResource(t *testing.T) {
	projectName := "tf-acc-" + acctest.RandString(10)
	secretName := "TF_ACC_" + acctest.RandString(10)
	resourceName := "dadispace_secret.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSecretConfig(projectName, secretName, "first-sensitive-value", "Initial value"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", secretName),
					resource.TestCheckResourceAttr(resourceName, "version", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config: testAccSecretConfig(projectName, secretName, "rotated-sensitive-value", "Rotated value"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Rotated value"),
					resource.TestCheckResourceAttr(resourceName, "version", "2"),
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
					"value",
				},
			},
		},
	})
}

func testAccSecretConfig(projectName, secretName, value, description string) string {
	return fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform SecuritySpace acceptance"
}

resource "dadispace_secret" "test" {
  project_id  = dadispace_project.test.id
  name        = %[2]q
  value       = %[3]q
  description = %[4]q
}
`, projectName, secretName, value, description)
}
