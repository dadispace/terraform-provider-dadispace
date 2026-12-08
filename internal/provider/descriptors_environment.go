// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import "net/http"

// Environment identity is Project-global. Only fields on the public Environment
// request are accepted here; region, runtime policy and billing stay elsewhere.
var environmentDescriptor = resourceDescriptor{
	TypeName: "environment", Description: "A Project-global Environment, independent of regional resource placement.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Description: "Project-unique machine slug."},
		{Name: "display_name", Kind: stringField, Optional: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "type", Kind: stringField, Optional: true,
			Description: "Semantic type: production, pre_production, development, testing, preview, sandbox, or custom. Defaults to custom."},
		{Name: "rank", Kind: intField, Optional: true},
		{Name: "required_approvals", Kind: intField, Optional: true,
			Description: "Required release-promotion approvals; not a destructive-operation policy."},
		{Name: "git_source_id", Kind: intField, Optional: true, Description: "Existing public Git source ID within this Project."},
		{Name: "labels", Kind: stringMapField, Optional: true},
		{Name: "created_at", Kind: stringField, Computed: true},
		{Name: "updated_at", Kind: stringField, Computed: true},
	},
	CreateMethod: http.MethodPost,
	CreatePath:   pathProjectResource("/environments"),
	ReadPath:     readProjectResource("/environments"),
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/environments"),
	DeletePath:   readProjectResource("/environments"),
	IDFields:     []string{"uid"},
	CreateBody:   environmentBody,
	UpdateBody:   environmentBody,
}

func environmentBody(values map[string]any) (map[string]any, error) {
	return bodyOnly(values, "name", "display_name", "description", "type", "rank",
		"required_approvals", "git_source_id", "labels")
}

var newEnvironmentDataSource = newLookupDataSource(
	"environment", "Look up a Project-global Environment by its stable UID.", environmentDescriptor,
)
