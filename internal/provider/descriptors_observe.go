// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"net/http"
)

var observeDashboardDescriptor = resourceDescriptor{
	TypeName:      "observe_dashboard",
	Description:   "A versioned, Project-scoped ObserveSpace dashboard with bounded panels and variables.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "folder_uid", Kind: stringField, Optional: true, Description: "Stable UID of an existing ObserveSpace dashboard folder."},
		{Name: "region", Kind: stringField, Required: true},
		{Name: "time_range", Kind: stringField, Required: true, Description: "Bounded dashboard window such as 1h or 24h."},
		{Name: "refresh", Kind: stringField, Required: true, Description: "Dashboard refresh interval such as 30s."},
		{Name: "panels", Kind: objectListField, Required: true, Nested: []field{
			{Name: "uid", Kind: stringField, Required: true},
			{Name: "title", Kind: stringField, Required: true},
			{Name: "description", Kind: stringField, Optional: true},
			{Name: "visual", Kind: stringField, Required: true},
			{Name: "signal", Kind: stringField, Required: true},
			{Name: "scope", Kind: stringField, Optional: true},
			{Name: "resource_uid", Kind: stringField, Optional: true},
			{Name: "unit", Kind: stringField, Optional: true},
			{Name: "position", Kind: objectField, Required: true, Nested: []field{
				{Name: "x", Kind: intField, Required: true},
				{Name: "y", Kind: intField, Required: true},
				{Name: "w", Kind: intField, Required: true},
				{Name: "h", Kind: intField, Required: true},
			}},
			{Name: "options", Kind: stringMapField, Optional: true},
		}},
		{Name: "variables", Kind: objectListField, Optional: true, Nested: []field{
			{Name: "name", Kind: stringField, Required: true},
			{Name: "label", Kind: stringField, Required: true},
			{Name: "kind", Kind: stringField, Required: true},
			{Name: "options", Kind: stringListField, Optional: true},
			{Name: "default", Kind: stringField, Optional: true},
		}},
		{Name: "version", Kind: intField, Computed: true, Description: "Authoritative dashboard version used for optimistic concurrency and drift detection."},
	},
	CreatePath: func(project string, _ map[string]any) string {
		return pathProjectResource("/observe/dashboard-library")(project, nil)
	},
	ReadPath:     readProjectResource("/observe/dashboard-library"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/observe/dashboard-library"),
	DeletePath:   readProjectResource("/observe/dashboard-library"),
	IDFields:     []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "description", "folder_uid", "region", "time_range", "refresh", "panels", "variables")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, err := bodyOnly(values, "name", "description", "folder_uid", "region", "time_range", "refresh", "panels", "variables")
		if err != nil {
			return nil, err
		}
		version, ok := values["version"]
		if !ok || version == nil {
			return nil, errors.New("observe dashboard refresh did not return the authoritative version")
		}
		body["expected_version"] = version
		return body, nil
	},
}
