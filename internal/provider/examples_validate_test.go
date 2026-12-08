// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestExamplesPassTerraformValidate runs scripts/validate-examples.sh so every
// published example is checked against the real provider schema. It needs a
// terraform binary; set DADISPACE_REQUIRE_TERRAFORM_VALIDATE=1 to make its
// absence a failure instead of a skip.
func TestExamplesPassTerraformValidate(t *testing.T) {
	if testing.Short() {
		t.Skip("terraform validate is not a short test")
	}
	terraform := os.Getenv("TERRAFORM")
	if terraform == "" {
		terraform = "terraform"
	}
	if _, err := exec.LookPath(terraform); err != nil {
		if os.Getenv("DADISPACE_REQUIRE_TERRAFORM_VALIDATE") == "1" {
			t.Fatalf("terraform binary required: %v", err)
		}
		t.Skip("terraform not installed; examples are validated by scripts/validate-examples.sh in CI")
	}
	args := []string{}
	if root, ok := optionalContractRoot("docs/customer/examples/terraform/main.tf"); ok {
		args = append(args, filepath.Join(root, "docs", "customer", "examples", "terraform"))
	}
	command := exec.Command(filepath.Join("scripts", "validate-examples.sh"), args...)
	command.Dir = filepath.Join("..", "..")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("terraform validate failed: %v\n%s", err, output)
	}
}
