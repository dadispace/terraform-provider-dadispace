// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	testingterraform "github.com/hashicorp/terraform-plugin-testing/terraform"
)

func requireTerraformForFixtures(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("terraform"); err != nil && os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		if os.Getenv("DADISPACE_REQUIRE_TERRAFORM_VALIDATE") == "1" {
			t.Fatalf("terraform binary required: %v", err)
		}
		t.Skip("terraform not installed; fixture lifecycle runs in provider CI")
	}
}

func fixtureProvider(endpoint string) string {
	return fmt.Sprintf(`
provider "dadispace" {
  endpoint        = %q
  token           = "fixture-token"
  default_project = "p1"
}
`, endpoint)
}

func fixtureImportID(name string) resource.ImportStateIdFunc {
	return func(state *testingterraform.State) (string, error) {
		return "p1/" + state.RootModule().Resources[name].Primary.ID, nil
	}
}

// TestFixtureLifecycleForParityResources drives create, read, update, import
// and destroy for every resource added for API parity, against recorded API
// behaviour, and asserts that write-only material never reaches state while
// still being sent to the API.
func TestFixtureLifecycleForParityResources(t *testing.T) {
	requireTerraformForFixtures(t)
	api, server := newFixtureAPI(t)
	api.collection("/functions", "id", true)
	api.collection("/network/certificates", "uid", false)
	api.collection("/git-repositories", "id", false)
	api.collection("/registry-credentials", "id", false)
	api.collection("/runners", "id", false)
	api.collection("/observe/alert-rules", "uid", false)
	api.collection("/ops/slos", "uid", false)
	api.collection("/notifications/channels", "id", false)

	config := func(suffix string) string {
		return fixtureProvider(server.URL) + fmt.Sprintf(`
resource "dadispace_function" "f" {
  region           = "eu-central-1"
  catalog_revision = "fn-rev-1"
  name             = "resize"
  runtime          = "node22"
  resource_class   = "256mb"
  artifact_ref     = "registry.example.com/acme/resize@sha256:%[2]s"
  max_instances    = 4
  triggers         = [{ name = "http", kind = "http", enabled = true }]
  labels           = { team = "media%[1]s" }
}
resource "dadispace_certificate" "c" {
  name     = "shop"
  cert_pem = "-----BEGIN CERTIFICATE-----%[1]s"
  key_pem  = "fixture-private-key"
}
resource "dadispace_git_repository" "g" {
  name      = "api"
  url       = "https://git.example.com/acme/api%[1]s.git"
  auth_type = "token"
  secret    = "fixture-git-token"
}
resource "dadispace_registry_credential" "r" {
  name   = "ghcr"
  server = "ghcr.io"
  secret = "fixture-registry-token"
}
resource "dadispace_runner" "run" {
  name        = "build%[1]s"
  labels      = ["linux"]
  concurrency = 2
}
resource "dadispace_alert_rule" "a" {
  name             = "cpu"
  signal           = "metric"
  metric           = "cpu_utilization"
  comparator       = ">"
  threshold        = 85.5
  duration_seconds = 300
  severity         = "major"
}
resource "dadispace_slo" "s" {
  name          = "availability"
  indicator     = "availability"
  objective_bps = 9990
  window_days   = 30
}
resource "dadispace_notification_channel" "n" {
  name        = "oncall%[1]s"
  type        = "slack"
  events      = ["deploy.failed"]
  webhook_url = "https://hooks.example.com/fixture"
}
`, suffix, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("dadispace_function.f", "id"),
					resource.TestCheckResourceAttr("dadispace_function.f", "status", "ready"),
					resource.TestCheckResourceAttr("dadispace_function.f", "desired_generation", "1"),
					resource.TestCheckResourceAttr("dadispace_alert_rule.a", "threshold", "85.5"),
					resource.TestCheckNoResourceAttr("dadispace_certificate.c", "key_pem"),
					resource.TestCheckNoResourceAttr("dadispace_git_repository.g", "secret"),
					resource.TestCheckNoResourceAttr("dadispace_registry_credential.r", "secret"),
					resource.TestCheckNoResourceAttr("dadispace_notification_channel.n", "webhook_url"),
					func(*testingterraform.State) error {
						for suffix, key := range map[string]string{"/network/certificates": "key_pem", "/git-repositories": "secret",
							"/registry-credentials": "secret", "/notifications/channels": "webhook_url"} {
							if body := api.lastBody(http.MethodPost, suffix); body == nil || body[key] == nil {
								return fmt.Errorf("write-only %s was not sent to %s: %#v", key, suffix, body)
							}
						}
						return nil
					},
				),
			},
			{
				Config: config("-v2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("dadispace_function.f", "labels.team", "media-v2"),
					resource.TestCheckResourceAttr("dadispace_runner.run", "name", "build-v2"),
					func(*testingterraform.State) error {
						body := api.lastBody(http.MethodPut, "/functions/")
						if body == nil || body["expected_generation"] == nil || body["artifact_ref"] == nil {
							return fmt.Errorf("function update lacks optimistic concurrency or intent: %#v", body)
						}
						if _, leaked := body["name"]; leaked {
							return fmt.Errorf("function update sent immutable name: %#v", body)
						}
						return nil
					},
				),
			},
			{ResourceName: "dadispace_slo.s", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: fixtureImportID("dadispace_slo.s"), ImportStateVerifyIgnore: []string{"project_id", "timeouts"}},
			{ResourceName: "dadispace_runner.run", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: fixtureImportID("dadispace_runner.run"), ImportStateVerifyIgnore: []string{"project_id", "timeouts"}},
		},
		CheckDestroy: func(*testingterraform.State) error {
			api.mu.Lock()
			defer api.mu.Unlock()
			if len(api.objects) != 0 {
				return fmt.Errorf("fixture residue after destroy: %d objects", len(api.objects))
			}
			return nil
		},
	})
}

func TestComputeCreateForwardsClassAndCreationIntent(t *testing.T) {
	body, err := computeDescriptor.CreateBody(map[string]any{
		"name": "worker", "region": "eu-central-1", "catalog_revision": "c-1", "compute_class": "lightweight",
		"machine_type": "lightweight-c1-medium", "image_id": "img", "root_disk_mib": int64(20480),
		"capacity_model": "on_demand", "initial_power_state": "stopped", "security_group_ids": []string{"sg-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"compute_class", "capacity_model", "initial_power_state", "security_group_ids"} {
		if body[key] == nil {
			t.Fatalf("compute create omitted %s: %#v", key, body)
		}
	}
	update, _ := computeDescriptor.UpdateBody(map[string]any{"compute_class": "cloud", "machine_type": "cloud-m1-large"})
	if _, leaked := update["compute_class"]; leaked {
		t.Fatalf("compute class is creation-only: %#v", update)
	}
}
