// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Only these public creation contracts admit independent Environment ownership.
// Parent-owned resources must inherit it rather than accepting invented inputs.
func supportsEnvironmentOwnership(name string) bool {
	switch name {
	case "application", "compute_instance", "kubernetes_cluster", "managed_database",
		"block_volume", "network", "security_group":
		return true
	default:
		return false
	}
}

func withEnvironmentDescriptors(descriptors []resourceDescriptor) []resourceDescriptor {
	for i := range descriptors {
		descriptors[i] = withEnvironmentDescriptor(descriptors[i])
	}
	return descriptors
}

func withEnvironmentDescriptor(descriptor resourceDescriptor) resourceDescriptor {
	if !supportsEnvironmentOwnership(descriptor.TypeName) {
		return descriptor
	}
	for _, item := range descriptor.Fields {
		if item.Name == "environment_id" {
			return descriptor
		}
	}
	descriptor.Fields = append(append([]field(nil), descriptor.Fields...), field{
		Name: "environment_id", Kind: stringField, Optional: true,
		Description: "Project-global Environment UID assigned at creation, independent of region. Omission preserves existing ownership. Changing ownership is not supported and never automatically replaces the resource.",
	})
	createBody := descriptor.CreateBody
	descriptor.CreateBody = func(values map[string]any) (map[string]any, error) {
		body, err := createBody(values)
		if err != nil {
			return nil, err
		}
		if environment, ok := values["environment_id"]; ok {
			body["environment_id"] = environment
		}
		return body, nil
	}
	return descriptor
}

var _ resource.ResourceWithModifyPlan = &managedResource{}

// There is no public resource-move API. Adoption of the additive nullable field
// must not destroy an imported workload or silently pretend to change custody.
func (r *managedResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse) {
	if !supportsEnvironmentOwnership(r.descriptor.TypeName) || req.Plan.Raw.IsNull() {
		return
	}
	var configured types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("environment_id"), &configured)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if configured.IsUnknown() {
		if !req.State.Raw.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("environment_id"), "Existing Environment must be known",
				"The Environment of an existing resource must be known during planning so ownership can be verified. "+
					"Omit environment_id to preserve the current assignment; no replacement is planned.")
		}
		return
	}
	if req.State.Raw.IsNull() {
		if configured.IsNull() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("environment_id"), types.StringNull())...)
		}
		return
	}
	var previous types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("environment_id"), &previous)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if configured.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("environment_id"), previous)...)
		return
	}
	if !configured.Equal(previous) {
		resp.Diagnostics.AddAttributeError(path.Root("environment_id"), "Environment reassignment is not supported",
			"This resource retains its current Environment. The public API does not support moving its ownership. "+
				"No replacement is planned; omit environment_id to preserve the existing assignment.")
	}
}

// Omission preserves previous state. Only an explicit ownership null clears it;
// unrelated nullable fields retain their existing behavior.
func skipAbsentAPIField(ctx context.Context, state *tfsdk.State, item field, raw any,
	present bool, diagnostics *diag.Diagnostics) bool {
	if present && raw == nil && item.Name == "environment_id" {
		diagnostics.Append(state.SetAttribute(ctx, path.Root(item.Name), types.StringNull())...)
	}
	return !present || raw == nil
}

func (d *provisioningCatalogDataSource) supportsEnvironment() bool {
	return d.path == "/data/catalog" || d.path == "/kubernetes/catalog"
}

func (d *provisioningCatalogDataSource) contextPath(project, region, environment string) string {
	query := url.Values{"region": {region}}
	if d.supportsEnvironment() && environment != "" {
		query.Set("environment_id", environment)
	}
	return client.ProjectPath(project) + d.path + "?" + query.Encode()
}

// provisioningCatalogDataSource exposes one atomic, Project-scoped regional
// catalog. The explicit revision is fed back into mutations, while catalog_json
// preserves every provider-published option, default, constraint, capability,
// and price without the Terraform provider drifting behind the cloud contract.
type provisioningCatalogDataSource struct {
	typeName    string
	description string
	path        string
	client      *configuredClient
}

func newProvisioningCatalogDataSource(typeName, description, resourcePath string) func() datasource.DataSource {
	return func() datasource.DataSource {
		return &provisioningCatalogDataSource{typeName: typeName, description: description, path: resourcePath}
	}
}

func (d *provisioningCatalogDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.typeName
}

func (d *provisioningCatalogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: d.description,
		Attributes: map[string]schema.Attribute{
			"project_id":   schema.StringAttribute{Optional: true, MarkdownDescription: "Project ID or UID. Defaults to the provider's `default_project`."},
			"region":       schema.StringAttribute{Required: true, MarkdownDescription: "DadiSpace region code."},
			"revision":     schema.StringAttribute{Computed: true, MarkdownDescription: "Immutable catalog revision to pass to resource mutations."},
			"generation":   schema.StringAttribute{Computed: true, MarkdownDescription: "Operator catalog generation represented by this response."},
			"available":    schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the region currently admits this workload type."},
			"catalog_json": schema.StringAttribute{Computed: true, MarkdownDescription: "Canonical JSON containing all published choices, defaults, constraints, capabilities, and pricing coordinates. Use `jsondecode` for typed Terraform expressions."},
		},
	}
	if d.supportsEnvironment() {
		resp.Schema.Attributes["environment_id"] = schema.StringAttribute{Optional: true,
			MarkdownDescription: "Project-global Environment UID for authorized choices; independent of region."}
	}
}

func (d *provisioningCatalogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *provisioningCatalogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var configuredProject, configuredRegion, configuredEnvironment types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &configuredProject)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("region"), &configuredRegion)...)
	if d.supportsEnvironment() {
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("environment_id"), &configuredEnvironment)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	project, err := d.client.Project(configuredProject.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Missing Project", err.Error())
		return
	}
	catalog := map[string]any{}
	resourcePath := d.contextPath(project, configuredRegion.ValueString(), configuredEnvironment.ValueString())
	if err := d.client.Do(ctx, http.MethodGet, resourcePath, nil, "", &catalog); err != nil {
		resp.Diagnostics.AddError("Unable to read DadiSpace "+d.typeName, err.Error())
		return
	}
	if d.supportsEnvironment() {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), configuredEnvironment)...)
	}
	encoded, err := json.Marshal(catalog)
	if err != nil {
		resp.Diagnostics.AddError("Unable to encode DadiSpace "+d.typeName, err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("region"), configuredRegion.ValueString())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("revision"), asString(catalog["revision"]))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("generation"), asString(catalog["generation"]))...)
	available, _ := catalog["available"].(bool)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("available"), available)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("catalog_json"), string(encoded))...)
}
