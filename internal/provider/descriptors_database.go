// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

var databaseDescriptor = resourceDescriptor{
	TypeName: "managed_database", Description: "A regional managed DataSpace database.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle(append([]field{
		projectField(),
		{Name: "estimate_receipt", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true,
			Description: "Fresh caller-approved estimate receipt. Required for creation only; config-only and never retained in state."},
		{Name: "estimate_option_code", Kind: stringField, Optional: true, WriteOnly: true,
			Description: "Commercial option from the approved estimate. Required for creation only; config-only."},
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "engine", Kind: stringField, Required: true, Replace: true},
		{Name: "version", Kind: stringField, Required: true, Replace: true},
		{Name: "class", Kind: stringField, Required: true, Replace: true},
		{Name: "instances", Kind: intField, Required: true, Replace: true},
		{Name: "storage_gib", Kind: intField, Required: true, Replace: true},
	}, workloadGovernanceFields()...)),
	CreatePath: pathProjectResource("/data/databases"),
	ReadPath:   readProjectResource("/data/databases"),
	DeletePath: readProjectResource("/data/databases"),
	IDFields:   []string{"uid"},
	CreateBody: databaseCreateBody,
	ReadTransform: func(data map[string]any) map[string]any {
		if raw, ok := data["storage_bytes"]; ok {
			bytes := asInt64(raw)
			if bytes > 0 {
				data["storage_gib"] = (bytes + (1 << 30) - 1) / (1 << 30)
			}
		}
		return data
	},
	AdditionalCreate: reconcileWorkloadGovernance("/data/databases"),
	AdditionalUpdate: reconcileWorkloadGovernance("/data/databases"),
}

func databaseCreateBody(values map[string]any) (map[string]any, error) {
	receipt, option := asString(values["estimate_receipt"]), asString(values["estimate_option_code"])
	if strings.TrimSpace(receipt) == "" || strings.TrimSpace(option) == "" {
		return nil, errors.New("managed database creation requires estimate_receipt and estimate_option_code from a fresh, explicitly approved public estimate")
	}
	if len(receipt) > 65536 || len(option) > 127 {
		return nil, errors.New("database estimate consent exceeds the public API input limits")
	}
	return bodyOnly(values, "name", "display_name", "region", "catalog_revision", "engine", "version",
		"class", "instances", "storage_gib", "labels", "deletion_protection", "estimate_receipt", "estimate_option_code")
}

// A server or intermediary may echo request text in an error. Do not let an
// opaque signed receipt escape through Terraform diagnostics, including errors
// from the operation or governance follow-up paths.
func redactDatabaseConsentDiagnostics(descriptor resourceDescriptor, values map[string]any, diagnostics *diag.Diagnostics) {
	// Any resource that accepts an estimate receipt (databases, applications)
	// redacts it the same way.
	receipt := asString(values["estimate_receipt"])
	if receipt == "" {
		return
	}
	for i, original := range *diagnostics {
		summary := strings.ReplaceAll(original.Summary(), receipt, "[redacted]")
		detail := strings.ReplaceAll(original.Detail(), receipt, "[redacted]")
		if summary == original.Summary() && detail == original.Detail() {
			continue
		}
		var replacement diag.Diagnostic
		if original.Severity() == diag.SeverityWarning {
			replacement = diag.NewWarningDiagnostic(summary, detail)
		} else {
			replacement = diag.NewErrorDiagnostic(summary, detail)
		}
		if attribute, ok := original.(diag.DiagnosticWithPath); ok {
			replacement = diag.WithPath(attribute.Path(), replacement)
		}
		(*diagnostics)[i] = replacement
	}
}
