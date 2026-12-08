// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/dadispace/terraform-provider-dadispace/internal/cloudv1"
	"gopkg.in/yaml.v3"
)

func projectField() field {
	return field{Name: "project_id", Description: "Project ID or UID. Defaults to the provider's `default_project`.", Kind: stringField, Optional: true, Replace: true}
}
func computedLifecycleFields() []field {
	return []field{
		{Name: "status", Kind: stringField, Computed: true, Description: "Current managed lifecycle status."},
		{Name: "failure_code", Kind: stringField, Computed: true},
		{Name: "failure_message", Kind: stringField, Computed: true},
		{Name: "desired_generation", Kind: intField, Computed: true},
		{Name: "observed_generation", Kind: intField, Computed: true},
	}
}
func withLifecycle(fields []field) []field { return append(fields, computedLifecycleFields()...) }

func workloadGovernanceFields() []field {
	return []field{
		{Name: "catalog_revision", Kind: stringField, Required: true, Description: "Immutable revision returned by the authoritative regional provisioning catalog."},
		{Name: "labels", Kind: stringMapField, Optional: true, Description: "Customer labels used for ownership, automation, policy, cost allocation, and search."},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Description: "Prevent deletion until explicitly disabled."},
	}
}

func workloadMetadataFields() []field {
	return []field{
		{Name: "labels", Kind: stringMapField, Optional: true, Description: "Customer labels used for ownership, automation, policy, cost allocation, and search."},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Description: "Prevent deletion until explicitly disabled."},
	}
}

func reconcileWorkloadGovernance(resourcePath string) func(context.Context, *configuredClient, string, string, map[string]any, string) error {
	return func(ctx context.Context, api *configuredClient, project, id string, values map[string]any, key string) error {
		base := client.ProjectPath(project) + resourcePath + "/" + client.Escape(id)
		if labels, ok := values["labels"]; ok {
			if err := api.Do(ctx, http.MethodPut, base+"/resource-labels", map[string]any{"labels": labels}, key+"-labels", nil); err != nil {
				return fmt.Errorf("replace labels: %w", err)
			}
		}
		if protected, ok := values["deletion_protection"]; ok {
			if err := api.Do(ctx, http.MethodPut, base+"/protection", map[string]any{"deletion_protection": protected}, key+"-protection", nil); err != nil {
				return fmt.Errorf("update deletion protection: %w", err)
			}
		}
		return nil
	}
}

// estimateConsentFields carries a caller-approved price estimate (for example
// from the dadispace_estimate ephemeral resource) into a priced mutation. The
// receipt is write-only: it never enters state and is redacted from
// diagnostics.
func estimateConsentFields() []field {
	return []field{
		{Name: "estimate_receipt", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true,
			Description: "Fresh caller-approved estimate receipt, for example `ephemeral.dadispace_estimate.<name>.receipt`. Required by managed-cloud admission for priced creates and capacity changes; config-only and never retained in state."},
		{Name: "estimate_option_code", Kind: stringField, Optional: true, WriteOnly: true,
			Description: "Commercial option from the approved estimate (`selected_option_code`). Config-only."},
	}
}

var estimateConsentKeys = []string{"estimate_receipt", "estimate_option_code"}

func withEstimateConsent(body map[string]any, values map[string]any) map[string]any {
	for _, key := range estimateConsentKeys {
		if value, ok := values[key]; ok {
			body[key] = value
		}
	}
	return body
}

func bodyOnly(values map[string]any, names ...string) (map[string]any, error) {
	body := make(map[string]any, len(names))
	for _, name := range names {
		if value, ok := values[name]; ok {
			body[name] = value
		}
	}
	return body, nil
}

func pathProjectResource(family string) func(string, map[string]any) string {
	return func(project string, _ map[string]any) string {
		return client.ProjectPath(project) + family
	}
}
func readProjectResource(family string) func(string, string) string {
	return func(project, id string) string {
		return client.ProjectPath(project) + family + "/" + client.Escape(id)
	}
}
func updateProjectResource(family string) func(string, string, map[string]any) string {
	return func(project, id string, _ map[string]any) string {
		return client.ProjectPath(project) + family + "/" + client.Escape(id)
	}
}

var projectDescriptor = resourceDescriptor{
	TypeName: "project", Description: "A customer-owned DadiSpace Project and isolation boundary.",
	OrganizationScoped: true,
	Fields: []field{
		{Name: "organization_id", Kind: stringField, Optional: true, Replace: true, Description: "Owning Organization ID or UID. Defaults to the provider's `default_organization`."},
		{Name: "name", Kind: stringField, Required: true, Description: "Unique lowercase Project handle."},
		{Name: "display_name", Kind: stringField, Required: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "create_default_network", Kind: boolField, Optional: true, Replace: true, Description: "Prepare the recommended private and internet-routed Project subnets. Defaults to true; set false to create only the global Project."},
		{Name: "initial_network_region", Kind: stringField, Optional: true, Description: "Create-time region for the first network foundation. Project identity remains global."},
		{Name: "default_region", Kind: stringField, Optional: true, Description: "Deprecated compatibility alias for initial_network_region."},
		{Name: "lifecycle_state", Kind: stringField, Computed: true},
		{Name: "role", Kind: stringField, Computed: true},
		{Name: "created_at", Kind: stringField, Computed: true},
		{Name: "updated_at", Kind: stringField, Computed: true},
	},
	CreateMethod: http.MethodPost,
	CreatePath:   func(organization string, _ map[string]any) string { return projectBootstrapPath(organization) },
	ReadPath:     func(organization, id string) string { return projectManifestPath(organization, id) },
	UpdateMethod: http.MethodPost,
	UpdatePath:   func(organization, _ string, _ map[string]any) string { return projectBootstrapPath(organization) },
	IDFields:     []string{"uid", "id"},
	ValidateConfig: func(values map[string]any) error {
		region, err := initialNetworkRegion(values)
		if err != nil {
			return err
		}
		enabled := projectDefaultNetworkEnabled(values)
		if enabled && region == "" {
			return errors.New("initial_network_region is required when create_default_network is enabled")
		}
		if !enabled && region != "" {
			return errors.New("initial_network_region requires create_default_network=true")
		}
		return cloudv1.ValidateProject(cloudv1.ProjectIntent{Name: asString(values["name"]), DisplayName: asString(values["display_name"]), Description: asString(values["description"])})
	},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return projectBootstrapBody(values, false), nil
	},
	PrepareCreate: func(ctx context.Context, api *configuredClient, body map[string]any) (map[string]any, error) {
		return planProjectBootstrap(ctx, api, body)
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return projectBootstrapBody(values, false), nil
	},
	PrepareUpdate: func(ctx context.Context, api *configuredClient, organization, id string, body map[string]any) (map[string]any, error) {
		if err := bindProjectManifestUID(body, id); err != nil {
			return nil, err
		}
		body["_organization_id"] = organization
		return planProjectBootstrap(ctx, api, body)
	},
	ResponseTransform: projectBootstrapResult,
	ReadTransform:     projectManifestState,
	DeleteStateHook: func(ctx context.Context, api *configuredClient, organization, id string, values map[string]any, key string) error {
		values["id"] = id
		body := projectBootstrapBody(values, true)
		body["_organization_id"] = organization
		planned, err := planProjectBootstrap(ctx, api, body)
		if err != nil {
			return err
		}
		return api.Do(ctx, http.MethodPost, projectBootstrapPath(organization), planned, key, nil)
	},
}

type projectBootstrapManifest struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name string `yaml:"name"`
		UID  string `yaml:"uid,omitempty"`
	} `yaml:"metadata"`
	Spec struct {
		DisplayName    string `yaml:"displayName"`
		Description    string `yaml:"description,omitempty"`
		DefaultNetwork struct {
			Enabled bool   `yaml:"enabled"`
			Region  string `yaml:"region,omitempty"`
		} `yaml:"defaultNetwork,omitempty"`
	} `yaml:"spec"`
}

func projectBootstrapPath(organization string) string {
	return "/organizations/" + client.Escape(organization) + "/projects/apply"
}

func projectManifestPath(organization, project string) string {
	return "/organizations/" + client.Escape(organization) + "/projects/" + client.Escape(project) + "/manifest"
}

func projectManifest(values map[string]any) (string, error) {
	var document projectBootstrapManifest
	document.APIVersion, document.Kind = cloudv1.APIVersion, "Project"
	document.Metadata.Name = asString(values["name"])
	document.Metadata.UID = asString(values["id"])
	document.Spec.DisplayName = asString(values["display_name"])
	document.Spec.Description = asString(values["description"])
	document.Spec.DefaultNetwork.Enabled = projectDefaultNetworkEnabled(values)
	region, err := initialNetworkRegion(values)
	if err != nil {
		return "", err
	}
	document.Spec.DefaultNetwork.Region = region
	if !document.Spec.DefaultNetwork.Enabled && region != "" {
		return "", errors.New("initial_network_region requires create_default_network=true")
	}
	if document.Spec.DefaultNetwork.Enabled && region == "" {
		return "", errors.New("initial_network_region is required when create_default_network is enabled")
	}
	raw, err := yaml.Marshal(document)
	return string(raw), err
}

func projectDefaultNetworkEnabled(values map[string]any) bool {
	value, exists := values["create_default_network"]
	if !exists || value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" || fmt.Sprint(value) == "<nil>" {
		// Bootstrap intent is create-only. A new resource defaults on; an
		// imported/refreshed resource identified by id must not reconstruct a
		// historical foundation action from provider output.
		return strings.TrimSpace(asString(values["id"])) == ""
	}
	return asBool(value)
}

func initialNetworkRegion(values map[string]any) (string, error) {
	initial := strings.TrimSpace(asString(values["initial_network_region"]))
	legacy := strings.TrimSpace(asString(values["default_region"]))
	if initial != "" && legacy != "" && initial != legacy {
		return "", errors.New("conflicting initial_network_region and default_region")
	}
	if initial != "" {
		return initial, nil
	}
	return legacy, nil
}

func bindProjectManifestUID(body map[string]any, uid string) error {
	var document projectBootstrapManifest
	if err := yaml.Unmarshal([]byte(asString(body["manifest"])), &document); err != nil {
		return fmt.Errorf("decode canonical Project manifest: %w", err)
	}
	document.Metadata.UID = uid
	raw, err := yaml.Marshal(document)
	if err != nil {
		return fmt.Errorf("encode canonical Project manifest: %w", err)
	}
	body["manifest"] = string(raw)
	return nil
}

func projectBootstrapBody(values map[string]any, deleting bool) map[string]any {
	manifest, _ := projectManifest(values)
	return map[string]any{"manifest": manifest, "dry_run": false, "delete": deleting, "_organization_id": asString(values["organization_id"])}
}

func projectPlanKey(manifest any) string {
	digest := sha256.Sum256([]byte(asString(manifest)))
	return "tf-project-plan-" + hex.EncodeToString(digest[:16])
}

func planProjectBootstrap(ctx context.Context, api *configuredClient, body map[string]any) (map[string]any, error) {
	organization := asString(body["_organization_id"])
	delete(body, "_organization_id")
	planned := map[string]any{"manifest": body["manifest"], "dry_run": true, "delete": body["delete"]}
	var plan map[string]any
	// The API validates Idempotency-Key on every request to this endpoint and
	// ignores it for dry runs; a manifest-derived key keeps the plan replay-safe.
	if err := api.Do(ctx, http.MethodPost, projectBootstrapPath(organization), planned, projectPlanKey(body["manifest"]), &plan); err != nil {
		return nil, fmt.Errorf("plan canonical Project manifest: %w", err)
	}
	return body, nil
}

func projectBootstrapResult(data map[string]any) map[string]any {
	if project, ok := data["project"].(map[string]any); ok {
		return project
	}
	return data
}

func projectManifestState(data map[string]any) map[string]any {
	raw := asString(data["yaml"])
	var document projectBootstrapManifest
	if yaml.Unmarshal([]byte(raw), &document) != nil {
		return data
	}
	return map[string]any{
		"uid": document.Metadata.UID, "name": document.Metadata.Name,
		"display_name": document.Spec.DisplayName, "description": document.Spec.Description,
	}
}

var projectSpaceDescriptor = resourceDescriptor{
	TypeName: "project_space", Description: "Enable or disable a DadiSpace Space for a Project.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "space", APIName: "code", Kind: stringField, Required: true, Replace: true, Description: "Stable Space code such as `computespace` or `networkspace`."},
		{Name: "enabled", Kind: boolField, Required: true},
		{Name: "name", Kind: stringField, Computed: true},
	},
	CreateMethod: http.MethodPut,
	CreatePath: func(project string, values map[string]any) string {
		return client.ProjectPath(project) + "/spaces/" + client.Escape(asString(values["code"]))
	},
	ListPath:     func(project string) string { return client.ProjectPath(project) + "/spaces" },
	UpdateMethod: http.MethodPut,
	UpdatePath: func(project, _ string, values map[string]any) string {
		return client.ProjectPath(project) + "/spaces/" + client.Escape(asString(values["code"]))
	},
	IDFields:   []string{"code"},
	CreateBody: func(values map[string]any) (map[string]any, error) { return bodyOnly(values, "enabled") },
	UpdateBody: func(values map[string]any) (map[string]any, error) { return bodyOnly(values, "enabled") },
	DeleteHook: func(ctx context.Context, api *configuredClient, project, id string) error {
		resourcePath := client.ProjectPath(project) + "/spaces/" + client.Escape(id)
		return api.Do(ctx, http.MethodPut, resourcePath, map[string]any{"enabled": false}, "", nil)
	},
}

var computeDescriptor = resourceDescriptor{
	TypeName: "compute_instance", Description: "A provider-neutral ComputeSpace virtual machine.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle(append([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "profile_code", Kind: stringField, Optional: true, Description: "Deprecated and ignored: ComputeSpace sizing comes from `machine_type`. Kept only so existing configurations still plan."},
		{Name: "profile_revision", Kind: intField, Optional: true, Description: "Deprecated and ignored: ComputeSpace sizing comes from `machine_type`. Kept only so existing configurations still plan."},
		{Name: "profile_digest", Kind: stringField, Optional: true, Description: "Deprecated and ignored: ComputeSpace sizing comes from `machine_type`. Kept only so existing configurations still plan."},
		{Name: "zone", Kind: stringField, Optional: true, Replace: true},
		{Name: "compute_class", Kind: stringField, Optional: true, Computed: true, Replace: true, Description: "`cloud` (full virtual machine, broad OS support) or `lightweight` (lower-cost signed Linux images). Must match the class of `machine_type` and `image_id` in `data.dadispace_compute_catalog`. Defaults to `cloud`."},
		{Name: "machine_type", Kind: stringField, Required: true, Description: "Catalog machine type code such as `cloud-c1-medium` or `lightweight-m1-large` (displayed as `c1.medium`, `m1.large`). Families: `c1` compute optimized, `m1` general purpose, `r1` memory optimized."},
		{Name: "image_id", Kind: stringField, Required: true, Replace: true},
		{Name: "capacity_model", Kind: stringField, Optional: true, Computed: true, Replace: true, Description: "`on_demand` (default) or `reserved`."},
		{Name: "commercial_reservation_id", Kind: stringField, Optional: true, Replace: true, Description: "Reservation used when `capacity_model` is `reserved`."},
		{Name: "initial_power_state", Kind: stringField, Optional: true, Replace: true, Description: "`running` (default) or `stopped` at creation."},
		{Name: "security_group_ids", Kind: stringSetField, Optional: true, Replace: true, Description: "Security groups attached at creation."},
		{Name: "private_hostname", Kind: stringField, Computed: true},
		{Name: "public_hostname", Kind: stringField, Computed: true},
		{Name: "volume_ids", Kind: stringSetField, Optional: true, Computed: true, Replace: true, Description: "Independent network volumes attached before first start. Changing this set replaces the Compute; existing volume data is retained."},
		{Name: "ssh_key_id", Kind: stringField, Optional: true, Replace: true},
		{Name: "vpc_id", Kind: stringField, Optional: true, Replace: true},
		{Name: "subnet_id", Kind: stringField, Optional: true, Replace: true},
		{Name: "root_disk_mib", Kind: intField, Required: true, Replace: true},
		{Name: "public_ipv4", APIName: "public_ipv4_requested", Kind: boolField, Optional: true, Replace: true},
		{Name: "user_data", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true, Replace: true},
		{Name: "private_ipv4", Kind: stringField, Computed: true},
		{Name: "public_address", APIName: "public_ipv4", Kind: stringField, Computed: true},
	}, append(estimateConsentFields(), workloadGovernanceFields()...)...)),
	CreatePath: pathProjectResource("/compute/instances"),
	ReadPath:   readProjectResource("/compute/instances"),
	UpdatePath: func(project, id string, _ map[string]any) string {
		return client.ProjectPath(project) + "/compute/instances/" + client.Escape(id) + "/capacity"
	},
	DeletePath: readProjectResource("/compute/instances"),
	IDFields:   []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "region", "catalog_revision", "zone", "compute_class", "machine_type", "image_id", "capacity_model", "commercial_reservation_id", "initial_power_state", "security_group_ids", "ssh_key_id", "vpc_id", "subnet_id", "root_disk_mib", "user_data", "labels")
		if ids := asStrings(values["volume_ids"]); len(ids) > 0 {
			body["volume_ids"], body["_volume_project"] = ids, values["project_id"]
		}
		if value, ok := values["public_ipv4_requested"]; ok {
			body["public_ipv4"] = value
		}
		return withEstimateConsent(body, values), nil
	},
	PrepareCreate:     prepareComputeVolumes,
	ReadAugment:       readComputeVolumes,
	LookupReadAugment: readComputeVolumes,
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "machine_type")
		return withEstimateConsent(body, values), nil
	},
	AdditionalCreate: reconcileWorkloadGovernance("/compute/instances"),
	AdditionalUpdate: reconcileWorkloadGovernance("/compute/instances"),
}

var kubernetesDescriptor = resourceDescriptor{
	TypeName: "kubernetes_cluster", Description: "A managed ContainerSpace Kubernetes cluster.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle(append([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "version", Kind: stringField, Required: true},
		{Name: "node_pools", Kind: objectListField, Required: true, Description: "Managed worker pools for the cluster.", Nested: []field{
			{Name: "name", Kind: stringField, Required: true},
			{Name: "machine_type", Kind: stringField, Required: true},
			{Name: "desired_nodes", Kind: intField, Required: true},
			{Name: "min_nodes", Kind: intField, Required: true},
			{Name: "max_nodes", Kind: intField, Required: true},
			{Name: "zones", Kind: stringListField, Optional: true},
		}},
		{Name: "endpoint", Kind: stringField, Computed: true},
	}, append(estimateConsentFields(), workloadGovernanceFields()...)...)),
	CreatePath: pathProjectResource("/kubernetes/clusters"),
	ReadPath:   readProjectResource("/kubernetes/clusters"),
	UpdatePath: updateProjectResource("/kubernetes/clusters"),
	DeletePath: readProjectResource("/kubernetes/clusters"),
	IDFields:   []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "region", "catalog_revision", "version", "node_pools", "labels")
		return withEstimateConsent(body, values), nil
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "catalog_revision", "version", "node_pools")
		return withEstimateConsent(body, values), nil
	},
	AdditionalCreate: reconcileWorkloadGovernance("/kubernetes/clusters"),
	AdditionalUpdate: reconcileWorkloadGovernance("/kubernetes/clusters"),
}

var volumeDescriptor = resourceDescriptor{
	TypeName: "block_volume", Description: "A managed StorageSpace block volume.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle(append([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "zone", Kind: stringField, Optional: true, Replace: true},
		{Name: "storage_class", Kind: stringField, Required: true, Replace: true},
		{Name: "size_gib", Kind: intField, Required: true},
		{Name: "access_mode", Kind: stringField, Optional: true, Replace: true},
		{Name: "encrypted", Kind: boolField, Optional: true, Replace: true},
		{Name: "delete_on_terminate", Kind: boolField, Optional: true, Replace: true},
		{Name: "source_snapshot_id", Kind: stringField, Optional: true, Replace: true, Description: "Stable StorageSpace snapshot UID to restore into this new volume. The regional provider handle remains private."},
	}, append(estimateConsentFields(), workloadGovernanceFields()...)...)),
	CreatePath:   pathProjectResource("/storage/volumes"),
	ReadPath:     readProjectResource("/storage/volumes"),
	UpdateMethod: http.MethodPost,
	UpdatePath: func(project, id string, _ map[string]any) string {
		return client.ProjectPath(project) + "/storage/volumes/" + client.Escape(id) + "/expand"
	},
	DeletePath: readProjectResource("/storage/volumes"),
	IDFields:   []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "region", "zone", "catalog_revision", "storage_class", "size_gib", "access_mode", "encrypted", "delete_on_terminate", "source_snapshot_id", "labels", "deletion_protection")
		return withEstimateConsent(body, values), nil
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "size_gib")
		return withEstimateConsent(body, values), nil
	},
	AdditionalCreate: reconcileWorkloadGovernance("/storage/volumes"),
	AdditionalUpdate: reconcileWorkloadGovernance("/storage/volumes"),
}

func snapshotCompositeID(volumeID, snapshotID string) (string, error) {
	canonicalVolumeID, canonicalSnapshotID := strings.TrimSpace(volumeID), strings.TrimSpace(snapshotID)
	if canonicalVolumeID == "" || canonicalSnapshotID == "" || canonicalVolumeID != volumeID || canonicalSnapshotID != snapshotID || strings.Contains(volumeID, "/") || strings.Contains(snapshotID, "/") {
		return "", errors.New("volume snapshot identity must be VOLUME_ID/SNAPSHOT_ID")
	}
	return volumeID + "/" + snapshotID, nil
}

func splitSnapshotCompositeID(id string) (string, string, bool) {
	volumeID, snapshotID, ok := strings.Cut(id, "/")
	return volumeID, snapshotID, ok && volumeID != "" && snapshotID != "" && volumeID == strings.TrimSpace(volumeID) && snapshotID == strings.TrimSpace(snapshotID) && !strings.Contains(snapshotID, "/")
}

func snapshotResourcePath(project, id string) string {
	volumeID, snapshotID, ok := splitSnapshotCompositeID(id)
	if !ok {
		return ""
	}
	return client.ProjectPath(project) + "/storage/volumes/" + client.Escape(volumeID) + "/snapshots/" + client.Escape(snapshotID)
}

var volumeSnapshotDescriptor = resourceDescriptor{
	TypeName: "volume_snapshot", Description: "A point-in-time StorageSpace recovery point bound to one managed block volume.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle([]field{
		projectField(),
		{Name: "volume_id", Kind: stringField, Required: true, Replace: true, Description: "Stable parent block-volume UID."},
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Computed: true},
		{Name: "size_gib", Kind: intField, Computed: true},
		{Name: "storage_class", Kind: stringField, Computed: true},
		{Name: "access_mode", Kind: stringField, Computed: true},
		{Name: "encrypted", Kind: boolField, Computed: true},
	}),
	CreatePath: func(project string, values map[string]any) string {
		return client.ProjectPath(project) + "/storage/volumes/" + client.Escape(asString(values["volume_id"])) + "/snapshots"
	},
	ReadPath: func(project, id string) string {
		return snapshotResourcePath(project, id)
	},
	DeletePath: func(project, id string) string {
		return snapshotResourcePath(project, id)
	},
	IDFields: []string{"uid"},
	ValidateID: func(id string) error {
		if _, _, ok := splitSnapshotCompositeID(id); !ok {
			return errors.New("volume snapshot identity must be VOLUME_ID/SNAPSHOT_ID")
		}
		return nil
	},
	CanonicalID: func(id string, values map[string]any) (string, error) {
		return snapshotCompositeID(asString(values["volume_id"]), id)
	},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name")
	},
	ReadTransform: func(data map[string]any) map[string]any {
		if volumeID := strings.TrimSpace(asString(data["volume_id"])); volumeID != "" {
			data["volume_id"] = volumeID
		}
		return data
	},
}

var networkDescriptor = withProjectWideAvailability(resourceDescriptor{
	TypeName: "network", Description: "A provider-neutral NetworkSpace virtual network.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle(append([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "address_allocation", Kind: stringField, Optional: true, Replace: true, Description: "Canonical allocation mode: `automatic` (the default) or `custom`."},
		{Name: "ipv4_cidr", Kind: stringField, Optional: true, Replace: true},
		{Name: "internal", APIName: "private_only", Kind: boolField, Optional: true, Replace: true},
		{Name: "is_default", Kind: boolField, Computed: true},
	}, workloadGovernanceFields()...)),
	CreatePath: pathProjectResource("/network/networks"),
	ReadPath:   readProjectResource("/network/networks"),
	DeletePath: readProjectResource("/network/networks"),
	IDFields:   []string{"uid", "id"},
	ValidateConfig: func(values map[string]any) error {
		allocation := asString(values["address_allocation"])
		if allocation == "" {
			allocation = "automatic"
		}
		return cloudv1.ValidateVirtualNetwork(cloudv1.VirtualNetworkIntent{Name: asString(values["name"]), Region: asString(values["region"]), AddressAllocation: allocation, IPv4CIDR: asString(values["ipv4_cidr"])})
	},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "region", "catalog_revision", "ipv4_cidr", "labels")
		if value, ok := values["private_only"]; ok {
			body["internal"] = value
		}
		return body, nil
	},
	AdditionalCreate: reconcileWorkloadGovernance("/network/networks"),
	AdditionalUpdate: reconcileWorkloadGovernance("/network/networks"),
	ReadTransform: func(data map[string]any) map[string]any {
		if asString(data["address_allocation"]) == "" {
			if asString(data["ipv4_cidr"]) == "" {
				data["address_allocation"] = "automatic"
			} else {
				data["address_allocation"] = "custom"
			}
		}
		return data
	},
}, "/network/networks")

var subnetDescriptor = resourceDescriptor{
	TypeName: "subnet", Description: "A NetworkSpace IPv4 subnet inside one regional virtual network.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: []field{
		projectField(),
		{Name: "network_id", Kind: stringField, Required: true, Replace: true, Description: "Parent NetworkSpace virtual network UID."},
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "address_allocation", Kind: stringField, Computed: true, Description: "Effective managed allocation mode: automatic or custom."},
		{Name: "ipv4_cidr", Kind: stringField, Optional: true, Replace: true, Description: "Canonical private IPv4 CIDR. Omit for managed allocation."},
		{Name: "catalog_revision", Kind: stringField, Required: true, Replace: true, Description: "Immutable revision returned by the authoritative regional NetworkSpace catalog."},
		{Name: "labels", Kind: stringMapField, Optional: true},
		{Name: "deletion_protection", Kind: boolField, Optional: true},
		{Name: "zone", Kind: stringField, Computed: true},
		{Name: "ipv6_cidr", Kind: stringField, Computed: true},
		{Name: "public", Kind: boolField, Optional: true, Replace: true, Description: "Route this subnet through the managed Internet edge. Public resource access remains explicitly requested per workload."},
		{Name: "status", Kind: stringField, Computed: true},
	},
	CreatePath: func(project string, values map[string]any) string {
		return client.ProjectPath(project) + "/network/networks/" + client.Escape(fmt.Sprint(values["network_id"])) + "/subnets"
	},
	ReadPath:     readProjectResource("/network/subnets"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/subnets"),
	DeletePath:   readProjectResource("/network/subnets"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "region", "ipv4_cidr", "public", "catalog_revision", "labels", "deletion_protection")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "labels", "deletion_protection")
	},
}

var securityGroupDescriptor = withProjectWideAvailability(resourceDescriptor{
	TypeName: "security_group", Description: "A stateful NetworkSpace firewall policy reusable by applications and virtual machines.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "catalog_revision", Kind: stringField, Required: true, Description: "Immutable revision returned by the authoritative regional NetworkSpace catalog."},
		{Name: "rules", Kind: objectListField, Optional: true, Description: "Complete ordered firewall rule set. Each rule selects exactly one CIDR or source security group.", Nested: []field{
			{Name: "id", Kind: stringField, Required: true},
			{Name: "direction", Kind: stringField, Required: true},
			{Name: "protocol", Kind: stringField, Required: true},
			{Name: "from_port", Kind: intField, Optional: true},
			{Name: "to_port", Kind: intField, Optional: true},
			{Name: "cidr", Kind: stringField, Optional: true},
			{Name: "source_group_id", Kind: stringField, Optional: true},
			{Name: "description", Kind: stringField, Optional: true},
		}},
		{Name: "labels", Kind: stringMapField, Optional: true, Description: "Customer labels used for ownership, automation, policy, cost allocation, and search."},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Description: "Prevent deletion until explicitly disabled."},
		{Name: "is_default", Kind: boolField, Computed: true},
		{Name: "attachment_count", Kind: intField, Computed: true},
	}),
	CreatePath:   pathProjectResource("/network/security-groups"),
	ReadPath:     readProjectResource("/network/security-groups"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/security-groups"),
	DeletePath:   readProjectResource("/network/security-groups"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "description", "region", "catalog_revision", "rules", "labels", "deletion_protection")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "description", "region", "catalog_revision", "rules", "labels", "deletion_protection")
	},
}, "/network/security-groups")

var routeTableDescriptor = resourceDescriptor{
	TypeName: "route_table", Description: "A provider-neutral NetworkSpace route table with explicit subnet associations.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle([]field{
		projectField(),
		{Name: "network_id", Kind: stringField, Required: true, Replace: true},
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "catalog_revision", Kind: stringField, Required: true, Description: "Immutable revision returned by the authoritative regional NetworkSpace catalog."},
		{Name: "routes", Kind: objectListField, Optional: true, Description: "Customer-managed routes. Provider-owned local routes are omitted from Terraform state.", Nested: []field{
			{Name: "id", Kind: stringField, Required: true, Description: "Stable route identity used for idempotent replacement."},
			{Name: "destination", Kind: stringField, Required: true},
			{Name: "target_type", Kind: stringField, Required: true},
			{Name: "target_id", Kind: stringField, Required: true},
			{Name: "description", Kind: stringField, Optional: true},
		}},
		{Name: "subnet_ids", Kind: stringListField, Optional: true},
		{Name: "labels", Kind: stringMapField, Optional: true, Description: "Customer labels used for ownership, automation, policy, cost allocation, and search."},
		{Name: "deletion_protection", Kind: boolField, Optional: true, Description: "Prevent deletion until explicitly disabled."},
		{Name: "is_default", Kind: boolField, Computed: true},
	}),
	CreatePath:   pathProjectResource("/network/route-tables"),
	ReadPath:     readProjectResource("/network/route-tables"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/route-tables"),
	DeletePath:   readProjectResource("/network/route-tables"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "network_id", "name", "display_name", "description", "region", "catalog_revision", "routes", "subnet_ids", "labels", "deletion_protection")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "network_id", "name", "display_name", "description", "region", "catalog_revision", "routes", "subnet_ids", "labels", "deletion_protection")
		if generation, ok := values["desired_generation"]; ok {
			body["expected_generation"] = generation
		}
		return body, nil
	},
	ReadTransform: omitSystemRouteTableRoutes,
}

var endpointServiceDescriptor = resourceDescriptor{
	TypeName: "endpoint_service", Description: "A producer-owned NetworkSpace private service backed by one private load balancer.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "description", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "backend_load_balancer_id", Kind: stringField, Required: true, Replace: true},
		{Name: "port_mappings", Kind: objectListField, Required: true, Replace: true, Nested: []field{
			{Name: "protocol", Kind: stringField, Required: true},
			{Name: "frontend_port", Kind: intField, Required: true},
			{Name: "backend_port", Kind: intField, Required: true},
		}},
		{Name: "acceptance_required", Kind: boolField, Optional: true, Replace: true},
		{Name: "allowed_consumers", Kind: objectListField, Optional: true, Replace: true, Nested: []field{
			{Name: "type", Kind: stringField, Required: true},
			{Name: "id", Kind: stringField, Required: true},
		}},
		{Name: "labels", Kind: stringMapField, Optional: true},
		{Name: "deletion_protection", Kind: boolField, Optional: true},
	}),
	CreatePath:   pathProjectResource("/network/endpoint-services"),
	ReadPath:     readProjectResource("/network/endpoint-services"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/endpoint-services"),
	DeletePath:   readProjectResource("/network/endpoint-services"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "description", "region", "backend_load_balancer_id", "port_mappings", "acceptance_required", "allowed_consumers", "labels", "deletion_protection")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "labels", "deletion_protection")
	},
}

var privateEndpointDescriptor = resourceDescriptor{
	TypeName: "private_endpoint", Description: "A consumer-owned, private NetworkSpace connection to an admitted endpoint service.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "endpoint_service_id", Kind: stringField, Required: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "vpc_id", Kind: stringField, Required: true, Replace: true},
		{Name: "subnet_id", Kind: stringField, Required: true, Replace: true},
		{Name: "requested_ipv4", Kind: stringField, Optional: true, Replace: true, Description: "Requested private IPv4 address or `auto`."},
		{Name: "private_dns_enabled", Kind: boolField, Optional: true, Replace: true},
		{Name: "security_group_ids", Kind: stringListField, Required: true, Replace: true},
		{Name: "labels", Kind: stringMapField, Optional: true},
		{Name: "deletion_protection", Kind: boolField, Optional: true},
		{Name: "private_ipv4", Kind: stringField, Computed: true},
		{Name: "endpoint_hostname", Kind: stringField, Computed: true},
		{Name: "service_hostname", Kind: stringField, Computed: true},
		{Name: "producer_region", Kind: stringField, Computed: true},
	}),
	CreatePath:   pathProjectResource("/network/private-endpoints"),
	ReadPath:     readProjectResource("/network/private-endpoints"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/private-endpoints"),
	DeletePath:   readProjectResource("/network/private-endpoints"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "endpoint_service_id", "region", "vpc_id", "subnet_id", "private_dns_enabled", "security_group_ids", "labels", "deletion_protection")
		if requested, ok := values["requested_ipv4"]; ok {
			body["private_ipv4"] = requested
		}
		return body, nil
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "labels", "deletion_protection")
	},
}

func omitSystemRouteTableRoutes(data map[string]any) map[string]any {
	rawRoutes, ok := data["routes"].([]any)
	if !ok {
		return data
	}
	routes := make([]any, 0, len(rawRoutes))
	for _, raw := range rawRoutes {
		route, ok := raw.(map[string]any)
		if ok {
			isSystem, _ := route["is_system"].(bool)
			if isSystem {
				continue
			}
		}
		routes = append(routes, raw)
	}
	data["routes"] = routes
	return data
}

var loadBalancerDescriptor = resourceDescriptor{
	TypeName: "load_balancer", Description: "A managed Layer 4 or Layer 7 LoadBalancerSpace endpoint.",
	ProjectScoped: true, Async: true, DeleteAsync: true,
	Fields: withLifecycle(append([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "mode", Kind: stringField, Required: true, Replace: true},
		{Name: "exposure", Kind: stringField, Optional: true, Replace: true},
		{Name: "ip_family", Kind: stringField, Optional: true, Replace: true},
		{Name: "network_id", Kind: stringField, Optional: true, Replace: true},
		{Name: "listeners", Kind: objectListField, Required: true, Description: "Layer 4 or Layer 7 listener definitions.", Nested: []field{
			{Name: "name", Kind: stringField, Required: true},
			{Name: "protocol", Kind: stringField, Required: true},
			{Name: "port", Kind: intField, Required: true},
			{Name: "hostnames", Kind: stringListField, Optional: true},
			{Name: "certificate_id", Kind: stringField, Optional: true},
			{Name: "managed_https", Kind: boolField, Optional: true},
			{Name: "default_target_group", Kind: stringField, Required: true},
			{Name: "application_rules", Kind: objectListField, Optional: true, Nested: []field{
				{Name: "hosts", Kind: stringListField, Optional: true},
				{Name: "path_prefix", Kind: stringField, Optional: true},
				{Name: "methods", Kind: stringListField, Optional: true},
				{Name: "target_group", Kind: stringField, Required: true},
				{Name: "weight", Kind: intField, Optional: true},
			}},
		}},
		{Name: "target_groups", Kind: objectListField, Required: true, Description: "Destination groups and health policy.", Nested: []field{
			{Name: "name", Kind: stringField, Required: true},
			{Name: "protocol", Kind: stringField, Required: true},
			{Name: "port", Kind: intField, Required: true},
			{Name: "targets", Kind: objectListField, Required: true, Nested: []field{
				{Name: "kind", Kind: stringField, Required: true},
				{Name: "resource_id", Kind: stringField, Optional: true},
				{Name: "address", Kind: stringField, Optional: true},
				{Name: "port", Kind: intField, Optional: true},
				{Name: "weight", Kind: intField, Optional: true},
			}},
			{Name: "health_check", Kind: objectField, Optional: true, Nested: []field{
				{Name: "protocol", Kind: stringField, Optional: true},
				{Name: "port", Kind: intField, Optional: true},
				{Name: "path", Kind: stringField, Optional: true},
				{Name: "interval_seconds", Kind: intField, Optional: true},
				{Name: "timeout_seconds", Kind: intField, Optional: true},
				{Name: "healthy_threshold", Kind: intField, Optional: true},
				{Name: "unhealthy_threshold", Kind: intField, Optional: true},
			}},
			{Name: "drain_seconds", Kind: intField, Optional: true},
			{Name: "persistence", Kind: objectField, Optional: true, Nested: []field{
				{Name: "type", Kind: stringField, Required: true},
				{Name: "cookie_name", Kind: stringField, Optional: true},
				{Name: "duration_seconds", Kind: intField, Optional: true},
			}},
		}},
		{Name: "labels", Kind: stringMapField, Optional: true},
		{Name: "deletion_protection", Kind: boolField, Optional: true},
		{Name: "addresses", Kind: stringListField, Computed: true},
	}, estimateConsentFields()...)),
	CreatePath: pathProjectResource("/load-balancers"),
	ReadPath:   readProjectResource("/load-balancers"),
	UpdatePath: updateProjectResource("/load-balancers"),
	DeletePath: readProjectResource("/load-balancers"),
	IDFields:   []string{"uid"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "region", "mode", "exposure", "ip_family", "network_id", "listeners", "target_groups", "labels", "deletion_protection")
		return withEstimateConsent(body, values), nil
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "listeners", "target_groups", "labels")
		body["expected_revision"] = values["desired_generation"]
		return body, nil
	},
	AdditionalCreate: reconcileWorkloadGovernance("/load-balancers"),
	AdditionalUpdate: reconcileWorkloadGovernance("/load-balancers"),
	ReadTransform: func(data map[string]any) map[string]any {
		spec, ok := data["spec"].(map[string]any)
		if !ok {
			return data
		}
		for _, key := range []string{"listeners", "target_groups", "labels"} {
			if value, exists := spec[key]; exists {
				data[key] = value
			}
		}
		return data
	},
}

const publicEndpointModeDescription = "Public endpoint type: `proxied` (behind Cloudflare, " +
	"`<name>-<id>.dadispace.cloud`, the default where available) or `direct` (regional hostname; IPv6, IPv4 not guaranteed). " +
	"It can change only while no endpoint is published; with published endpoints, republish them with the new mode, " +
	"which gives every endpoint a new URL."

var applicationDescriptor = resourceDescriptor{
	TypeName: "application", Description: "A managed AppSpace application.",
	ProjectScoped: true, DeleteAsync: true,
	Fields: append(append([]field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "display_name", Kind: stringField, Required: true},
		{Name: "region", Kind: stringField, Required: true, Replace: true},
		{Name: "profile_code", Kind: stringField, Optional: true, Description: "AppSpace commercial profile code from `resource-limits`. Required by managed-cloud admission."},
		{Name: "profile_revision", Kind: intField, Optional: true, Description: "Exact revision of the selected AppSpace profile."},
		{Name: "profile_digest", Kind: stringField, Optional: true, Description: "Exact digest of the selected AppSpace profile."},
		{Name: "size_code", Kind: stringField, Optional: true, Description: "Published AppSpace size from `resource-limits`, for example `t1.nano`, `t1.micro`, `c1.medium` or `m1.large`. Required by managed-cloud admission; CPU and memory follow the size."},
		{Name: "source_type", Kind: stringField, Required: true, Replace: true},
		{Name: "image", Kind: stringField, Optional: true},
		{Name: "tag", Kind: stringField, Optional: true},
		{Name: "digest", Kind: stringField, Optional: true, Description: "Immutable AppSpace revision selector (`sha256:` plus 64 lowercase hexadecimal characters). Mutually exclusive with `tag`."},
		{Name: "git_repo", Kind: stringField, Optional: true},
		{Name: "git_ref", Kind: stringField, Optional: true},
		{Name: "build_method", Kind: stringField, Optional: true},
		{Name: "builder", Kind: stringField, Optional: true},
		{Name: "buildpacks", Kind: stringListField, Optional: true},
		{Name: "build_env", Kind: stringMapField, Optional: true, Sensitive: true},
		{Name: "environment", Kind: stringMapField, Optional: true, Description: "Non-secret application environment variables."},
		{Name: "secret_environment", Kind: stringMapField, Optional: true, Sensitive: true, WriteOnly: true, Description: "Write-only secret application environment variables. Values never enter Terraform state."},
		{Name: "registry_id", Kind: intField, Optional: true},
		{Name: "git_repository_id", Kind: intField, Optional: true},
		{Name: "stack_id", Kind: intField, Optional: true},
		{Name: "ports", Kind: objectListField, Optional: true, Nested: []field{
			{Name: "container_port", Kind: intField, Required: true},
			{Name: "protocol", Kind: stringField, Optional: true},
			{Name: "scheme", Kind: stringField, Optional: true},
			{Name: "name", Kind: stringField, Optional: true},
		}},
		{Name: "secret_bindings", Kind: objectListField, Optional: true, Description: "Environment keys bound to Project-scoped Secret names. State contains references only; secret values never enter Terraform.", Nested: []field{
			{Name: "environment", Kind: stringField, Required: true},
			{Name: "secret", Kind: stringField, Required: true},
		}},
		{Name: "command", Kind: stringListField, Optional: true},
		{Name: "memory_bytes", Kind: intField, Optional: true},
		{Name: "nano_cpus", Kind: intField, Optional: true},
		{Name: "gpu_count", Kind: intField, Optional: true},
		{Name: "gpu_kind", Kind: stringField, Optional: true},
		{Name: "replicas", Kind: intField, Optional: true},
		{Name: "security_group_ids", Kind: stringSetField, Optional: true, Replace: true, Description: "Security groups applied to the application at creation."},
		{Name: "metadata", Kind: stringMapField, Optional: true},
		{Name: "healthcheck_type", Kind: stringField, Optional: true},
		{Name: "healthcheck_http_path", Kind: stringField, Optional: true},
		{Name: "healthcheck_port", Kind: intField, Optional: true},
		{Name: "healthcheck_command", Kind: stringField, Optional: true},
		{Name: "healthcheck_interval_seconds", Kind: intField, Optional: true},
		{Name: "healthcheck_timeout_seconds", Kind: intField, Optional: true},
		{Name: "healthcheck_retries", Kind: intField, Optional: true},
		{Name: "healthcheck_start_period_seconds", Kind: intField, Optional: true},
		{Name: "public_endpoint_mode", Kind: stringField, Optional: true, Computed: true, Description: publicEndpointModeDescription},
		{Name: "status", Kind: stringField, Computed: true},
	}, workloadMetadataFields()...), estimateConsentFields()...),
	CreatePath: pathProjectResource("/applications"),
	ReadPath:   readProjectResource("/applications"),
	UpdatePath: updateProjectResource("/applications"),
	DeletePath: readProjectResource("/applications"),
	IDFields:   []string{"uid", "id"},
	ValidateConfig: func(values map[string]any) error {
		if err := validateApplicationEnvironment(values); err != nil {
			return err
		}
		if source := asString(values["source_type"]); source != "image" {
			if asString(values["digest"]) != "" || len(asObjectMaps(values["secret_bindings"])) > 0 {
				return errors.New("digest and secret_bindings are supported only by canonical image applications")
			}
			return cloudv1.ValidateName("application", asString(values["name"]))
		}
		ports := make([]cloudv1.ApplicationPortIntent, 0)
		for _, port := range asObjectMaps(values["ports"]) {
			protocol, scheme := asString(port["protocol"]), asString(port["scheme"])
			if protocol == "" {
				protocol = "tcp"
			}
			if scheme == "" {
				scheme = "http"
			}
			ports = append(ports, cloudv1.ApplicationPortIntent{Container: int(asInt64(port["container_port"])), Protocol: protocol, Scheme: scheme})
		}
		bindings := make([]cloudv1.SecretBindingIntent, 0)
		for _, binding := range asObjectMaps(values["secret_bindings"]) {
			bindings = append(bindings, cloudv1.SecretBindingIntent{Environment: asString(binding["environment"]), Secret: asString(binding["secret"])})
		}
		replicas := int(asInt64(values["replicas"]))
		if replicas == 0 {
			replicas = 1
		}
		plainEnvironment := asStringMap(values["environment"])
		environment := make(map[string]string, len(plainEnvironment)+len(asStringMap(values["secret_environment"])))
		for key, value := range plainEnvironment {
			environment[key] = value
		}
		for key := range asStringMap(values["secret_environment"]) {
			environment[key] = ""
		}
		return cloudv1.ValidateApplication(cloudv1.ApplicationIntent{Name: asString(values["name"]), Region: asString(values["region"]), Image: asString(values["image"]), Tag: asString(values["tag"]), Digest: asString(values["digest"]), Replicas: replicas, Ports: ports, Environment: environment, SecretBindings: bindings})
	},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "region", "profile_code", "profile_revision", "profile_digest", "size_code", "estimate_receipt", "estimate_option_code", "source_type", "image", "tag", "git_repo", "git_ref", "build_method", "builder", "buildpacks", "build_env", "registry_id", "git_repository_id", "stack_id", "ports", "command", "memory_bytes", "nano_cpus", "gpu_count", "gpu_kind", "replicas", "security_group_ids", "metadata", "labels", "deletion_protection", "healthcheck_type", "healthcheck_http_path", "healthcheck_port", "healthcheck_command", "healthcheck_interval_seconds", "healthcheck_timeout_seconds", "healthcheck_retries", "healthcheck_start_period_seconds")
		applyApplicationDigest(body, values)
		return body, nil
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		body, _ := bodyOnly(values, "name", "display_name", "profile_code", "profile_revision", "profile_digest", "size_code", "image", "tag", "git_repo", "git_ref", "build_method", "builder", "buildpacks", "build_env", "registry_id", "git_repository_id", "stack_id", "ports", "command", "memory_bytes", "nano_cpus", "gpu_count", "gpu_kind", "replicas", "metadata", "healthcheck_type", "healthcheck_http_path", "healthcheck_port", "healthcheck_command", "healthcheck_interval_seconds", "healthcheck_timeout_seconds", "healthcheck_retries", "healthcheck_start_period_seconds")
		applyApplicationDigest(body, values)
		return body, nil
	},
	PostCreate:       reconcileAndDeployApplication,
	PostUpdate:       reconcileAndDeployApplication,
	AdditionalCreate: reconcileWorkloadGovernance("/applications"),
	AdditionalUpdate: reconcileWorkloadGovernance("/applications"),
	ReadAugment:      augmentApplicationCanonicalState,
}

func asObjectMaps(value any) []map[string]any {
	items, _ := value.([]map[string]any)
	if items != nil {
		return items
	}
	raw, _ := value.([]any)
	result := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if object, ok := item.(map[string]any); ok {
			result = append(result, object)
		}
	}
	return result
}

func applyApplicationDigest(body, values map[string]any) {
	digest := asString(values["digest"])
	if digest == "" {
		return
	}
	image := asString(values["image"])
	if index := strings.LastIndex(image, "@"); index >= 0 {
		image = image[:index]
	}
	body["image"] = image + "@" + digest
}

func reconcileAndDeployApplication(ctx context.Context, api *configuredClient, project, id string, values map[string]any, idempotencyKey string) (client.Operation, error) {
	if err := reconcileApplicationEnvironment(ctx, api, project, id, asStringMap(values["environment"]), asStringMap(values["secret_environment"]), asObjectMaps(values["secret_bindings"]), idempotencyKey); err != nil {
		return client.Operation{}, err
	}
	return deployApplication(ctx, api, project, id, idempotencyKey, withEstimateConsent(map[string]any{}, values))
}

type canonicalApplicationExport struct {
	YAML string `json:"yaml"`
}

type canonicalApplicationDocument struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Image          string            `yaml:"image"`
		Digest         string            `yaml:"digest"`
		Env            map[string]string `yaml:"env"`
		SecretEnv      []string          `yaml:"secretEnv"`
		SecretBindings []struct {
			Environment string `yaml:"environment"`
			Secret      string `yaml:"secret"`
		} `yaml:"secretBindings"`
	} `yaml:"spec"`
}

// applicationFromExport accepts both export shapes: a single Application
// document, or a Project bundle (kind Project, spec.resources) that contains it.
func applicationFromExport(encoded, name string) (canonicalApplicationDocument, error) {
	var bundle struct {
		Kind string `yaml:"kind"`
		Spec struct {
			Resources []canonicalApplicationDocument `yaml:"resources"`
		} `yaml:"spec"`
	}
	if err := yaml.Unmarshal([]byte(encoded), &bundle); err != nil {
		return canonicalApplicationDocument{}, fmt.Errorf("decode canonical application export: %w", err)
	}
	if bundle.Kind == "Project" {
		for _, resource := range bundle.Spec.Resources {
			if resource.Kind == "Application" && resource.Metadata.Name == name {
				return resource, nil
			}
		}
		return canonicalApplicationDocument{}, fmt.Errorf("canonical application export bundle does not contain Application/%s", name)
	}
	var document canonicalApplicationDocument
	if err := yaml.Unmarshal([]byte(encoded), &document); err != nil {
		return canonicalApplicationDocument{}, fmt.Errorf("decode canonical application export: %w", err)
	}
	return document, nil
}

func readCanonicalApplication(ctx context.Context, api *configuredClient, project, name string) (canonicalApplicationDocument, error) {
	var exported canonicalApplicationExport
	resourcePath := client.ProjectPath(project) + "/apply/export?kind=Application&name=" + url.QueryEscape(name) + "&mode=current"
	if err := api.Do(ctx, http.MethodGet, resourcePath, nil, "", &exported); err != nil {
		return canonicalApplicationDocument{}, fmt.Errorf("read canonical application export: %w", err)
	}
	document, err := applicationFromExport(exported.YAML, name)
	if err != nil {
		return canonicalApplicationDocument{}, err
	}
	if document.Kind != "Application" || document.Metadata.Name != name {
		return canonicalApplicationDocument{}, fmt.Errorf("canonical application export returned %s/%s, want Application/%s", document.Kind, document.Metadata.Name, name)
	}
	return document, nil
}

func validateApplicationEnvironment(values map[string]any) error {
	plain := asStringMap(values["environment"])
	secret := asStringMap(values["secret_environment"])
	if len(plain)+len(secret)+len(asObjectMaps(values["secret_bindings"])) > 256 {
		return errors.New("an application may define at most 256 environment variables")
	}
	seen := make(map[string]bool, len(plain)+len(secret))
	for key := range plain {
		if strings.TrimSpace(key) == "" {
			return errors.New("environment variable names must not be empty")
		}
		seen[key] = true
	}
	for key := range secret {
		if strings.TrimSpace(key) == "" {
			return errors.New("secret environment variable names must not be empty")
		}
		if seen[key] {
			return fmt.Errorf("environment variable %q is declared more than once", key)
		}
		seen[key] = true
	}
	for _, binding := range asObjectMaps(values["secret_bindings"]) {
		key := asString(binding["environment"])
		if seen[key] {
			return fmt.Errorf("environment variable %q is declared more than once", key)
		}
		seen[key] = true
	}
	return nil
}

type desiredApplicationEnvironment struct {
	value     string
	secret    bool
	reference string
}

func reconcileApplicationEnvironment(ctx context.Context, api *configuredClient, project, id string, plain, inlineSecrets map[string]string, bindings []map[string]any, idempotencyKey string) error {
	values := map[string]any{"environment": plain, "secret_environment": inlineSecrets, "secret_bindings": bindings}
	if err := validateApplicationEnvironment(values); err != nil {
		return err
	}
	var app map[string]any
	if err := api.Do(ctx, http.MethodGet, client.ProjectPath(project)+"/applications/"+client.Escape(id), nil, "", &app); err != nil {
		return err
	}
	name := asString(app["name"])
	current, err := readCanonicalApplication(ctx, api, project, name)
	if err != nil {
		return err
	}
	wanted := make(map[string]desiredApplicationEnvironment, len(plain)+len(inlineSecrets)+len(bindings))
	for key, value := range plain {
		wanted[key] = desiredApplicationEnvironment{value: value}
	}
	for key, value := range inlineSecrets {
		wanted[key] = desiredApplicationEnvironment{value: value, secret: true}
	}
	for _, binding := range bindings {
		key, secretName := asString(binding["environment"]), asString(binding["secret"])
		wanted[key] = desiredApplicationEnvironment{value: "${{ secrets." + secretName + " }}", secret: true, reference: secretName}
	}
	if len(bindings) > 0 {
		var secrets []map[string]any
		if err := api.Do(ctx, http.MethodGet, client.ProjectPath(project)+"/secrets", nil, "", &secrets); err != nil {
			return fmt.Errorf("validate application secret dependencies: %w", err)
		}
		available := make(map[string]bool, len(secrets))
		for _, secret := range secrets {
			available[asString(secret["name"])] = true
		}
		for environment, desired := range wanted {
			if desired.reference != "" && !available[desired.reference] {
				return fmt.Errorf("secret binding %q references missing Project Secret %q", environment, desired.reference)
			}
		}
	}
	currentValues := make(map[string]desiredApplicationEnvironment, len(current.Spec.Env)+len(current.Spec.SecretBindings))
	secretKeys := make(map[string]bool, len(current.Spec.SecretEnv))
	for _, key := range current.Spec.SecretEnv {
		secretKeys[key] = true
	}
	for key, value := range current.Spec.Env {
		currentValues[key] = desiredApplicationEnvironment{value: value, secret: secretKeys[key]}
	}
	for _, binding := range current.Spec.SecretBindings {
		currentValues[binding.Environment] = desiredApplicationEnvironment{value: "${{ secrets." + binding.Secret + " }}", secret: true, reference: binding.Secret}
	}
	base := client.ProjectPath(project) + "/applications/" + client.Escape(id) + "/env"
	for _, key := range sortedStringKeys(currentValues) {
		currentValue := currentValues[key]
		desired, keep := wanted[key]
		unchangedPlain := keep && !desired.secret && !currentValue.secret && desired.value == currentValue.value
		unchangedReference := keep && desired.reference != "" && desired.reference == currentValue.reference
		if unchangedPlain || unchangedReference {
			delete(wanted, key)
			continue
		}
		if err := api.Do(ctx, http.MethodDelete, base+"/"+client.Escape(key), nil, idempotencyKey+"-delete-"+key, nil); err != nil && !client.IsNotFound(err) {
			return fmt.Errorf("remove stale environment variable %q: %w", key, err)
		}
	}
	for _, key := range sortedStringKeys(wanted) {
		desired := wanted[key]
		body := map[string]any{"key": key, "value": desired.value, "is_secret": desired.secret}
		if err := api.Do(ctx, http.MethodPut, base, body, idempotencyKey+"-set-"+key, nil); err != nil {
			return fmt.Errorf("set environment variable %q: %w", key, err)
		}
	}
	return nil
}

func augmentApplicationCanonicalState(ctx context.Context, api *configuredClient, project, _ string, data map[string]any) error {
	name := asString(data["name"])
	document, err := readCanonicalApplication(ctx, api, project, name)
	if err != nil {
		return err
	}
	data["image"] = document.Spec.Image
	data["digest"] = document.Spec.Digest
	plain := make(map[string]string, len(document.Spec.Env))
	secretKeys := make(map[string]bool, len(document.Spec.SecretEnv))
	for _, key := range document.Spec.SecretEnv {
		secretKeys[key] = true
	}
	for key, value := range document.Spec.Env {
		if !secretKeys[key] {
			plain[key] = value
		}
	}
	data["environment"] = plain
	bindings := make([]map[string]any, 0, len(document.Spec.SecretBindings))
	for _, binding := range document.Spec.SecretBindings {
		bindings = append(bindings, map[string]any{"environment": binding.Environment, "secret": binding.Secret})
	}
	data["secret_bindings"] = bindings
	return nil
}

func sortedStringKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// deployApplication starts a managed deployment. Commercial admission prices
// every deployment, so the caller-approved estimate consent is forwarded.
func deployApplication(ctx context.Context, api *configuredClient, project, id, idempotencyKey string, body map[string]any) (client.Operation, error) {
	var operation client.Operation
	resourcePath := client.ProjectPath(project) + "/applications/" + client.Escape(id) + "/deploy"
	if body == nil {
		body = map[string]any{}
	}
	err := api.Do(ctx, http.MethodPost, resourcePath, body, idempotencyKey, &operation)
	return operation, err
}

var domainDescriptor = resourceDescriptor{
	TypeName: "domain", Description: "A DomainSpace hostname or DNS zone with ownership verification and a managed TLS policy.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Description: "Exact hostname or DNS zone registered in this Project."},
		{Name: "tls_mode", Kind: stringField, Optional: true, Description: "Default certificate policy: `acme` or `custom`."},
		{Name: "wildcard", Kind: boolField, Optional: true, Description: "Authorize wildcard hostnames below this domain after ownership verification."},
		{Name: "verified", Kind: boolField, Computed: true, Description: "Whether the current DNS ownership challenge has been verified."},
		{Name: "challenge_host", Kind: stringField, Computed: true, Description: "TXT record owner used for DNS ownership verification."},
		{Name: "challenge_value", Kind: stringField, Computed: true, Description: "TXT record value used for DNS ownership verification."},
		{Name: "automated", Kind: boolField, Computed: true, Description: "Whether a Project DNS provider automates records for this domain."},
		{Name: "restricted", Kind: boolField, Computed: true, Description: "Whether platform safety policy currently prevents use of the domain."},
	},
	CreatePath: pathProjectResource("/network/domains"),
	ReadPath:   readProjectResource("/network/domains"),
	ListPath: func(project string) string {
		return client.ProjectPath(project) + "/network/domains"
	},
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/network/domains"),
	DeletePath:   readProjectResource("/network/domains"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "tls_mode", "wildcard")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "tls_mode", "wildcard")
	},
}

var dnsRecordDescriptor = resourceDescriptor{
	TypeName: "dns_record", Description: "A customer-managed provider-neutral DNS record under a connected DomainSpace zone.", ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "resource_name", Kind: stringField, Optional: true, Replace: true, Description: "Portable InfraSpace resource identity. Set this when YAML/Terraform round-trip identity must differ from the relative DNS owner name."},
		{Name: "domain_id", Kind: intField, Required: true, Replace: true, Description: "Numeric DomainSpace zone ID."},
		{Name: "name", Kind: stringField, Required: true, Replace: true, Description: "Relative label, @ apex, or exact name inside the selected zone."},
		{Name: "type", Kind: stringField, Required: true, Replace: true, Description: "A, AAAA, CNAME, or TXT."},
		{Name: "value", Kind: stringField, Required: true},
		{Name: "ttl_seconds", Kind: intField, Optional: true},
	},
	CreatePath: func(project string, _ map[string]any) string {
		return client.ProjectPath(project) + "/network/dns-records"
	},
	ReadPath:     readProjectResource("/network/dns-records"),
	UpdateMethod: http.MethodPut,
	UpdatePath:   updateProjectResource("/network/dns-records"),
	DeletePath:   readProjectResource("/network/dns-records"),
	IDFields:     []string{"id"},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "domain_id", "name", "type", "value", "ttl_seconds")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "type", "value", "ttl_seconds")
	},
}

var routeDescriptor = resourceDescriptor{
	TypeName: "route", Description: "A customer-managed NetworkSpace application traffic route.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true},
		{Name: "display_name", Kind: stringField, Optional: true, Replace: true},
		{Name: "application_id", Kind: stringField, Required: true, Replace: true, Description: "Stable AppSpace application UID."},
		{Name: "path", Kind: stringField, Optional: true},
		{Name: "hosts", Kind: stringListField, Required: true},
		{Name: "methods", Kind: stringListField, Optional: true},
		{Name: "middlewares", Kind: stringListField, Optional: true},
		{Name: "rewrite", Kind: stringField, Optional: true},
		{Name: "target_port", Kind: intField, Optional: true},
		{Name: "tls_mode", Kind: stringField, Optional: true},
		{Name: "certificate_id", Kind: intField, Optional: true},
		{Name: "enabled", Kind: boolField, Optional: true},
		{Name: "status", Kind: stringField, Computed: true},
		{Name: "status_reason", Kind: stringField, Computed: true},
	},
	CreateMethod: http.MethodPost,
	CreatePath:   pathProjectResource("/network/routes"),
	ReadPath:     readProjectResource("/network/routes"),
	UpdateMethod: http.MethodPatch,
	UpdatePath:   updateProjectResource("/network/routes"),
	DeletePath:   readProjectResource("/network/routes"),
	IDFields:     []string{"uid", "id"},
	ValidateConfig: func(values map[string]any) error {
		if err := cloudv1.ValidateName("route", asString(values["name"])); err != nil {
			return err
		}
		if strings.TrimSpace(asString(values["application_id"])) == "" {
			return errors.New("route application_id is required")
		}
		hosts, _ := values["hosts"].([]any)
		hasHost := false
		for _, host := range hosts {
			if strings.TrimSpace(asString(host)) != "" {
				hasHost = true
				break
			}
		}
		if !hasHost {
			return errors.New("route requires at least one host")
		}
		switch tlsMode := asString(values["tls_mode"]); tlsMode {
		case "", "none", "acme", "custom":
			return nil
		default:
			return fmt.Errorf("route tls_mode %q must be none, acme, or custom", tlsMode)
		}
	},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "display_name", "application_id", "path", "hosts", "methods", "middlewares", "rewrite", "target_port", "tls_mode", "certificate_id", "enabled")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "path", "hosts", "methods", "middlewares", "rewrite", "target_port", "tls_mode", "certificate_id", "enabled")
	},
}

var secretDescriptor = resourceDescriptor{
	TypeName: "secret", Description: "A write-only encrypted SecuritySpace secret. Supply material through value or generate it inside DadiSpace; material is never read back.",
	ProjectScoped: true,
	Fields: []field{
		projectField(),
		{Name: "name", Kind: stringField, Required: true, Replace: true},
		{Name: "value", Kind: stringField, Optional: true, Sensitive: true, WriteOnly: true},
		{Name: "generate", Kind: boolField, Optional: true, Replace: true, Description: "Generate write-only secret material inside DadiSpace. Mutually exclusive with value."},
		{Name: "length", Kind: intField, Optional: true, Replace: true, Description: "Generated secret length from 16 through 4096 characters. Valid only when generate is true."},
		{Name: "description", Kind: stringField, Optional: true},
		{Name: "version", Kind: intField, Computed: true},
		{Name: "managed", Kind: boolField, Computed: true},
	},
	CreatePath: func(project string, _ map[string]any) string {
		return client.ProjectPath(project) + "/secrets"
	},
	ReadPath: func(project, id string) string {
		return client.ProjectPath(project) + "/secrets/" + client.Escape(id)
	},
	ListPath:     func(project string) string { return client.ProjectPath(project) + "/secrets" },
	UpdateMethod: http.MethodPut,
	UpdatePath: func(project, id string, _ map[string]any) string {
		return client.ProjectPath(project) + "/secrets/" + client.Escape(id)
	},
	DeletePath: func(project, id string) string {
		return client.ProjectPath(project) + "/secrets/" + client.Escape(id)
	},
	IDFields: []string{"uid", "id"},
	ValidateConfig: func(values map[string]any) error {
		return cloudv1.ValidateSecret(cloudv1.SecretIntent{Name: asString(values["name"]), HasValue: strings.TrimSpace(asString(values["value"])) != "", Generate: asBool(values["generate"]), Length: int(asInt64(values["length"]))})
	},
	CreateBody: func(values map[string]any) (map[string]any, error) {
		return bodyOnly(values, "name", "value", "generate", "length", "description")
	},
	UpdateBody: func(values map[string]any) (map[string]any, error) { return bodyOnly(values, "value", "description") },
}

// registeredResourceDescriptors is the single Terraform/OpenTofu lifecycle
// registry. Provider registration and Resource Framework drift tests both use
// it so a descriptor cannot exist without being shipped, or be shipped without
// appearing in the generated capability contract.
func registeredResourceDescriptors() []resourceDescriptor {
	return withEnvironmentDescriptors([]resourceDescriptor{
		projectDescriptor, environmentDescriptor,
		projectSpaceDescriptor,
		computeDescriptor,
		computeLaunchTemplateDescriptor,
		computeInstanceGroupDescriptor,
		autoscalingPolicyDescriptor,
		kubernetesDescriptor,
		databaseDescriptor,
		volumeDescriptor,
		volumeSnapshotDescriptor,
		networkDescriptor,
		subnetDescriptor,
		securityGroupDescriptor,
		routeTableDescriptor,
		endpointServiceDescriptor,
		privateEndpointDescriptor,
		loadBalancerDescriptor,
		applicationDescriptor,
		domainDescriptor,
		dnsRecordDescriptor,
		routeDescriptor,
		secretDescriptor,
		observeDashboardDescriptor,
		functionDescriptor,
		certificateDescriptor,
		gitRepositoryDescriptor,
		registryCredentialDescriptor,
		runnerDescriptor,
		alertRuleDescriptor,
		sloDescriptor,
		notificationChannelDescriptor,
	})
}
