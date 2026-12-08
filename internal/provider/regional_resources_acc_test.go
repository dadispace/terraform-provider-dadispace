// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	testingterraform "github.com/hashicorp/terraform-plugin-testing/terraform"
)

func requireRegionalAcceptance(t *testing.T) {
	t.Helper()
	if os.Getenv("DADISPACE_ACC_REGIONAL") == "" {
		t.Skip("set DADISPACE_ACC_REGIONAL=1 to run regional workload acceptance tests")
	}
}

func testAccRegion() string {
	return testAccEnvironmentValue("DADISPACE_ACC_REGION", "local")
}

func testAccEnvironmentValue(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func testAccKubernetesVersion() string {
	return testAccEnvironmentValue("DADISPACE_ACC_KUBERNETES_VERSION", "v1.35.0")
}

func testAccKubernetesMachineType() string {
	return testAccEnvironmentValue("DADISPACE_ACC_KUBERNETES_MACHINE_TYPE", "local-development")
}

func projectResourceImportID(resourceName string) resource.ImportStateIdFunc {
	return func(state *testingterraform.State) (string, error) {
		instance, ok := state.RootModule().Resources[resourceName]
		if !ok || instance.Primary == nil {
			return "", fmt.Errorf("resource %s is missing from Terraform state", resourceName)
		}
		return instance.Primary.Attributes["project_id"] + "/" + instance.Primary.ID, nil
	}
}

func TestAccProjectSpaceResource(t *testing.T) {
	projectName := "tf-acc-" + acctest.RandString(10)
	resourceName := "dadispace_project_space.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform Space acceptance"
}

resource "dadispace_project_space" "test" {
  project_id = dadispace_project.test.id
  space      = "computespace"
  enabled    = true
}
`, projectName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "space", "computespace"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: projectResourceImportID(resourceName),
				ImportStateVerifyIgnore: []string{
					"project_id",
					"timeouts",
				},
			},
		},
	})
}

func TestAccManagedDatabaseResource(t *testing.T) {
	requireRegionalAcceptance(t)
	project := strings.TrimSpace(os.Getenv("DADISPACE_ACC_PROJECT"))
	environment := strings.TrimSpace(os.Getenv("DADISPACE_ACC_ENVIRONMENT"))
	region := strings.TrimSpace(os.Getenv("DADISPACE_ACC_REGION"))
	databaseName := "db-" + acctest.RandString(10)
	resourceName := "dadispace_managed_database.test"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			for _, name := range []string{"DADISPACE_ACC_PROJECT", "DADISPACE_ACC_ENVIRONMENT", "DADISPACE_ACC_REGION",
				"TF_VAR_database_estimate_receipt", "TF_VAR_database_estimate_option_code"} {
				if strings.TrimSpace(os.Getenv(name)) == "" {
					t.Fatalf("%s is required for explicit database consent acceptance", name)
				}
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
variable "database_estimate_receipt" {
  type = string
  sensitive = true
  ephemeral = true
}
variable "database_estimate_option_code" {
  type = string
  sensitive = true
  ephemeral = true
}
data "dadispace_database_catalog" "selected" {
  project_id = %[1]q
  environment_id = %[4]q
  region = %[3]q
}
locals {
  database_defaults = jsondecode(data.dadispace_database_catalog.selected.catalog_json).defaults
}
resource "dadispace_managed_database" "test" {
  project_id = %[1]q
  environment_id = %[4]q
  name = %[2]q
  display_name = "Terraform DataSpace acceptance"
  region = %[3]q
  catalog_revision = data.dadispace_database_catalog.selected.revision
  engine = local.database_defaults.engine
  version = local.database_defaults.version
  class = local.database_defaults.class
  instances = local.database_defaults.instances
  storage_gib = local.database_defaults.storage_gib
  estimate_receipt = var.database_estimate_receipt
  estimate_option_code = var.database_estimate_option_code
  timeouts = { create = "15m", delete = "15m" }
}
data "dadispace_managed_database" "test" {
  project_id = %[1]q
  id = dadispace_managed_database.test.id
}
`, project, databaseName, region, environment),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", databaseName),
					resource.TestCheckResourceAttr(resourceName, "region", region),
					resource.TestCheckResourceAttrSet(resourceName, "storage_gib"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "status"),
				),
			},
			{
				ResourceName: resourceName, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       projectResourceImportID(resourceName),
				ImportStateVerifyIgnore: []string{"project_id", "timeouts"},
			},
		},
	})
}

func TestAccBlockVolumeResource(t *testing.T) {
	requireRegionalAcceptance(t)
	projectName := "tf-acc-" + acctest.RandString(10)
	volumeName := "vol-" + acctest.RandString(10)
	resourceName := "dadispace_block_volume.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform StorageSpace acceptance"
}

data "dadispace_storage_classes" "local" {
  project_id = dadispace_project.test.id
  region     = %[3]q
}

resource "dadispace_block_volume" "test" {
  project_id          = dadispace_project.test.id
  name                = %[2]q
  display_name        = "Terraform block volume"
  region              = %[3]q
  storage_class       = data.dadispace_storage_classes.local.items[0].code
  size_gib            = data.dadispace_storage_classes.local.items[0].min_size_gib
  access_mode         = "rwo"
  encrypted           = data.dadispace_storage_classes.local.items[0].encrypted
  delete_on_terminate = false

  timeouts = {
    create = "15m"
    update = "15m"
    delete = "15m"
  }
}

data "dadispace_block_volume" "test" {
  project_id = dadispace_project.test.id
  id         = dadispace_block_volume.test.id
}
`, projectName, volumeName, testAccRegion()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", volumeName),
					resource.TestCheckResourceAttr(resourceName, "region", testAccRegion()),
					resource.TestCheckResourceAttrSet(resourceName, "storage_class"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "status"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: projectResourceImportID(resourceName),
				ImportStateVerifyIgnore: []string{
					"project_id",
					"timeouts",
				},
			},
		},
	})
}

func TestAccNetworkResource(t *testing.T) {
	requireRegionalAcceptance(t)
	projectName := "tf-acc-" + acctest.RandString(10)
	networkName := "net-" + acctest.RandString(10)
	resourceName := "dadispace_network.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform NetworkSpace acceptance"
}

resource "dadispace_network" "test" {
  project_id  = dadispace_project.test.id
  name        = %[2]q
  display_name = "Terraform private network"
  region      = %[3]q
  internal    = true

  timeouts = {
    create = "15m"
    delete = "15m"
  }
}

data "dadispace_network" "test" {
  project_id = dadispace_project.test.id
  id         = dadispace_network.test.id
}
`, projectName, networkName, testAccRegion()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", networkName),
					resource.TestCheckResourceAttr(resourceName, "region", testAccRegion()),
					resource.TestCheckResourceAttr(resourceName, "internal", "true"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "status"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: projectResourceImportID(resourceName),
				ImportStateVerifyIgnore: []string{
					"project_id",
					"timeouts",
				},
			},
		},
	})
}
