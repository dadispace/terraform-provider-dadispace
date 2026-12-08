// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const databaseReceiptFixture = "opaque-signed-consent-test-marker"

func databaseConsentInput() map[string]any {
	return map[string]any{
		"project_id": "project-one", "environment_id": "env-one", "name": "primary", "display_name": "Primary",
		"region": "eu-west", "engine": "postgres", "version": "17", "class": "fixture-class",
		"catalog_revision": "catalog-one", "instances": int64(1), "storage_gib": int64(8),
		"estimate_receipt": databaseReceiptFixture, "estimate_option_code": "fixture-option",
	}
}

func databaseDynamic(t *testing.T, typ tftypes.Type, values map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	raw := tftypes.NewValue(typ, nil)
	if values != nil {
		raw = environmentTestRaw(typ, values)
	}
	dynamic, err := tfprotov6.NewDynamicValue(typ, raw)
	if err != nil {
		t.Fatal(err)
	}
	return &dynamic
}

func databaseProtocol(t *testing.T, endpoint string) (tfprotov6.ProviderServer, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	server, err := testAccProtoV6ProviderFactories["dadispace"]()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: databaseDynamic(t, schemas.Provider.ValueType(), map[string]any{"endpoint": endpoint, "token": "fixture-token"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range configured.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("configure: %s", diagnostic.Detail)
		}
	}
	return server, schemas.ResourceSchemas["dadispace_managed_database"].ValueType()
}

func applyDatabaseFixture(t *testing.T, server tfprotov6.ProviderServer, typ tftypes.Type,
	input map[string]any) *tfprotov6.ApplyResourceChangeResponse {
	t.Helper()
	planned := map[string]any{}
	for key, value := range input {
		if key != "estimate_receipt" && key != "estimate_option_code" {
			planned[key] = value
		}
	}
	response, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "dadispace_managed_database", PriorState: databaseDynamic(t, typ, nil),
		PlannedState: databaseDynamic(t, typ, planned), Config: databaseDynamic(t, typ, input),
	})
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestDatabaseConsentIsNativeConfigOnly(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"estimate_receipt", "estimate_option_code"} {
		item := descriptorField(t, databaseDescriptor, name)
		attribute := item.attribute().(resourceschema.StringAttribute)
		if !attribute.WriteOnly || attribute.Computed || !attribute.Optional {
			t.Fatalf("%s is not an optional native write-only input", name)
		}
		if name == "estimate_receipt" && !attribute.Sensitive {
			t.Fatal("receipt is not sensitive")
		}
	}
	descriptor := withEnvironmentDescriptor(databaseDescriptor)
	schema := schemaFor(ctx, descriptor.Description, descriptor.Fields)
	if diagnostics := schema.ValidateImplementation(ctx); diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}
	diagnostics := diag.Diagnostics{}
	setAPIState(ctx, &state, descriptor.Fields, map[string]any{
		"name": "primary", "estimate_receipt": databaseReceiptFixture, "estimate_option_code": "fixture-option",
	}, true, &diagnostics)
	for _, name := range []string{"estimate_receipt", "estimate_option_code"} {
		var value types.String
		diagnostics.Append(state.GetAttribute(ctx, path.Root(name), &value)...)
		if !value.IsNull() {
			t.Fatalf("%s entered response state", name)
		}
	}
	lookup := newManagedDatabaseDataSource().(*lookupDataSource)
	var lookupSchema datasource.SchemaResponse
	lookup.Schema(ctx, datasource.SchemaRequest{}, &lookupSchema)
	if _, exists := lookupSchema.Schema.Attributes["estimate_receipt"]; exists {
		t.Fatal("lookup advertised receipt")
	}
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	imported := resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	(&managedResource{descriptor: descriptor}).ImportState(ctx, resource.ImportStateRequest{ID: "project-one/database-one"}, &imported)
	if imported.Diagnostics.HasError() {
		t.Fatal(imported.Diagnostics)
	}
	for _, name := range []string{"estimate_receipt", "estimate_option_code"} {
		var value types.String
		if ds := imported.State.GetAttribute(ctx, path.Root(name), &value); ds.HasError() {
			t.Fatal(ds)
		}
		if !value.IsNull() {
			t.Fatalf("import retained %s", name)
		}
	}
	server, err := testAccProtoV6ProviderFactories["dadispace"]()
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []int64{0, 1, 2} {
		raw := []byte(`{"id":"database-one","project_id":"project-one","name":"legacy"}`)
		if version < 2 {
			raw = []byte(`{"id":"database-one","project_id":"project-one","name":"legacy","estimate_receipt":"legacy-receipt"}`)
		}
		upgraded, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
			TypeName: "dadispace_managed_database", Version: version, RawState: &tfprotov6.RawState{JSON: raw},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, diagnostic := range upgraded.Diagnostics {
			if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
				t.Fatalf("v%d: %s", version, diagnostic.Detail)
			}
		}
		value, err := upgraded.UpgradedState.Unmarshal(schema.Type().TerraformType(ctx))
		if err != nil {
			t.Fatal(err)
		}
		var attributes map[string]tftypes.Value
		if err := value.As(&attributes); err != nil {
			t.Fatal(err)
		}
		if !attributes["estimate_receipt"].IsNull() || !attributes["estimate_option_code"].IsNull() {
			t.Fatalf("v%d retained consent", version)
		}
	}
}

func TestDatabaseConsentRequiredOnlyForNativeCreate(t *testing.T) {
	for _, missing := range []string{"estimate_receipt", "estimate_option_code"} {
		input := databaseConsentInput()
		delete(input, missing)
		if _, err := withEnvironmentDescriptor(databaseDescriptor).CreateBody(input); err == nil {
			t.Fatalf("create accepted missing %s", missing)
		}
	}
	for name, limit := range map[string]int{"estimate_receipt": 65536, "estimate_option_code": 127} {
		input := databaseConsentInput()
		input[name] = strings.Repeat("x", limit+1)
		if _, err := databaseDescriptor.CreateBody(input); err == nil {
			t.Fatalf("unbounded %s accepted", name)
		}
	}
	input := databaseConsentInput()
	body, err := withEnvironmentDescriptor(databaseDescriptor).CreateBody(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"estimate_receipt", "estimate_option_code", "environment_id", "region", "engine", "class", "version"} {
		if !reflect.DeepEqual(body[key], input[key]) {
			t.Fatalf("public field %s changed", key)
		}
	}
	if databaseDescriptor.ValidateConfig != nil || databaseDescriptor.UpdateBody != nil {
		t.Fatal("consent validation escaped into existing-resource metadata updates")
	}
}

func TestDatabaseProtocolCreateRetriesExactConsentAndRedactsState(t *testing.T) {
	var keys []string
	var bodies []map[string]any
	operations := 0
	readbacks := 0
	metadataUpdated := false
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/workspaces/project-one/data/databases":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			bodies = append(bodies, body)
			if len(keys) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"temporarily unavailable"}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"id":"operation-one","resource_id":"database-one"}}`))
		case "GET /api/v1/workspaces/project-one/operations/operation-one":
			operations++
			_, _ = w.Write([]byte(`{"data":{"status":"succeeded","resource_id":"database-one"}}`))
		case "GET /api/v1/workspaces/project-one/data/databases/database-one":
			readbacks++
			data := databaseConsentInput()
			delete(data, "project_id")
			data["uid"] = "database-one"
			data["status"] = "ready"
			if metadataUpdated {
				data["labels"] = map[string]string{"team": "database"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case "PUT /api/v1/workspaces/project-one/data/databases/database-one/resource-labels":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body) != 1 || body["labels"] == nil {
				t.Fatal("metadata update forwarded consent")
			}
			metadataUpdated = true
			_, _ = w.Write([]byte(`{"data":{}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer httpServer.Close()
	server, typ := databaseProtocol(t, httpServer.URL)
	response := applyDatabaseFixture(t, server, typ, databaseConsentInput())
	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("create: %s %s", diagnostic.Summary, diagnostic.Detail)
		}
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] || !reflect.DeepEqual(bodies[0], bodies[1]) ||
		bodies[0]["estimate_receipt"] != databaseReceiptFixture || operations != 1 || readbacks != 1 {
		t.Fatal("native retry, consent, operation or readback contract changed")
	}
	raw, err := response.NewState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var attributes map[string]tftypes.Value
	if err := raw.As(&attributes); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"estimate_receipt", "estimate_option_code"} {
		if !attributes[name].IsNull() {
			t.Fatalf("%s entered protocol state", name)
		}
	}
	if strings.Contains(string(response.Private), databaseReceiptFixture) {
		t.Fatal("receipt entered private state")
	}
	update := databaseConsentInput()
	delete(update, "estimate_receipt")
	delete(update, "estimate_option_code")
	update["id"], update["status"] = "database-one", "ready"
	update["labels"] = map[string]tftypes.Value{"team": tftypes.NewValue(tftypes.String, "database")}
	updated, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "dadispace_managed_database", PriorState: response.NewState, PlannedPrivate: response.Private,
		PlannedState: databaseDynamic(t, typ, update), Config: databaseDynamic(t, typ, update),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range updated.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("update without receipt: %s", diagnostic.Detail)
		}
	}
	if !metadataUpdated || readbacks != 2 || len(keys) != 2 {
		t.Fatal("metadata update required consent or recreated the database")
	}
}

func TestDatabaseProtocolRejectsStaleAndUnauthorizedConsentWithoutExposure(t *testing.T) {
	for _, code := range []int{http.StatusConflict, http.StatusForbidden, http.StatusBadRequest} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			requests := 0
			httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/workspaces/project-one/data/databases" {
					t.Errorf("unexpected request during rejected consent: %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "refresh the approved estimate; echoed receipt " + databaseReceiptFixture})
			}))
			defer httpServer.Close()
			server, typ := databaseProtocol(t, httpServer.URL)
			response := applyDatabaseFixture(t, server, typ, databaseConsentInput())
			foundError := false
			for _, diagnostic := range response.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
					foundError = true
				}
				if strings.Contains(diagnostic.Summary+diagnostic.Detail, databaseReceiptFixture) {
					t.Fatal("receipt escaped through diagnostics")
				}
			}
			if !foundError || requests != 1 {
				t.Fatal("rejected consent retried or bypassed public authority")
			}
		})
	}
}

func TestDatabaseMissingConsentHasNoHTTPMutation(t *testing.T) {
	requests := 0
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.WriteHeader(500) }))
	defer httpServer.Close()
	server, typ := databaseProtocol(t, httpServer.URL)
	input := databaseConsentInput()
	delete(input, "estimate_receipt")
	response := applyDatabaseFixture(t, server, typ, input)
	if len(response.Diagnostics) == 0 || requests != 0 {
		t.Fatal("missing consent reached the API")
	}
}
