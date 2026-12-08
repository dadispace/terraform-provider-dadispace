// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

type resourceFrameworkContract struct {
	APIVersion string `json:"api_version"`
	Resources  []struct {
		Family        string `json:"family"`
		TerraformType string `json:"terraform_type"`
	} `json:"resources"`
}

func TestRegisteredResourcesMatchResourceFrameworkContract(t *testing.T) {
	contractPath := filepath.Join(contractRoot(t, "contracts/resource-framework.v1.json"), "contracts", "resource-framework.v1.json")
	content, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read Resource Framework contract: %v", err)
	}
	var contract resourceFrameworkContract
	if err := json.Unmarshal(content, &contract); err != nil {
		t.Fatalf("decode Resource Framework contract: %v", err)
	}
	if contract.APIVersion != "cloud.dadispace.com/resource-framework/v1" {
		t.Fatalf("unsupported Resource Framework contract %q", contract.APIVersion)
	}

	expected := make([]string, 0)
	for _, item := range contract.Resources {
		if item.TerraformType != "" {
			expected = append(expected, item.TerraformType)
		}
	}
	actual := make([]string, 0)
	seen := map[string]bool{}
	for _, descriptor := range registeredResourceDescriptors() {
		if descriptor.TypeName == "project_space" {
			// Space admission is a control-plane switch, not a cloud resource
			// family. It intentionally remains outside the Resource Framework.
			continue
		}
		if seen[descriptor.TypeName] {
			t.Fatalf("Terraform resource %q is registered more than once", descriptor.TypeName)
		}
		seen[descriptor.TypeName] = true
		actual = append(actual, descriptor.TypeName)
	}
	sort.Strings(expected)
	sort.Strings(actual)
	if len(expected) != len(actual) {
		t.Fatalf("Terraform resources drifted from Resource Framework: expected %v, got %v", expected, actual)
	}
	for index := range expected {
		if expected[index] != actual[index] {
			t.Fatalf("Terraform resources drifted from Resource Framework: expected %v, got %v", expected, actual)
		}
	}
}
