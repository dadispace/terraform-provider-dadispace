// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"net/http"
)

// Delivery-family descriptors: FunctionSpace functions, imported TLS
// certificates, Git repositories, private registry credentials and
// self-hosted runners. Each maps one public API collection one-to-one; the
// provider adds no policy of its own.

var functionDescriptor = resourceDescriptor{
	TypeName:      "function",
	Description:   "A FunctionSpace function deployed from an immutable artifact with a catalog-published runtime and resource class.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Computed: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "catalog_revision", Kind: stringField, Required: true, Description: "Revision from `data.dadispace_function_catalog`."},
		{Name: "runtime", Kind: stringField, Required: true, Description: "Runtime code published by the function catalog."},
		{Name: "resource_class", Kind: stringField, Required: true, Description: "Function class code published by the function catalog."},
		{Name: "artifact_ref", Kind: stringField, Required: true, Description: "Immutable function artifact reference, for example a registry image digest or function source revision."},
		{Name: "entrypoint", Kind: stringListField, Optional: true, Computed: true},
		{Name: "environment", Kind: stringMapField, Optional: true, Computed: true, Description: "Non-secret environment variables."},
		{Name: "secret_refs", Kind: stringMapField, Optional: true, Computed: true, Description: "Environment variable name to SecuritySpace secret name. Values are never read back."},
		{Name: "service_account_id", Kind: stringField, Optional: true, Computed: true},
		{Name: "timeout_milliseconds", Kind: intField, Optional: true, Computed: true},
		{Name: "concurrency", Kind: intField, Optional: true, Computed: true},
		{Name: "min_instances", Kind: intField, Optional: true, Computed: true},
		{Name: "max_instances", Kind: intField, Optional: true, Computed: true},
		{Name: "triggers", Kind: objectListField, Optional: true, Computed: true, Nested: []field{
			{Name: "name", Kind: stringField, Required: true},
			{Name: "kind", Kind: stringField, Required: true, Description: "`http`, `schedule`, or `cloud_event`."},
			{Name: "enabled", Kind: boolField, Optional: true},
			{Name: "schedule", Kind: stringField, Optional: true},
			{Name: "time_zone", Kind: stringField, Optional: true},
			{Name: "event_source", Kind: stringField, Optional: true},
			{Name: "event_type", Kind: stringField, Optional: true},
			{Name: "filters", Kind: stringMapField, Optional: true},
		}},
		{Name: "labels", Kind: stringMapField, Optional: true, Computed: true, Description: "Customer labels used for ownership, automation, policy, cost allocation, and search."},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Computed: true, Description: "Prevent deletion until explicitly disabled."},
		{Name: "url", Kind: stringField, Computed: true, Description: "Invocation URL when an HTTP trigger is enabled."},
		{Name: "active_revision", Kind: intField, Computed: true},
		{Name: "cpu_millicores", Kind: intField, Computed: true},
		{Name: "memory_mib", Kind: intField, Computed: true},
	}),
	CreatePath:   pathProjectResource("/functions"),
	ReadPath:     readProjectResource("/functions"),
	ListPath:     func(project string) string { return pathProjectResource("/functions")(project, nil) },
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/functions"),
	DeletePath:   readProjectResource("/functions"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, functionMutableFields(true)...)
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, functionMutableFields(false)...)
		if generation, ok := values["desired_generation"]; ok {
			body["expected_generation"] = generation
		}
		return body, nil
	},
	AdditionalUpdate: reconcileWorkloadGovernance("/functions"),
}

func functionMutableFields(create bool) []string {
	names := []string{"catalog_revision", "runtime", "resource_class", "artifact_ref", "entrypoint", "environment",
		"secret_refs", "service_account_id", "timeout_milliseconds", "concurrency", "min_instances", "max_instances",
		"triggers", "labels"}
	if create {
		names = append(names, "name", "display_name", "region", "deletion_protection")
	}
	return names
}

var certificateDescriptor = resourceDescriptor{
	TypeName:      "certificate",
	Description:   "A customer-supplied TLS certificate and private key for custom domains and load balancer listeners. The private key is write-only and never stored in state.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true, Computed: true, Replace: true},
		{Name: "cert_pem", Kind: stringField, Required: true, Description: "PEM certificate chain (leaf first)."},
		{Name: "key_pem", Kind: stringField, Required: true, Sensitive: true, WriteOnly: true, Description: "PEM private key. Config-only; supply it on every apply from a secret source."},
		{Name: "common_name", Kind: stringField, Computed: true},
		{Name: "dns_names", Kind: stringListField, Computed: true},
		{Name: "issuer", Kind: stringField, Computed: true},
		{Name: "not_before", Kind: stringField, Computed: true},
		{Name: "not_after", Kind: stringField, Computed: true},
		{Name: "source", Kind: stringField, Computed: true},
		{Name: "status", Kind: stringField, Computed: true},
	},
	CreatePath:   pathProjectResource("/network/certificates"),
	ReadPath:     readProjectResource("/network/certificates"),
	ListPath:     func(project string) string { return pathProjectResource("/network/certificates")(project, nil) },
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/certificates"),
	DeletePath:   readProjectResource("/network/certificates"),
	IDFields:     []string{"uid", "id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "cert_pem", "key_pem")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "cert_pem", "key_pem")
	},
}

var gitRepositoryDescriptor = resourceDescriptor{
	TypeName:      "git_repository",
	Description:   "A DevOpsSpace Git repository connection used by Application builds from Git and pipelines. Credentials are write-only.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true, Computed: true, Replace: true},
		{Name: "url", Kind: stringField, Required: true, Description: "HTTPS or SSH clone URL."},
		{Name: "auth_type", Kind: stringField, Optional: true, Computed: true, Description: "`public`, `token`, or `ssh`."},
		{Name: "username", Kind: stringField, Optional: true, Computed: true},
		{Name: "secret", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true, Description: "Access token or SSH private key. Config-only."},
		{Name: "has_secret", Kind: boolField, Computed: true},
	},
	CreatePath:   pathProjectResource("/git-repositories"),
	ReadPath:     readProjectResource("/git-repositories"),
	ListPath:     func(project string) string { return pathProjectResource("/git-repositories")(project, nil) },
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/git-repositories"),
	DeletePath:   readProjectResource("/git-repositories"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "url", "auth_type", "username", "secret")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "url", "auth_type", "username", "secret")
	},
}

var registryCredentialDescriptor = resourceDescriptor{
	TypeName:      "registry_credential",
	Description:   "Pull credentials for an external container registry, referenced by Applications and runners. The secret is write-only.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "server", Kind: stringField, Optional: true, Computed: true, Description: "Registry host, for example `ghcr.io`."},
		{Name: "username", Kind: stringField, Optional: true, Computed: true},
		{Name: "secret", Kind: stringField, Required: true, Sensitive: true, WriteOnly: true, Description: "Registry password or token. Config-only."},
	},
	CreatePath:   pathProjectResource("/registry-credentials"),
	ReadPath:     readProjectResource("/registry-credentials"),
	ListPath:     func(project string) string { return pathProjectResource("/registry-credentials")(project, nil) },
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/registry-credentials"),
	DeletePath:   readProjectResource("/registry-credentials"),
	IDFields:     []string{"uid", "id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "server", "username", "secret")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "server", "username", "secret")
	},
}

var runnerDescriptor = resourceDescriptor{
	TypeName:      "runner",
	Description:   "A Project-scoped self-hosted DevOpsSpace runner registration. Obtain the one-time enrollment token with `dadictl runner token`; it is never stored in state.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true, Computed: true},
		{Name: "labels", Kind: stringListField, Optional: true, Computed: true, Description: "Job routing labels."},
		{Name: "concurrency", Kind: intField, Optional: true, Computed: true},
		{Name: "scope", Kind: stringField, Computed: true},
		{Name: "execution_class", Kind: stringField, Computed: true},
		{Name: "status", Kind: stringField, Computed: true},
		{Name: "connected", Kind: boolField, Computed: true},
	},
	CreatePath:   pathProjectResource("/runners"),
	ReadPath:     readProjectResource("/runners"),
	ListPath:     func(project string) string { return pathProjectResource("/runners")(project, nil) },
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/runners"),
	DeletePath:   readProjectResource("/runners"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "labels", "concurrency")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "labels", "concurrency")
	},
}
