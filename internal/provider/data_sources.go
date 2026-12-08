// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type catalogDataSourceDescriptor struct {
	typeName    string
	description string
	path        func(project, region string) string
	fields      []field
	region      bool
	project     bool
	// wrappedItems identifies catalogs whose API returns regional admission
	// metadata alongside the entries instead of a bare list.
	wrappedItems bool
}

type catalogDataSource struct {
	descriptor catalogDataSourceDescriptor
	client     *configuredClient
}

func newCatalogDataSource(descriptor catalogDataSourceDescriptor) func() datasource.DataSource {
	return func() datasource.DataSource {
		return &catalogDataSource{descriptor: descriptor}
	}
}

func (d *catalogDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.descriptor.typeName
}

func dataSourceAttribute(item field, mode string) schema.Attribute {
	required := mode == "required"
	optional := mode == "optional"
	computed := mode == "computed"
	switch item.Kind {
	case intField:
		return schema.Int64Attribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, MarkdownDescription: item.Description}
	case floatField:
		return schema.Float64Attribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, MarkdownDescription: item.Description}
	case boolField:
		return schema.BoolAttribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, MarkdownDescription: item.Description}
	case stringListField:
		return schema.ListAttribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, ElementType: types.StringType, MarkdownDescription: item.Description}
	case stringSetField:
		return schema.SetAttribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, ElementType: types.StringType, MarkdownDescription: item.Description}
	case stringMapField:
		return schema.MapAttribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, ElementType: types.StringType, MarkdownDescription: item.Description}
	case objectListField:
		return schema.ListNestedAttribute{
			Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive,
			MarkdownDescription: item.Description,
			NestedObject: schema.NestedAttributeObject{
				Attributes: dataSourceNestedAttributes(item.Nested),
			},
		}
	case objectField:
		return schema.SingleNestedAttribute{
			Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive,
			MarkdownDescription: item.Description,
			Attributes:          dataSourceNestedAttributes(item.Nested),
		}
	default:
		return schema.StringAttribute{Required: required, Optional: optional, Computed: computed, Sensitive: item.Sensitive, MarkdownDescription: item.Description}
	}
}

func dataSourceNestedAttributes(fields []field) map[string]schema.Attribute {
	attributes := make(map[string]schema.Attribute, len(fields))
	for _, item := range fields {
		attributes[item.Name] = dataSourceAttribute(item, "computed")
	}
	return attributes
}

func (d *catalogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	itemAttributes := make(map[string]schema.Attribute, len(d.descriptor.fields))
	for _, item := range d.descriptor.fields {
		itemAttributes[item.Name] = dataSourceAttribute(item, "computed")
	}
	attributes := map[string]schema.Attribute{
		"items": schema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Catalog entries returned by DadiSpace.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: itemAttributes,
			},
		},
	}
	if d.descriptor.region {
		attributes["region"] = schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "DadiSpace region code.",
		}
	}
	if d.descriptor.project {
		attributes["project_id"] = schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Project ID or UID. Defaults to the provider's `default_project`.",
		}
	}
	if d.descriptor.wrappedItems {
		attributes["available"] = schema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the selected region currently has an executable provider for this catalog.",
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: d.descriptor.description,
		Attributes:          attributes,
	}
}

func (d *catalogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *catalogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	region := ""
	project := ""
	if d.descriptor.region {
		var value types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("region"), &value)...)
		if resp.Diagnostics.HasError() {
			return
		}
		region = value.ValueString()
	}
	if d.descriptor.project {
		var configured types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &configured)...)
		if resp.Diagnostics.HasError() {
			return
		}
		var err error
		project, err = d.client.Project(configured.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Missing Project", err.Error())
			return
		}
	}
	var rows []map[string]any
	if d.descriptor.wrappedItems {
		var catalog struct {
			Available bool             `json:"available"`
			Classes   []map[string]any `json:"classes"`
		}
		if err := d.client.Do(ctx, http.MethodGet, d.descriptor.path(project, region), nil, "", &catalog); err != nil {
			resp.Diagnostics.AddError("Unable to read DadiSpace "+d.descriptor.typeName, err.Error())
			return
		}
		rows = catalog.Classes
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("available"), catalog.Available)...)
	} else {
		if err := d.client.Do(ctx, http.MethodGet, d.descriptor.path(project, region), nil, "", &rows); err != nil {
			resp.Diagnostics.AddError("Unable to read DadiSpace "+d.descriptor.typeName, err.Error())
			return
		}
	}
	value := objectListValue(ctx, d.descriptor.fields, rows, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("items"), value)...)
	if d.descriptor.region {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("region"), region)...)
	}
	if d.descriptor.project {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	}
}

type lookupDataSource struct {
	typeName    string
	description string
	descriptor  resourceDescriptor
	client      *configuredClient
}

func newLookupDataSource(typeName, description string, descriptor resourceDescriptor) func() datasource.DataSource {
	return func() datasource.DataSource {
		return &lookupDataSource{typeName: typeName, description: description, descriptor: withEnvironmentDescriptor(descriptor)}
	}
}

func (d *lookupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.typeName
}

func (d *lookupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Stable DadiSpace resource ID or UID.",
		},
	}
	if d.descriptor.ProjectScoped {
		attributes["project_id"] = schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Project ID or UID. Defaults to the provider's `default_project`.",
		}
	}
	for _, item := range d.descriptor.Fields {
		if item.Name == "project_id" || item.Name == "id" || item.WriteOnly {
			continue
		}
		attributes[item.Name] = dataSourceAttribute(item, "computed")
	}
	resp.Schema = schema.Schema{MarkdownDescription: d.description, Attributes: attributes}
}

func (d *lookupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *lookupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var id types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	project := ""
	if d.descriptor.ProjectScoped {
		var configured types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &configured)...)
		if resp.Diagnostics.HasError() {
			return
		}
		var err error
		project, err = d.client.Project(configured.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Missing Project", err.Error())
			return
		}
	}
	var data map[string]any
	if d.descriptor.ReadPath != nil {
		if err := d.client.Do(ctx, http.MethodGet, d.descriptor.ReadPath(project, id.ValueString()), nil, "", &data); err != nil {
			resp.Diagnostics.AddError("Unable to read DadiSpace "+d.typeName, err.Error())
			return
		}
	} else if d.descriptor.ListPath != nil {
		var rows []map[string]any
		if err := d.client.Do(ctx, http.MethodGet, d.descriptor.ListPath(project), nil, "", &rows); err != nil {
			resp.Diagnostics.AddError("Unable to read DadiSpace "+d.typeName, err.Error())
			return
		}
		for _, row := range rows {
			if idFrom(row, d.descriptor.IDFields) == id.ValueString() {
				data = row
				break
			}
		}
		if data == nil {
			resp.Diagnostics.AddError("Unable to read DadiSpace "+d.typeName, "The requested resource does not exist.")
			return
		}
	} else {
		resp.Diagnostics.AddError("Unsupported lookup", "This resource exposes neither a direct lookup nor a collection endpoint.")
		return
	}
	if d.descriptor.ReadTransform != nil {
		data = d.descriptor.ReadTransform(data)
	}
	if d.descriptor.LookupReadAugment != nil {
		if err := d.descriptor.LookupReadAugment(ctx, d.client, project, id.ValueString(), data); err != nil {
			resp.Diagnostics.AddError("Unable to read DadiSpace "+d.typeName, err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id.ValueString())...)
	if d.descriptor.ProjectScoped {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	}
	for _, item := range d.descriptor.Fields {
		if item.Name == "project_id" || item.WriteOnly {
			continue
		}
		if raw, ok := data[item.apiName()]; ok {
			value := valueFromAPI(ctx, item, raw, &resp.Diagnostics)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(item.Name), value)...)
		}
	}
}

var regionsCatalog = catalogDataSourceDescriptor{
	typeName: "regions", description: "Available DadiSpace regions.",
	path: func(string, string) string { return "/regions" },
	fields: []field{
		{Name: "code", Kind: stringField},
		{Name: "display_name", Kind: stringField},
		{Name: "location", Kind: stringField},
		{Name: "status", Kind: stringField},
		{Name: "is_default", Kind: boolField},
	},
}

var machineTypesCatalog = catalogDataSourceDescriptor{
	typeName: "machine_types", description: "Customer-facing ComputeSpace machine types in a region.", region: true,
	path: func(_ string, region string) string {
		return "/regions/" + client.Escape(region) + "/compute/machine-types"
	},
	fields: []field{
		{Name: "code", Kind: stringField},
		{Name: "display_name", Kind: stringField},
		{Name: "description", Kind: stringField},
		{Name: "vcpus", Kind: intField},
		{Name: "memory_mib", Kind: intField},
		{Name: "root_disk_gib", Kind: intField},
		{Name: "root_disk_mib", Kind: intField},
		{Name: "architecture", Kind: stringField},
		{Name: "class", Kind: stringField, Description: "Family class: `compute` (c1), `general` (m1) or `memory` (r1)."},
		{Name: "compute_class", Kind: stringField, Description: "`cloud` or `lightweight`."},
		{Name: "cpu_allocation_class", Kind: stringField},
	},
}

var imagesCatalog = catalogDataSourceDescriptor{
	typeName: "images", description: "Verified ComputeSpace operating-system images in a region.", region: true,
	path: func(_ string, region string) string {
		return "/regions/" + client.Escape(region) + "/compute/images"
	},
	fields: []field{
		{Name: "id", APIName: "uid", Kind: stringField},
		{Name: "name", Kind: stringField},
		{Name: "version", Kind: stringField},
		{Name: "distribution", Kind: stringField},
		{Name: "architecture", Kind: stringField},
		{Name: "min_disk_gib", Kind: intField},
		{Name: "min_disk_mib", Kind: intField},
		{Name: "default_disk_mib", Kind: intField},
		{Name: "compute_class", Kind: stringField, Description: "`cloud` or `lightweight`."},
		{Name: "status", Kind: stringField},
	},
}

var storageClassesCatalog = catalogDataSourceDescriptor{
	typeName: "storage_classes", description: "Managed StorageSpace classes admitted to a Project in a region.", region: true, project: true, wrappedItems: true,
	path: func(project, region string) string {
		return client.ProjectPath(project) + "/data/storage/classes?region=" + client.Escape(region)
	},
	fields: []field{
		{Name: "code", Kind: stringField},
		{Name: "display_name", Kind: stringField},
		{Name: "description", Kind: stringField},
		{Name: "min_size_gib", Kind: intField},
		{Name: "max_size_gib", Kind: intField},
		{Name: "encrypted", Kind: boolField},
		{Name: "expandable", Kind: boolField},
		{Name: "snapshots", Kind: boolField},
		{Name: "multi_attach", Kind: boolField},
		{Name: "is_default", Kind: boolField},
		{Name: "status", Kind: stringField},
	},
}

var projectsCatalog = catalogDataSourceDescriptor{
	typeName: "projects", description: "Projects visible to the current DadiSpace identity.",
	path: func(string, string) string { return client.ProjectCollectionPath() },
	fields: []field{
		{Name: "uid", Kind: stringField},
		{Name: "id", Kind: stringField},
		{Name: "name", Kind: stringField},
		{Name: "display_name", Kind: stringField},
		{Name: "description", Kind: stringField},
		{Name: "role", Kind: stringField},
	},
}

var (
	newComputeCatalogDataSource = newProvisioningCatalogDataSource(
		"compute_catalog", "Authoritative ComputeSpace provisioning contract for one Project and region.", "/compute/catalog",
	)
	newKubernetesCatalogDataSource = newProvisioningCatalogDataSource(
		"kubernetes_catalog", "Authoritative ContainerSpace provisioning contract for one Project and region.", "/kubernetes/catalog",
	)
	newDatabaseCatalogDataSource = newProvisioningCatalogDataSource(
		"database_catalog", "Authoritative DataSpace provisioning contract for one Project and region.", "/data/catalog",
	)
	newStorageCatalogDataSource = newProvisioningCatalogDataSource(
		"storage_catalog", "Authoritative StorageSpace provisioning contract for one Project and region.", "/data/storage/classes",
	)
	newNetworkCatalogDataSource = newProvisioningCatalogDataSource(
		"network_catalog", "Authoritative NetworkSpace provisioning contract for one Project and region.", "/network/catalog",
	)
	newApplicationCatalogDataSource = newProvisioningCatalogDataSource(
		"application_catalog", "Authoritative AppSpace commercial profiles and sizes (`t1.nano`, `t1.micro`, `c1.*`, `m1.*`) for one Project and region. Select `size_code` and the matching profile coordinates from `catalog_json`.", "/applications/resource-limits",
	)
	newFunctionCatalogDataSource = newProvisioningCatalogDataSource(
		"function_catalog", "Authoritative FunctionSpace runtimes and resource classes for one Project and region.", "/functions/catalog",
	)
	newLoadBalancerCatalogDataSource = newProvisioningCatalogDataSource(
		"load_balancer_catalog", "Authoritative NetworkSpace managed-traffic capabilities for one Project and region.", "/load-balancers/catalog",
	)

	newRegionsDataSource        = newCatalogDataSource(regionsCatalog)
	newMachineTypesDataSource   = newCatalogDataSource(machineTypesCatalog)
	newImagesDataSource         = newCatalogDataSource(imagesCatalog)
	newStorageClassesDataSource = newCatalogDataSource(storageClassesCatalog)
	newProjectsDataSource       = newCatalogDataSource(projectsCatalog)

	newProjectDataSource = newLookupDataSource(
		"project", "Look up an existing DadiSpace Project.", projectDescriptor,
	)
	newComputeInstanceDataSource = newLookupDataSource(
		"compute_instance", "Look up a ComputeSpace instance.", computeDescriptor,
	)
	newKubernetesClusterDataSource = newLookupDataSource(
		"kubernetes_cluster", "Look up a ContainerSpace Kubernetes cluster.", kubernetesDescriptor,
	)
	newManagedDatabaseDataSource = newLookupDataSource(
		"managed_database", "Look up a managed DataSpace database.", databaseDescriptor,
	)
	newBlockVolumeDataSource = newLookupDataSource(
		"block_volume", "Look up a managed StorageSpace volume.", volumeDescriptor,
	)
	newNetworkDataSource = newLookupDataSource(
		"network", "Look up a NetworkSpace network.", networkDescriptor,
	)
	newLoadBalancerDataSource = newLookupDataSource(
		"load_balancer", "Look up a LoadBalancerSpace endpoint.", loadBalancerDescriptor,
	)
	newApplicationDataSource = newLookupDataSource(
		"application", "Look up an AppSpace application.", applicationDescriptor,
	)
	newRouteDataSource = newLookupDataSource(
		"route", "Look up a NetworkSpace application route.", routeDescriptor,
	)
	newProjectSpaceDataSource = newLookupDataSource(
		"project_space", "Look up a Project Space configuration.", projectSpaceDescriptor,
	)
	newFunctionDataSource = newLookupDataSource(
		"function", "Look up a FunctionSpace function.", functionDescriptor,
	)
	newSecretDataSource = newLookupDataSource(
		"secret", "Look up SecuritySpace secret metadata. Secret values are never returned.", secretDescriptor,
	)
)
