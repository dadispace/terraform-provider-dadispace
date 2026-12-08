// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// providerFamilyExclusions is the only place a public Resource Framework family
// may be left without a Terraform resource. Every entry needs a reason that is
// also published in docs/guides/parity.md.
var providerFamilyExclusions = map[string]string{
	// Read-only records: observed, never declared.
	"audit":          "read-only audit log",
	"event":          "read-only event stream",
	"iam_audit":      "read-only organization audit log",
	"incident":       "runtime record opened by alert evaluation",
	"observe":        "read-only overview",
	"operation":      "asynchronous operation record",
	"release":        "deployment record produced by Applications",
	"security_event": "read-only security record",
	// Not part of the public customer API.
	"infrastructure":  "no public customer API",
	"member":          "no public customer API; manage Organization membership in the Console or with dadictl",
	"nat_gateway":     "no public customer API; managed by the network foundation",
	"network_peering": "no public customer API",
	"telemetry":       "no public customer API",
	"waf_policy":      "no public customer API",
	// Public API exists; Terraform resource deferred with an explicit owner.
	"gitops":      "deferred: Git reconciliation is an alternative declarative adapter, not a Terraform-managed object",
	"pipeline":    "deferred: pipeline definitions are versioned in Git and triggered by DevOpsSpace",
	"maintenance": "deferred: maintenance windows are operational schedules, not infrastructure",
}

type parityFamily struct {
	Family          string `json:"family"`
	CustomerVisible bool   `json:"customer_visible"`
	APIPath         string `json:"api_collection_path"`
	TerraformType   string `json:"terraform_type"`
}

func loadParityFamilies(t *testing.T) []parityFamily {
	t.Helper()
	root := contractRoot(t, "contracts/resource-framework.v1.json")
	content, err := os.ReadFile(filepath.Join(root, "contracts", "resource-framework.v1.json"))
	if err != nil {
		t.Fatalf("read Resource Framework contract: %v", err)
	}
	var contract struct {
		Resources []parityFamily `json:"resources"`
	}
	if err := json.Unmarshal(content, &contract); err != nil {
		t.Fatalf("decode Resource Framework contract: %v", err)
	}
	return contract.Resources
}

// TestEveryPublicResourceFamilyHasProviderResourceOrExclusion fails when the
// cloud publishes a customer resource family that this provider neither
// manages nor explicitly excludes.
func TestEveryPublicResourceFamilyHasProviderResourceOrExclusion(t *testing.T) {
	registered := map[string]bool{}
	for _, descriptor := range registeredResourceDescriptors() {
		registered[descriptor.TypeName] = true
	}
	seen := map[string]bool{}
	for _, family := range loadParityFamilies(t) {
		seen[family.Family] = true
		reason, excluded := providerFamilyExclusions[family.Family]
		switch {
		case family.TerraformType != "" && excluded:
			t.Errorf("family %q has dadispace_%s and a stale exclusion (%s)", family.Family, family.TerraformType, reason)
		case family.TerraformType != "" && !registered[family.TerraformType]:
			t.Errorf("family %q declares dadispace_%s, which the provider does not register", family.Family, family.TerraformType)
		case family.TerraformType == "" && !excluded:
			t.Errorf("public family %q (%s) has no provider resource and no explicit exclusion", family.Family, family.APIPath)
		}
	}
	for family := range providerFamilyExclusions {
		if !seen[family] {
			t.Errorf("exclusion %q names no Resource Framework family", family)
		}
	}
}

// TestParityGuideListsEveryFamily keeps the published parity table in step
// with the contract.
func TestParityGuideListsEveryFamily(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "docs", "guides", "parity.md"))
	if err != nil {
		t.Fatalf("read parity guide: %v", err)
	}
	guide := string(content)
	for _, family := range loadParityFamilies(t) {
		if !strings.Contains(guide, "`"+family.Family+"`") {
			t.Errorf("parity guide does not list family `%s`", family.Family)
		}
		if family.TerraformType != "" && !strings.Contains(guide, "`dadispace_"+family.TerraformType+"`") {
			t.Errorf("parity guide does not name dadispace_%s for family %s", family.TerraformType, family.Family)
		}
	}
}
