// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestRouteResourceIsRegisteredWithCompleteLifecycle(t *testing.T) {
	registered := false
	for _, descriptor := range registeredResourceDescriptors() {
		if descriptor.TypeName == "route" {
			registered = true
			break
		}
	}
	if !registered {
		t.Fatal("dadispace_route is not registered")
	}
	if routeDescriptor.CreatePath("project-one", nil) != "/workspaces/project-one/network/routes" ||
		routeDescriptor.ReadPath("project-one", "route-one") != "/workspaces/project-one/network/routes/route-one" ||
		routeDescriptor.UpdatePath("project-one", "route-one", nil) != "/workspaces/project-one/network/routes/route-one" ||
		routeDescriptor.DeletePath("project-one", "route-one") != "/workspaces/project-one/network/routes/route-one" {
		t.Fatal("Route descriptor does not use the canonical customer API")
	}
	if routeDescriptor.UpdateMethod != "" && routeDescriptor.UpdateMethod != http.MethodPatch {
		t.Fatalf("Route update method = %q, want PATCH", routeDescriptor.UpdateMethod)
	}
	if strings.Join(routeDescriptor.IDFields, ",") != "uid,id" {
		t.Fatalf("Route stable identities = %v", routeDescriptor.IDFields)
	}
}

func TestRouteResourceRequestsCarryOperationScopedIdempotency(t *testing.T) {
	type requestRecord struct{ method, path, key string }
	records := make([]requestRecord, 0, 4)
	api, err := client.New("https://api.test", "token", "project-one", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.MaxRetries = 0
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		records = append(records, requestRecord{request.Method, request.URL.Path, request.Header.Get("Idempotency-Key")})
		payload := ""
		switch request.Method {
		case http.MethodPost:
			payload = `{"data":{"id":17,"uid":"route-one","application_id":"app-one","name":"public","hosts":["app.example.com"],"path":"/","tls_mode":"acme","enabled":true}}`
		case http.MethodPatch, http.MethodGet:
			payload = `{"data":{"id":17,"uid":"route-one","application_id":"app-one","name":"public","hosts":["www.example.com"],"path":"/","tls_mode":"acme","enabled":true}}`
		case http.MethodDelete:
			payload = `{"data":{"message":"route deleted"}}`
		default:
			return &http.Response{StatusCode: http.StatusMethodNotAllowed, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"message":"method not allowed"}`))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	configured := &configuredClient{Client: api, OperationTimeout: time.Second}
	values := map[string]any{
		"name": "public", "application_id": "app-one", "hosts": []any{"app.example.com"},
		"path": "/", "tls_mode": "acme", "enabled": true,
	}
	createBody, err := routeDescriptor.CreateBody(values)
	if err != nil {
		t.Fatal(err)
	}
	createKey := idempotencyKey("route-create", "project-one", "", values)
	var created map[string]any
	if err := configured.Do(context.Background(), http.MethodPost, routeDescriptor.CreatePath("project-one", values), createBody, createKey, &created); err != nil {
		t.Fatal(err)
	}
	if idFrom(created, routeDescriptor.IDFields) != "route-one" {
		t.Fatalf("create did not retain stable Route UID: %#v", created)
	}

	values["hosts"] = []any{"www.example.com"}
	updateBody, _ := routeDescriptor.UpdateBody(values)
	updateKey := idempotencyKey("route-update", "project-one", "resource-scope", values)
	if err := configured.Do(context.Background(), http.MethodPatch, routeDescriptor.UpdatePath("project-one", "route-one", values), updateBody, updateKey, nil); err != nil {
		t.Fatal(err)
	}
	managed := &managedResource{descriptor: routeDescriptor, client: configured}
	state, err := managed.refreshState(context.Background(), "project-one", "route-one")
	if err != nil || asString(state["uid"]) != "route-one" {
		t.Fatalf("Route refresh failed: state=%#v err=%v", state, err)
	}
	deleteKey := idempotencyKey("route-delete", "project-one", "resource-scope", map[string]any{"id": "route-one"})
	if err := configured.Do(context.Background(), http.MethodDelete, routeDescriptor.DeletePath("project-one", "route-one"), nil, deleteKey, nil); err != nil {
		t.Fatal(err)
	}

	if len(records) != 4 {
		t.Fatalf("Route lifecycle requests = %#v", records)
	}
	for _, record := range records {
		if record.method == http.MethodGet {
			if record.key != "" {
				t.Errorf("read carried mutation idempotency key %q", record.key)
			}
			continue
		}
		if record.key == "" {
			t.Errorf("%s %s omitted Idempotency-Key", record.method, record.path)
		}
	}
	if createKey == updateKey || updateKey == deleteKey || createKey == deleteKey {
		t.Fatal("Route lifecycle reused an idempotency identity across operations")
	}
}

func TestRouteImportUsesProjectAndStableResourceIdentity(t *testing.T) {
	ctx := context.Background()
	schema := schemaFor(ctx, routeDescriptor.Description, routeDescriptor.Fields)
	managed := &managedResource{descriptor: routeDescriptor}
	response := &resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	managed.ImportState(ctx, resource.ImportStateRequest{ID: "project-one/route-one"}, response)
	if response.Diagnostics.HasError() {
		t.Fatalf("valid Route import failed: %v", response.Diagnostics)
	}
	var project, id types.String
	response.Diagnostics.Append(response.State.GetAttribute(ctx, path.Root("project_id"), &project)...)
	response.Diagnostics.Append(response.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if response.Diagnostics.HasError() || project.ValueString() != "project-one" || id.ValueString() != "route-one" {
		t.Fatalf("Route import state project=%q id=%q diagnostics=%v", project.ValueString(), id.ValueString(), response.Diagnostics)
	}

	invalid := &resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	managed.ImportState(ctx, resource.ImportStateRequest{ID: "route-one"}, invalid)
	if !invalid.Diagnostics.HasError() {
		t.Fatal("Route import without exact Project identity was accepted")
	}
}
