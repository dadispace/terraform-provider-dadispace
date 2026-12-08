// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// Managed AppSpace admits only a published size under the exact commercial
// profile with a signed estimate; the application schema must carry them
// (provider audit LA-02).
func TestApplicationCreateCarriesProfileSizeAndEstimate(t *testing.T) {
	names := map[string]field{}
	for _, item := range applicationDescriptor.Fields {
		names[item.Name] = item
	}
	for _, name := range []string{"profile_code", "profile_revision", "profile_digest", "size_code", "estimate_receipt", "estimate_option_code"} {
		if _, ok := names[name]; !ok {
			t.Fatalf("application schema lacks %s", name)
		}
	}
	if !names["estimate_receipt"].WriteOnly || !names["estimate_receipt"].Sensitive || !names["estimate_option_code"].WriteOnly {
		t.Fatal("estimate consent must be write-only and the receipt sensitive")
	}
	body, err := applicationDescriptor.CreateBody(map[string]any{
		"name": "web", "display_name": "Web", "region": "eu-central-1", "source_type": "image", "image": "registry.example/web", "tag": "1",
		"profile_code": "payg-general", "profile_revision": int64(2), "profile_digest": "d1ee", "size_code": "shared-nano",
		"estimate_receipt": "receipt", "estimate_option_code": "payg",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"profile_code", "profile_revision", "profile_digest", "size_code", "estimate_receipt", "estimate_option_code"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("create body lacks %s: %#v", key, body)
		}
	}
	update, err := applicationDescriptor.UpdateBody(map[string]any{"name": "web", "size_code": "standard-1", "estimate_receipt": "receipt"})
	if err != nil || update["size_code"] != "standard-1" || update["estimate_receipt"] != nil {
		t.Fatalf("update body %#v err=%v", update, err)
	}
}

func TestEstimateReceiptRedactedForApplications(t *testing.T) {
	diagnostics := diag.Diagnostics{}
	diagnostics.AddError("create failed", "rejected receipt secret-receipt-value")
	redactDatabaseConsentDiagnostics(applicationDescriptor, map[string]any{"estimate_receipt": "secret-receipt-value"}, &diagnostics)
	if detail := diagnostics[0].Detail(); detail != "rejected receipt [redacted]" {
		t.Fatalf("receipt leaked: %q", detail)
	}
}
