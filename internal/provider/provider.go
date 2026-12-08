// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.ProviderWithEphemeralResources = (*dadiSpaceProvider)(nil)

type dadiSpaceProvider struct {
	version string
	commit  string
}

type providerModel struct {
	Endpoint                types.String `tfsdk:"endpoint"`
	Token                   types.String `tfsdk:"token"`
	DefaultOrganization     types.String `tfsdk:"default_organization"`
	DefaultProject          types.String `tfsdk:"default_project"`
	RequestTimeoutSeconds   types.Int64  `tfsdk:"request_timeout_seconds"`
	OperationTimeoutSeconds types.Int64  `tfsdk:"operation_timeout_seconds"`
}

type positiveInt64Validator struct{}

func (positiveInt64Validator) Description(context.Context) string {
	return "must be greater than zero"
}
func (positiveInt64Validator) MarkdownDescription(ctx context.Context) string {
	return positiveInt64Validator{}.Description(ctx)
}
func (positiveInt64Validator) ValidateInt64(_ context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	if !req.ConfigValue.IsNull() && !req.ConfigValue.IsUnknown() && req.ConfigValue.ValueInt64() <= 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timeout", "Timeout values must be greater than zero.")
	}
}

func New(version string) func() provider.Provider {
	return NewBuild(version, "unknown")
}

// NewBuild creates a provider factory carrying immutable release provenance.
// The commit is sent only in the provider user-agent for support correlation;
// resource state and customer API payloads remain independent of build data.
func NewBuild(version, commit string) func() provider.Provider {
	return func() provider.Provider {
		return &dadiSpaceProvider{version: version, commit: commit}
	}
}

func (p *dadiSpaceProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "dadispace"
	resp.Version = p.version
}

func (p *dadiSpaceProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "**Beta (0.x, pre-1.0).** Manage DadiSpace customer cloud resources. Regional infrastructure drivers remain private to platform engineers.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "DadiSpace control-plane URL. May also be set with `DADISPACE_ENDPOINT`.",
			},
			"token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "DadiSpace personal or service-account token. May also be set with `DADISPACE_TOKEN`.",
			},
			"default_project": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Default Project ID or UID used when a resource omits `project_id`.",
			},
			"default_organization": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Default Organization ID or UID used when a Project omits `organization_id`. May also be set with `DADISPACE_ORGANIZATION`.",
			},
			"request_timeout_seconds": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "HTTP request timeout. Defaults to 30 seconds.",
				Validators:          []validator.Int64{positiveInt64Validator{}},
			},
			"operation_timeout_seconds": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Maximum wait for asynchronous cloud operations. Defaults to 30 minutes.",
				Validators:          []validator.Int64{positiveInt64Validator{}},
			},
		},
	}
}

func valueOrEnv(value types.String, env string) string {
	if !value.IsNull() && !value.IsUnknown() {
		return value.ValueString()
	}
	return os.Getenv(env)
}

func intOr(value types.Int64, fallback int64) int64 {
	if value.IsNull() || value.IsUnknown() || value.ValueInt64() == 0 {
		return fallback
	}
	return value.ValueInt64()
}

func (p *dadiSpaceProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Unknown DadiSpace endpoint",
			"The endpoint must be known while configuring the provider. Set a literal value or DADISPACE_ENDPOINT.",
		)
	}
	if config.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("token"),
			"Unknown DadiSpace API token",
			"The API token must be known while configuring the provider. Set a literal value or DADISPACE_TOKEN.",
		)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint := valueOrEnv(config.Endpoint, "DADISPACE_ENDPOINT")
	token := valueOrEnv(config.Token, "DADISPACE_TOKEN")
	defaultProject := valueOrEnv(config.DefaultProject, "DADISPACE_PROJECT")
	defaultOrganization := valueOrEnv(config.DefaultOrganization, "DADISPACE_ORGANIZATION")
	requestTimeout := time.Duration(intOr(config.RequestTimeoutSeconds, 30)) * time.Second
	operationTimeout := time.Duration(intOr(config.OperationTimeoutSeconds, 1800)) * time.Second
	userAgent := fmt.Sprintf("terraform-provider-dadispace/%s", p.version)
	if p.commit != "" && p.commit != "unknown" {
		userAgent += " commit/" + p.commit
	}
	api, err := client.New(endpoint, token, defaultProject, userAgent, requestTimeout)
	if err != nil {
		resp.Diagnostics.AddError("Invalid DadiSpace provider configuration", err.Error())
		return
	}
	configured := &configuredClient{Client: api, OperationTimeout: operationTimeout, DefaultOrganization: defaultOrganization}
	resp.DataSourceData = configured
	resp.ResourceData = configured
	resp.EphemeralResourceData = configured
}

// EphemeralResources exposes short-lived values that must never be persisted,
// such as signed price consent.
func (p *dadiSpaceProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{newEstimateEphemeralResource}
}

func (p *dadiSpaceProvider) Resources(context.Context) []func() resource.Resource {
	descriptors := registeredResourceDescriptors()
	resources := make([]func() resource.Resource, 0, len(descriptors))
	for _, descriptor := range descriptors {
		resources = append(resources, newManagedResource(descriptor))
	}
	return resources
}

func (p *dadiSpaceProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newComputeCatalogDataSource,
		newKubernetesCatalogDataSource,
		newDatabaseCatalogDataSource,
		newStorageCatalogDataSource,
		newNetworkCatalogDataSource,
		newLoadBalancerCatalogDataSource,
		newFunctionCatalogDataSource,
		newApplicationCatalogDataSource,
		newRegionsDataSource,
		newMachineTypesDataSource,
		newImagesDataSource,
		newStorageClassesDataSource,
		newProjectsDataSource,
		newProjectDataSource,
		newEnvironmentDataSource,
		newComputeInstanceDataSource,
		newKubernetesClusterDataSource,
		newManagedDatabaseDataSource,
		newBlockVolumeDataSource,
		newNetworkDataSource,
		newLoadBalancerDataSource,
		newApplicationDataSource,
		newRouteDataSource,
		newProjectSpaceDataSource,
		newSecretDataSource,
		newFunctionDataSource,
	}
}

func configureClient(data any, diagnostics *diag.Diagnostics) *configuredClient {
	if data == nil {
		return nil
	}
	api, ok := data.(*configuredClient)
	if !ok {
		diagnostics.AddError("Unexpected provider configuration", fmt.Sprintf("Expected *configuredClient, got %T", data))
		return nil
	}
	return api
}

type configuredClient struct {
	*client.Client
	OperationTimeout    time.Duration
	DefaultOrganization string
}
