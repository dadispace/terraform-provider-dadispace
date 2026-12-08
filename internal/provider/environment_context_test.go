// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func environmentTestRaw(typ tftypes.Type, values map[string]any) tftypes.Value {
	attributes := map[string]tftypes.Value{}
	for name, fieldType := range typ.(tftypes.Object).AttributeTypes {
		attributes[name] = tftypes.NewValue(fieldType, values[name])
	}
	return tftypes.NewValue(typ, attributes)
}

func TestEnvironmentOwnershipOnlyExtendsPublishedCreateContracts(t *testing.T) {
	ctx := context.Background()
	count := 0
	for _, descriptor := range registeredResourceDescriptors() {
		if !supportsEnvironmentOwnership(descriptor.TypeName) {
			continue
		}
		count++
		item := descriptorField(t, descriptor, "environment_id")
		if !item.Optional || item.Replace {
			t.Fatalf("%s ownership is required or destructive", descriptor.TypeName)
		}
		schema := schemaFor(ctx, descriptor.Description, descriptor.Fields)
		if diagnostics := schema.ValidateImplementation(ctx); diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
		input := map[string]any{"name": "example", "environment_id": "env-one", "region": "eu-west", "engine": "postgres",
			"estimate_receipt": "opaque-test-consent", "estimate_option_code": "test-option"}
		body, err := descriptor.CreateBody(input)
		if err != nil {
			t.Fatal(err)
		}
		if body["environment_id"] != "env-one" || body["region"] != "eu-west" {
			t.Fatalf("%s conflated ownership and placement: %v", descriptor.TypeName, body)
		}
		delete(input, "environment_id")
		body, err = descriptor.CreateBody(input)
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := body["environment_id"]; exists {
			t.Fatal("legacy omission gained ownership")
		}
	}
	// Networks and security groups are Project-wide (the API rejects
	// environment_id); they list allowed Environments instead.
	if count != 5 {
		t.Fatalf("unexpected Environment create scope: %d", count)
	}
}

func TestProjectWideResourcesRejectEnvironmentOwnershipAndCarryAvailability(t *testing.T) {
	for _, descriptor := range []resourceDescriptor{networkDescriptor, securityGroupDescriptor} {
		err := descriptor.ValidateConfig(map[string]any{"name": "main", "region": "eu-central-1", "environment_id": "env-one"})
		if err == nil || !strings.Contains(err.Error(), "available_environment_ids") {
			t.Fatalf("%s environment_id accepted: %v", descriptor.TypeName, err)
		}
		if err := descriptor.ValidateConfig(map[string]any{"name": "main", "region": "eu-central-1", "available_to": "selected"}); err == nil {
			t.Fatalf("%s selected availability without Environments accepted", descriptor.TypeName)
		}
		body, _ := descriptor.CreateBody(map[string]any{"name": "main", "region": "eu-central-1", "available_to": "selected", "available_environment_ids": []string{"env-one"}})
		if body["available_to"] != "selected" || body["environment_id"] != nil {
			t.Fatalf("%s create body = %#v", descriptor.TypeName, body)
		}
		if descriptor.AdditionalUpdate == nil {
			t.Fatalf("%s availability is not updated in place", descriptor.TypeName)
		}
	}
}

func TestEnvironmentPlanPreservesLegacyOwnershipWithoutReplacement(t *testing.T) {
	ctx := context.Background()
	descriptor := withEnvironmentDescriptor(databaseDescriptor)
	schema := schemaFor(ctx, descriptor.Description, descriptor.Fields)
	typ := schema.Type().TerraformType(ctx)
	for _, test := range []struct {
		name                 string
		previous, configured any
		create, reject       bool
	}{
		{"unassigned omitted", nil, nil, false, false},
		{"assigned omitted", "env-one", nil, false, false},
		{"same assignment", "env-one", "env-one", false, false},
		{"assign legacy", nil, "env-one", false, true},
		{"move assignment", "env-one", "env-two", false, true},
		{"existing unknown assignment", "env-one", tftypes.UnknownValue, false, true},
		{"legacy unknown assignment", nil, tftypes.UnknownValue, false, true},
		{"new unknown assignment", nil, tftypes.UnknownValue, true, false},
		{"new assigned", nil, "env-one", true, false},
		{"new unassigned", nil, nil, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := environmentTestRaw(typ, map[string]any{"id": "database-one", "environment_id": test.previous})
			if test.create {
				state = tftypes.NewValue(typ, nil)
			}
			plan := tfsdk.Plan{Schema: schema, Raw: environmentTestRaw(typ, map[string]any{"environment_id": test.configured})}
			config := tfsdk.Config{Schema: schema, Raw: plan.Raw}
			response := resource.ModifyPlanResponse{Plan: plan}
			(&managedResource{descriptor: descriptor}).ModifyPlan(ctx, resource.ModifyPlanRequest{
				State: tfsdk.State{Schema: schema, Raw: state}, Plan: plan, Config: config,
			}, &response)
			if response.Diagnostics.HasError() != test.reject {
				t.Fatalf("unexpected diagnostics: %v", response.Diagnostics)
			}
			if len(response.RequiresReplace) != 0 {
				t.Fatal("ownership migration requested replacement")
			}
			if test.configured == nil && !test.create {
				var actual types.String
				response.Diagnostics.Append(response.Plan.GetAttribute(ctx, path.Root("environment_id"), &actual)...)
				if (test.previous == nil && !actual.IsNull()) || (test.previous != nil && actual.ValueString() != test.previous) {
					t.Fatalf("omitted ownership changed to %v", actual)
				}
			}
		})
	}
}

func TestEnvironmentRefreshDistinguishesNullAndOmission(t *testing.T) {
	ctx := context.Background()
	descriptor := withEnvironmentDescriptor(databaseDescriptor)
	schema := schemaFor(ctx, descriptor.Description, descriptor.Fields)
	for _, test := range []struct {
		name     string
		data     map[string]any
		wantNull bool
	}{
		{"omitted", map[string]any{}, false},
		{"explicit null", map[string]any{"environment_id": nil}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := tfsdk.State{Schema: schema, Raw: environmentTestRaw(schema.Type().TerraformType(ctx),
				map[string]any{"id": "database-one", "environment_id": "env-one", "display_name": "Keep me"})}
			var diagnostics diag.Diagnostics
			test.data["display_name"] = nil
			setAPIState(ctx, &state, descriptor.Fields, test.data, false, &diagnostics)
			var environment, display types.String
			diagnostics.Append(state.GetAttribute(ctx, path.Root("environment_id"), &environment)...)
			diagnostics.Append(state.GetAttribute(ctx, path.Root("display_name"), &display)...)
			if diagnostics.HasError() || environment.IsNull() != test.wantNull || display.ValueString() != "Keep me" {
				t.Fatalf("null or omission semantics changed: %v %v %v", environment, display, diagnostics)
			}
		})
	}
}

func TestEnvironmentImportAndLegacyProtocolStateUpgrade(t *testing.T) {
	ctx := context.Background()
	schema := schemaFor(ctx, environmentDescriptor.Description, environmentDescriptor.Fields)
	imported := resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	(&managedResource{descriptor: environmentDescriptor}).ImportState(ctx, resource.ImportStateRequest{ID: "project-one/env-one"}, &imported)
	if imported.Diagnostics.HasError() {
		t.Fatal(imported.Diagnostics)
	}
	var importedID types.String
	imported.Diagnostics.Append(imported.State.GetAttribute(ctx, path.Root("id"), &importedID)...)
	if importedID.ValueString() != "env-one" {
		t.Fatal("Environment import identity changed")
	}
	server, err := testAccProtoV6ProviderFactories["dadispace"]()
	if err != nil {
		t.Fatal(err)
	}
	descriptor := withEnvironmentDescriptor(computeDescriptor)
	schema = schemaFor(ctx, descriptor.Description, descriptor.Fields)
	for _, version := range []int64{0, 1, 2} {
		raw := []byte(`{"id":"instance-one","project_id":"project-one","name":"legacy"}`)
		if version < 2 {
			raw = []byte(`{"id":"instance-one","project_id":"project-one","name":"legacy","user_data":"legacy-secret-marker"}`)
		}
		response, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
			TypeName: "dadispace_compute_instance", Version: version, RawState: &tfprotov6.RawState{JSON: raw},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, diagnostic := range response.Diagnostics {
			if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
				t.Fatalf("v%d: %s %s", version, diagnostic.Summary, diagnostic.Detail)
			}
		}
		value, err := response.UpgradedState.Unmarshal(schema.Type().TerraformType(ctx))
		if err != nil {
			t.Fatal(err)
		}
		state := tfsdk.State{Schema: schema, Raw: value}
		var id, environment, userData types.String
		if ds := state.GetAttribute(ctx, path.Root("id"), &id); ds.HasError() {
			t.Fatal(ds)
		}
		if ds := state.GetAttribute(ctx, path.Root("environment_id"), &environment); ds.HasError() {
			t.Fatal(ds)
		}
		if ds := state.GetAttribute(ctx, path.Root("user_data"), &userData); ds.HasError() {
			t.Fatal(ds)
		}
		if !userData.IsNull() {
			t.Fatal("legacy write-only secret entered upgraded state")
		}
		if id.ValueString() != "instance-one" || !environment.IsNull() {
			t.Fatalf("v%d changed identity or assigned legacy ownership", version)
		}
	}
}

func TestEnvironmentCatalogUsesIndependentPublicContext(t *testing.T) {
	ctx := context.Background()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/v1/workspaces/project-one/data/catalog" ||
			r.URL.Query().Get("region") != "eu-west" || r.URL.Query().Get("environment_id") != "env-one" {
			t.Fatalf("unexpected public catalog context: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"revision":"catalog-one","available":true,"engines":[{"engine":"postgres"}]}}`))
	}))
	defer server.Close()
	api, err := client.New(server.URL, "test-token", "project-one", "test", 0)
	if err != nil {
		t.Fatal(err)
	}
	d := newDatabaseCatalogDataSource().(*provisioningCatalogDataSource)
	d.client = &configuredClient{Client: api}
	schemaResponse := datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, &schemaResponse)
	config := tfsdk.Config{Schema: schemaResponse.Schema, Raw: environmentTestRaw(schemaResponse.Schema.Type().TerraformType(ctx),
		map[string]any{"project_id": "project-one", "region": "eu-west", "environment_id": "env-one"})}
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema,
		Raw: tftypes.NewValue(schemaResponse.Schema.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: config}, &response)
	if response.Diagnostics.HasError() || requests != 1 {
		t.Fatalf("catalog read failed: %v", response.Diagnostics)
	}
	for _, factory := range []func() datasource.DataSource{newComputeCatalogDataSource, newNetworkCatalogDataSource, newStorageCatalogDataSource} {
		other := factory().(*provisioningCatalogDataSource)
		var schema datasource.SchemaResponse
		other.Schema(ctx, datasource.SchemaRequest{}, &schema)
		if _, exists := schema.Schema.Attributes["environment_id"]; exists {
			t.Fatal("unsupported public catalog query was advertised")
		}
	}
}
