// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	testingterraform "github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccKubernetesClusterResource(t *testing.T) {
	requireRegionalAcceptance(t)
	projectName := "tf-acc-" + acctest.RandString(10)
	clusterName := "k8s-" + acctest.RandString(10)
	resourceName := "dadispace_kubernetes_cluster.test"
	dataSourceName := "data.dadispace_kubernetes_cluster.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckProjectResourceDestroyed(resourceName, "/kubernetes/clusters"),
		Steps: []resource.TestStep{
			{
				Config: testAccKubernetesClusterConfig(projectName, clusterName, 1, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", clusterName),
					resource.TestCheckResourceAttr(resourceName, "region", testAccRegion()),
					resource.TestCheckResourceAttr(resourceName, "version", testAccKubernetesVersion()),
					resource.TestCheckResourceAttr(resourceName, "node_pools.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.name", "workers"),
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.machine_type", testAccKubernetesMachineType()),
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.desired_nodes", "1"),
					resource.TestCheckResourceAttr(resourceName, "desired_generation", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "status"),
					resource.TestCheckResourceAttrPair(dataSourceName, "id", resourceName, "id"),
					resource.TestCheckResourceAttr(dataSourceName, "node_pools.0.desired_nodes", "1"),
				),
			},
			{
				Config: testAccKubernetesClusterConfig(projectName, clusterName, 2, 2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.desired_nodes", "2"),
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.min_nodes", "2"),
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.max_nodes", "2"),
					resource.TestCheckResourceAttr(resourceName, "desired_generation", "2"),
					resource.TestCheckResourceAttrPair(dataSourceName, "id", resourceName, "id"),
					resource.TestCheckResourceAttr(dataSourceName, "node_pools.0.desired_nodes", "2"),
				),
			},
			{
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "node_pools.0.desired_nodes", "2"),
					resource.TestCheckResourceAttr(resourceName, "desired_generation", "2"),
					resource.TestCheckResourceAttrSet(resourceName, "observed_generation"),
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

func testAccKubernetesClusterConfig(projectName, clusterName string, desiredNodes int, minimumNodes int) string {
	return fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform ContainerSpace acceptance"
}

resource "dadispace_kubernetes_cluster" "test" {
  project_id   = dadispace_project.test.id
  name         = %[2]q
  display_name = "Terraform acceptance cluster"
  region       = %[5]q
  version      = %[6]q

  node_pools = [{
    name          = "workers"
    machine_type  = %[7]q
    desired_nodes = %[3]d
    min_nodes     = %[4]d
    max_nodes     = %[3]d
  }]

  timeouts = {
    create = "20m"
    read   = "2m"
    update = "20m"
    delete = "20m"
  }
}

data "dadispace_kubernetes_cluster" "test" {
  project_id = dadispace_project.test.id
  id         = dadispace_kubernetes_cluster.test.id
}
`, projectName, clusterName, desiredNodes, minimumNodes, testAccRegion(), testAccKubernetesVersion(), testAccKubernetesMachineType())
}

func TestAccLoadBalancerResource(t *testing.T) {
	requireRegionalAcceptance(t)
	projectName := "tf-acc-" + acctest.RandString(10)
	appName := "lb-app-" + acctest.RandString(8)
	loadBalancerName := "lb-" + acctest.RandString(10)
	resourceName := "dadispace_load_balancer.test"
	dataSourceName := "data.dadispace_load_balancer.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckProjectResourceDestroyed(resourceName, "/load-balancers"),
		Steps: []resource.TestStep{
			{
				Config: testAccLoadBalancerConfig(projectName, appName, loadBalancerName, "acceptance"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", loadBalancerName),
					resource.TestCheckResourceAttr(resourceName, "region", testAccRegion()),
					resource.TestCheckResourceAttr(resourceName, "mode", "application"),
					resource.TestCheckResourceAttr(resourceName, "exposure", "public"),
					resource.TestCheckResourceAttr(resourceName, "ip_family", "ipv4"),
					resource.TestCheckResourceAttr(resourceName, "listeners.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "listeners.0.protocol", "http"),
					resource.TestCheckResourceAttr(resourceName, "listeners.0.port", "80"),
					resource.TestCheckResourceAttr(resourceName, "target_groups.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "target_groups.0.targets.0.kind", "application"),
					resource.TestCheckResourceAttrPair(resourceName, "target_groups.0.targets.0.resource_id", "dadispace_application.target", "id"),
					resource.TestCheckResourceAttr(resourceName, "labels.environment", "acceptance"),
					resource.TestCheckResourceAttr(resourceName, "desired_generation", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "status"),
					resource.TestCheckResourceAttrPair(dataSourceName, "id", resourceName, "id"),
					resource.TestCheckResourceAttr(dataSourceName, "labels.environment", "acceptance"),
				),
			},
			{
				Config: testAccLoadBalancerConfig(projectName, appName, loadBalancerName, "updated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "labels.environment", "updated"),
					resource.TestCheckResourceAttr(resourceName, "desired_generation", "2"),
					resource.TestCheckResourceAttrPair(dataSourceName, "id", resourceName, "id"),
					resource.TestCheckResourceAttr(dataSourceName, "labels.environment", "updated"),
				),
			},
			{
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "labels.environment", "updated"),
					resource.TestCheckResourceAttr(resourceName, "desired_generation", "2"),
					resource.TestCheckResourceAttrSet(resourceName, "observed_generation"),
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

func testAccLoadBalancerConfig(projectName, appName, loadBalancerName, environment string) string {
	return fmt.Sprintf(`
resource "dadispace_project" "test" {
  name         = %[1]q
  display_name = "Terraform LoadBalancerSpace acceptance"
}

resource "dadispace_application" "target" {
  project_id   = dadispace_project.test.id
  name         = %[2]q
  display_name = "Terraform load balancer target"
  region       = %[5]q
  source_type  = "image"
  image        = "nginxinc/nginx-unprivileged"
  tag          = "1.27-alpine"
  replicas     = 1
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

resource "dadispace_load_balancer" "test" {
  project_id   = dadispace_project.test.id
  name         = %[3]q
  display_name = "Terraform application gateway"
  region       = %[5]q
  mode         = "application"
  exposure     = "public"
  ip_family    = "ipv4"

  listeners = [{
    name                 = "http"
    protocol             = "http"
    port                 = 80
    default_target_group = "application"
  }]

  target_groups = [{
    name     = "application"
    protocol = "http"
    port     = 8080
    targets = [{
      kind        = "application"
      resource_id = dadispace_application.target.id
      port        = 8080
      weight      = 100
    }]
    health_check = {
      protocol            = "http"
      path                = "/"
      interval_seconds    = 30
      timeout_seconds     = 5
      healthy_threshold   = 1
      unhealthy_threshold = 3
    }
  }]

  labels = {
    managed_by  = "terraform"
    environment = %[4]q
  }

  timeouts = {
    create = "15m"
    read   = "2m"
    update = "15m"
    delete = "15m"
  }
}

data "dadispace_load_balancer" "test" {
  project_id = dadispace_project.test.id
  id         = dadispace_load_balancer.test.id
}
`, projectName, appName, loadBalancerName, environment, testAccRegion())
}

func testAccCheckProjectResourceDestroyed(resourceName, family string) resource.TestCheckFunc {
	return func(state *testingterraform.State) error {
		instance, ok := state.RootModule().Resources[resourceName]
		if !ok || instance.Primary == nil || instance.Primary.ID == "" {
			return nil
		}
		project := instance.Primary.Attributes["project_id"]
		if project == "" {
			return fmt.Errorf("destroy verification for %s has no project_id", resourceName)
		}
		api, err := testAccAPIClient()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var current map[string]any
		err = api.Do(
			ctx,
			http.MethodGet,
			client.ProjectPath(project)+family+"/"+client.Escape(instance.Primary.ID),
			nil,
			"",
			&current,
		)
		if client.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("verify %s destruction: %w", resourceName, err)
		}
		return fmt.Errorf("%s %s still exists after Terraform destroy", resourceName, instance.Primary.ID)
	}
}

func testAccAPIClient() (*client.Client, error) {
	return client.New(
		os.Getenv("DADISPACE_ENDPOINT"),
		os.Getenv("DADISPACE_TOKEN"),
		os.Getenv("DADISPACE_PROJECT"),
		"terraform-provider-dadispace/acceptance",
		30*time.Second,
	)
}
