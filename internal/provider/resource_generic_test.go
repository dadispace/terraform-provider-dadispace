// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return fn(request) }

func descriptorField(t *testing.T, descriptor resourceDescriptor, name string) field {
	t.Helper()
	for _, item := range descriptor.Fields {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("%s descriptor has no %q field", descriptor.TypeName, name)
	return field{}
}

func TestConfiguredSecretsUseNativeWriteOnlyStateProtection(t *testing.T) {
	t.Parallel()

	for name, item := range map[string]field{
		"compute user_data": descriptorField(t, computeDescriptor, "user_data"),
		"secret value":      descriptorField(t, secretDescriptor, "value"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if !item.nativeWriteOnly() {
				t.Fatalf("%s should be eligible for native write-only state protection", item.Name)
			}
			switch attribute := item.attribute().(type) {
			case resourceschema.StringAttribute:
				if !attribute.WriteOnly {
					t.Fatalf("%s is not marked write-only in the Terraform schema", item.Name)
				}
			case resourceschema.Int64Attribute:
				if !attribute.WriteOnly {
					t.Fatalf("%s is not marked write-only in the Terraform schema", item.Name)
				}
			default:
				t.Fatalf("unexpected schema attribute type %T", attribute)
			}
		})
	}
}

func TestCurrentSchemasValidateAtVersionTwo(t *testing.T) {
	t.Parallel()

	for _, descriptor := range []resourceDescriptor{computeDescriptor, secretDescriptor} {
		current := schemaFor(context.Background(), descriptor.Description, descriptor.Fields)
		if current.Version != 2 {
			t.Fatalf("%s schema version = %d, want 2", descriptor.TypeName, current.Version)
		}
		if diagnostics := current.ValidateImplementation(context.Background()); diagnostics.HasError() {
			t.Fatalf("%s schema is invalid: %v", descriptor.TypeName, diagnostics)
		}
		resource := &managedResource{descriptor: descriptor}
		upgraders := resource.UpgradeState(context.Background())
		if _, ok := upgraders[0]; !ok {
			t.Fatalf("%s has no version 0 upgrader", descriptor.TypeName)
		}
		if _, ok := upgraders[1]; !ok {
			t.Fatalf("%s has no version 1 upgrader", descriptor.TypeName)
		}
	}
}

func TestProjectCreateResolvesConfiguredOrganization(t *testing.T) {
	t.Parallel()

	api, err := client.New("https://api.dadispace.cloud", "test-token", "", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	configured := &configuredClient{Client: api, DefaultOrganization: "17"}
	body := map[string]any{}
	organization, ok := organizationFromValues(configured, body, &testDiagnostics{t: t})
	if !ok || organization != "17" {
		t.Fatalf("organization = %q, ok=%v, want 17", organization, ok)
	}
}

func TestProjectUsesCanonicalOrganizationScopedLifecycle(t *testing.T) {
	t.Parallel()
	if !projectDescriptor.OrganizationScoped || projectDescriptor.ProjectScoped {
		t.Fatal("Project must be organization scoped")
	}
	if got := projectDescriptor.CreatePath("org-1", nil); got != "/organizations/org-1/projects/apply" {
		t.Fatalf("create path = %q", got)
	}
	if got := projectDescriptor.ReadPath("org-1", "project-1"); got != "/organizations/org-1/projects/project-1/manifest" {
		t.Fatalf("read path = %q", got)
	}
	if projectDescriptor.DeleteStateHook == nil || projectDescriptor.PrepareCreate == nil || projectDescriptor.PrepareUpdate == nil {
		t.Fatal("canonical Project plan/apply/delete hooks are incomplete")
	}
}

type testDiagnostics struct{ t *testing.T }

func (d *testDiagnostics) AddError(summary, detail string) { d.t.Fatalf("%s: %s", summary, detail) }

func TestOptionalImmutableDefaultsUsePriorStateBeforeReplacementPlanning(t *testing.T) {
	t.Parallel()

	item := descriptorField(t, loadBalancerDescriptor, "network_id")
	attribute, ok := item.attribute().(resourceschema.StringAttribute)
	if !ok {
		t.Fatalf("unexpected network_id schema attribute type %T", item.attribute())
	}
	if len(attribute.PlanModifiers) != 2 {
		t.Fatalf("network_id plan modifiers = %d, want state preservation then replacement", len(attribute.PlanModifiers))
	}
	if got := fmt.Sprintf("%T", attribute.PlanModifiers[0]); !strings.Contains(got, "useStateForUnknownModifier") {
		t.Fatalf("first network_id plan modifier = %s, want UseStateForUnknown", got)
	}
	if got := fmt.Sprintf("%T", attribute.PlanModifiers[1]); !strings.Contains(got, "requiresReplaceIfModifier") {
		t.Fatalf("second network_id plan modifier = %s, want RequiresReplace", got)
	}
}

func TestIdempotencyKeyIsDeterministicAndOperationScoped(t *testing.T) {
	t.Parallel()

	first := map[string]any{
		"name":   "vm-one",
		"labels": map[string]any{"team": "cloud", "tier": "api"},
		"secret": "do-not-leak",
	}
	sameDifferentOrder := map[string]any{
		"secret": "do-not-leak",
		"labels": map[string]any{"tier": "api", "team": "cloud"},
		"name":   "vm-one",
	}
	key := idempotencyKey("compute-create", "project-one", "", first)
	if got := idempotencyKey("compute-create", "project-one", "", sameDifferentOrder); got != key {
		t.Fatalf("equivalent requests produced different keys: %q != %q", got, key)
	}
	if len(key) != 67 || !strings.HasPrefix(key, "tf-") {
		t.Fatalf("unexpected idempotency key format %q", key)
	}
	if strings.Contains(key, "do-not-leak") {
		t.Fatal("idempotency key leaked a sensitive input")
	}
	for name, candidate := range map[string]string{
		"operation": idempotencyKey("compute-update", "project-one", "", first),
		"project":   idempotencyKey("compute-create", "project-two", "", first),
		"scope":     idempotencyKey("compute-create", "project-one", "resource-two", first),
		"values":    idempotencyKey("compute-create", "project-one", "", map[string]any{"name": "vm-two"}),
	} {
		if candidate == key {
			t.Fatalf("changing %s did not change the idempotency key", name)
		}
	}
}

type fakePrivateState struct {
	value []byte
	diags diag.Diagnostics
}

func (f fakePrivateState) GetKey(context.Context, string) ([]byte, diag.Diagnostics) {
	return f.value, f.diags
}

func TestPrivateResourceScopeIsDurableWithSafeFallback(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	encoded, err := json.Marshal("private-scope")
	if err != nil {
		t.Fatal(err)
	}
	var diagnostics diag.Diagnostics
	if got := privateResourceScope(ctx, fakePrivateState{value: encoded}, "public-id", &diagnostics); got != "private-scope" {
		t.Fatalf("scope = %q, want private-scope", got)
	}
	if diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}

	diagnostics = nil
	if got := privateResourceScope(ctx, fakePrivateState{value: []byte(`not-json`)}, "public-id", &diagnostics); got != "public-id" {
		t.Fatalf("fallback scope = %q, want public-id", got)
	}
	if len(diagnostics.Warnings()) != 1 {
		t.Fatalf("expected one corruption warning, got %v", diagnostics)
	}
}

func TestApplicationMutationsHaveDeclarativeDeploymentHooks(t *testing.T) {
	t.Parallel()

	if applicationDescriptor.PostCreate == nil {
		t.Fatal("application create does not deploy desired state")
	}
	if applicationDescriptor.PostUpdate == nil {
		t.Fatal("application update does not deploy desired state")
	}
}

func TestDomainDescriptorUsesDomainSpaceLifecycleWithoutInventedGovernance(t *testing.T) {
	t.Parallel()

	if domainDescriptor.CreatePath("project-one", nil) != "/workspaces/project-one/network/domains" {
		t.Fatalf("unexpected Domain create path %q", domainDescriptor.CreatePath("project-one", nil))
	}
	if domainDescriptor.UpdateMethod != http.MethodPatch {
		t.Fatalf("Domain update method = %s, want PATCH", domainDescriptor.UpdateMethod)
	}
	body, err := domainDescriptor.CreateBody(map[string]any{
		"name": "apps.example.com", "tls_mode": "acme", "wildcard": true,
		"verified": true, "challenge_value": "must-not-be-sent",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 3 || body["name"] != "apps.example.com" || body["tls_mode"] != "acme" || body["wildcard"] != true {
		t.Fatalf("unexpected Domain create body %#v", body)
	}
	if _, exists := body["verified"]; exists {
		t.Fatalf("Domain create body leaked provider-owned verification state: %#v", body)
	}
	for _, unsupported := range []string{"labels", "deletion_protection"} {
		for _, item := range domainDescriptor.Fields {
			if item.Name == unsupported {
				t.Fatalf("Domain descriptor advertises unsupported %s", unsupported)
			}
		}
	}
}

func TestDNSRecordDescriptorUsesFlatProjectLifecycle(t *testing.T) {
	if got := dnsRecordDescriptor.CreatePath("project-one", nil); got != "/workspaces/project-one/network/dns-records" {
		t.Fatalf("create path = %q", got)
	}
	if got := dnsRecordDescriptor.ReadPath("project-one", "17"); got != "/workspaces/project-one/network/dns-records/17" {
		t.Fatalf("read path = %q", got)
	}
	if dnsRecordDescriptor.UpdateMethod != http.MethodPut {
		t.Fatalf("update method = %q", dnsRecordDescriptor.UpdateMethod)
	}
	body, err := dnsRecordDescriptor.CreateBody(map[string]any{"resource_name": "api-record", "domain_id": 7, "name": "api", "type": "A", "value": "192.0.2.10", "ttl_seconds": 300, "provider_token": "must-not-pass"})
	if err != nil {
		t.Fatal(err)
	}
	if _, exposed := body["provider_token"]; exposed || body["name"] != "api" || len(body) != 5 {
		t.Fatalf("unsafe body: %#v", body)
	}
	if _, exposed := body["resource_name"]; exposed {
		t.Fatalf("InfraSpace identity leaked into DNS provider request: %#v", body)
	}
}

func TestDomainDescriptorUsesVersionedCustomerCRUD(t *testing.T) {
	t.Parallel()

	requests := make(chan string, 8)
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		defer func() { _ = request.Body.Close() }()
		requests <- request.Method + " " + request.URL.Path
		response.Header().Set("Content-Type", "application/json")
		writeDomain := func(name, tls string, wildcard bool) {
			_, _ = fmt.Fprintf(response, `{"data":{"id":17,"name":%q,"tls_mode":%q,"wildcard":%t,"verified":false,"challenge_host":"_dadispace.%s","challenge_value":"verify-token","automated":false,"restricted":false}}`, name, tls, wildcard, name)
		}
		switch request.Method + " " + request.URL.Path {
		case "POST /api/v1/workspaces/project-one/network/domains":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode create: %v", err)
			}
			if len(body) != 3 || body["name"] != "apps.example.com" || body["verified"] != nil {
				t.Errorf("unexpected Domain create body %#v", body)
			}
			response.WriteHeader(http.StatusCreated)
			writeDomain("apps.example.com", "acme", true)
		case "GET /api/v1/workspaces/project-one/network/domains/17":
			if deleted {
				response.WriteHeader(http.StatusNotFound)
				_, _ = response.Write([]byte(`{"message":"domain not found"}`))
				return
			}
			writeDomain("apps.example.com", "custom", false)
		case "PATCH /api/v1/workspaces/project-one/network/domains/17":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode update: %v", err)
			}
			if body["tls_mode"] != "custom" || body["wildcard"] != false {
				t.Errorf("unexpected Domain update body %#v", body)
			}
			writeDomain("apps.example.com", "custom", false)
		case "DELETE /api/v1/workspaces/project-one/network/domains/17":
			deleted = true
			_, _ = response.Write([]byte(`{"data":{"message":"domain deleted"}}`))
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			response.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	api, err := client.New(server.URL, "test-token", "", "provider-test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.PollInterval = time.Millisecond
	configured := &configuredClient{Client: api}
	createBody, _ := domainDescriptor.CreateBody(map[string]any{"name": "apps.example.com", "tls_mode": "acme", "wildcard": true})
	var created map[string]any
	if err := configured.Do(context.Background(), http.MethodPost, domainDescriptor.CreatePath("project-one", createBody), createBody, "stable-domain-create", &created); err != nil {
		t.Fatal(err)
	}
	if client.StringID(created["id"]) != "17" {
		t.Fatalf("unexpected created Domain %#v", created)
	}
	updateBody, _ := domainDescriptor.UpdateBody(map[string]any{"name": "apps.example.com", "tls_mode": "custom", "wildcard": false, "verified": true})
	if err := configured.Do(context.Background(), domainDescriptor.UpdateMethod, domainDescriptor.UpdatePath("project-one", "17", updateBody), updateBody, "stable-domain-update", nil); err != nil {
		t.Fatal(err)
	}
	resource := &managedResource{descriptor: domainDescriptor, client: configured}
	state, err := resource.refreshState(context.Background(), "project-one", "17")
	if err != nil || state["tls_mode"] != "custom" || state["verified"] != false || state["challenge_value"] != "verify-token" {
		t.Fatalf("Domain refresh failed: state=%#v err=%v", state, err)
	}
	if err := configured.Do(context.Background(), http.MethodDelete, domainDescriptor.DeletePath("project-one", "17"), nil, "stable-domain-delete", nil); err != nil {
		t.Fatal(err)
	}
	if err := configured.WaitDeleted(context.Background(), domainDescriptor.ReadPath("project-one", "17")); err != nil {
		t.Fatal(err)
	}

	close(requests)
	seen := map[string]bool{}
	for request := range requests {
		seen[request] = true
	}
	for _, expected := range []string{
		"POST /api/v1/workspaces/project-one/network/domains",
		"PATCH /api/v1/workspaces/project-one/network/domains/17",
		"GET /api/v1/workspaces/project-one/network/domains/17",
		"DELETE /api/v1/workspaces/project-one/network/domains/17",
	} {
		if !seen[expected] {
			t.Errorf("Domain CRUD lifecycle omitted %q; saw %#v", expected, seen)
		}
	}
}

func TestRegionalResourcesCarryAuthoritativeCatalogAndGovernance(t *testing.T) {
	t.Parallel()

	for _, descriptor := range []resourceDescriptor{
		computeDescriptor,
		kubernetesDescriptor,
		databaseDescriptor,
		volumeDescriptor,
		networkDescriptor,
	} {
		catalog := descriptorField(t, descriptor, "catalog_revision")
		if !catalog.Required {
			t.Errorf("%s catalog_revision is not required", descriptor.TypeName)
		}
		_ = descriptorField(t, descriptor, "labels")
		_ = descriptorField(t, descriptor, "deletion_protection")
		if descriptor.AdditionalCreate == nil || descriptor.AdditionalUpdate == nil {
			t.Errorf("%s does not reconcile workload governance", descriptor.TypeName)
		}
		body, err := descriptor.CreateBody(map[string]any{
			"name": "resource-one", "display_name": "Resource one", "region": "eu-central-1",
			"catalog_revision": "catalog-sha", "labels": map[string]any{"team": "cloud"},
			"deletion_protection": true, "estimate_receipt": "opaque-test-consent", "estimate_option_code": "test-option",
		})
		if err != nil {
			t.Fatalf("%s create body: %v", descriptor.TypeName, err)
		}
		if body["catalog_revision"] != "catalog-sha" {
			t.Errorf("%s omitted catalog_revision from create request: %#v", descriptor.TypeName, body)
		}
	}
}

func TestBlockVolumeRestoreUsesStableSnapshotIdentityWithoutProviderHandle(t *testing.T) {
	t.Parallel()
	field := descriptorField(t, volumeDescriptor, "source_snapshot_id")
	if !field.Optional || !field.Replace {
		t.Fatalf("source_snapshot_id must be optional and replacement-only: %+v", field)
	}
	body, err := volumeDescriptor.CreateBody(map[string]any{
		"name": "recovered-data", "display_name": "Recovered data", "region": "eu-central-1",
		"catalog_revision": "catalog-sha", "storage_class": "balanced", "size_gib": int64(8),
		"source_snapshot_id": "snapshot-uid-1", "provider_id": "must-not-cross-boundary",
	})
	if err != nil {
		t.Fatal(err)
	}
	if body["source_snapshot_id"] != "snapshot-uid-1" {
		t.Fatalf("restore source omitted from create body: %#v", body)
	}
	if _, exposed := body["provider_id"]; exposed {
		t.Fatalf("private snapshot provider handle crossed Terraform boundary: %#v", body)
	}
	api, err := client.New("https://api.example.test", "test-token", "", "provider-test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/workspaces/project-one/storage/volumes/volume-1" {
			t.Errorf("unexpected refresh request %s %s", request.Method, request.URL.Path)
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody, Request: request}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"data":{"uid":"volume-1","name":"recovered-data","region":"eu-central-1","storage_class":"balanced","size_gib":8,"source_snapshot_id":"snapshot-uid-1","status":"available"}}`)), Request: request}, nil
	})
	state, err := (&managedResource{descriptor: volumeDescriptor, client: &configuredClient{Client: api}}).refreshState(context.Background(), "project-one", "volume-1")
	if err != nil || state["source_snapshot_id"] != "snapshot-uid-1" {
		t.Fatalf("import/refresh lost stable restore source: state=%#v err=%v", state, err)
	}
}

func TestVolumeSnapshotDescriptorUsesTenantScopedCompositeIdentity(t *testing.T) {
	t.Parallel()
	volumeField := descriptorField(t, volumeSnapshotDescriptor, "volume_id")
	if !volumeField.Required || !volumeField.Replace {
		t.Fatalf("volume_id must be required and replacement-only: %+v", volumeField)
	}
	if !volumeSnapshotDescriptor.Async || !volumeSnapshotDescriptor.DeleteAsync {
		t.Fatal("volume snapshot lifecycle must wait for durable create/delete operations")
	}
	values := map[string]any{
		"volume_id": "volume-1", "name": "before-upgrade", "display_name": "Before upgrade",
		"provider_id": "must-not-cross-boundary", "region": "eu-central-1",
	}
	if path := volumeSnapshotDescriptor.CreatePath("project-one", values); path != "/workspaces/project-one/storage/volumes/volume-1/snapshots" {
		t.Fatalf("unexpected snapshot create path %q", path)
	}
	id, err := volumeSnapshotDescriptor.CanonicalID("snapshot-1", values)
	if err != nil || id != "volume-1/snapshot-1" {
		t.Fatalf("canonical snapshot identity = %q, err=%v", id, err)
	}
	for verb, path := range map[string]string{
		"read":   volumeSnapshotDescriptor.ReadPath("project-one", id),
		"delete": volumeSnapshotDescriptor.DeletePath("project-one", id),
	} {
		if path != "/workspaces/project-one/storage/volumes/volume-1/snapshots/snapshot-1" {
			t.Fatalf("unexpected snapshot %s path %q", verb, path)
		}
	}
	for _, invalid := range []string{"", "snapshot-1", "volume-1/", "/snapshot-1", "volume-1/snapshot-1/provider", " volume-1/snapshot-1", "volume-1/snapshot-1 "} {
		if err := volumeSnapshotDescriptor.ValidateID(invalid); err == nil {
			t.Errorf("invalid snapshot identity %q was accepted", invalid)
		}
	}
	body, err := volumeSnapshotDescriptor.CreateBody(values)
	if err != nil {
		t.Fatal(err)
	}
	if body["name"] != "before-upgrade" || body["display_name"] != "Before upgrade" {
		t.Fatalf("snapshot request lost customer fields: %#v", body)
	}
	for _, forbidden := range []string{"volume_id", "provider_id", "region"} {
		if _, exposed := body[forbidden]; exposed {
			t.Fatalf("snapshot request exposed %s: %#v", forbidden, body)
		}
	}
}

func TestVolumeSnapshotCompositeIdentityIsImportable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	schema := schemaFor(ctx, volumeSnapshotDescriptor.Description, volumeSnapshotDescriptor.Fields)
	managed := &managedResource{descriptor: volumeSnapshotDescriptor}
	response := &resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	managed.ImportState(ctx, resource.ImportStateRequest{ID: "project-one/volume-1/snapshot-1"}, response)
	if response.Diagnostics.HasError() {
		t.Fatalf("valid snapshot import failed: %v", response.Diagnostics)
	}
	var project, id types.String
	response.Diagnostics.Append(response.State.GetAttribute(ctx, path.Root("project_id"), &project)...)
	response.Diagnostics.Append(response.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if response.Diagnostics.HasError() || project.ValueString() != "project-one" || id.ValueString() != "volume-1/snapshot-1" {
		t.Fatalf("snapshot import state project=%q id=%q diagnostics=%v", project.ValueString(), id.ValueString(), response.Diagnostics)
	}

	invalid := &resource.ImportStateResponse{State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}}
	managed.ImportState(ctx, resource.ImportStateRequest{ID: "project-one/snapshot-1"}, invalid)
	if !invalid.Diagnostics.HasError() {
		t.Fatal("snapshot import without exact parent volume was accepted")
	}
}

func TestSubnetDescriptorUsesFlatLifecycleAndSendsOnlyCustomerIntent(t *testing.T) {
	t.Parallel()
	createValues := map[string]any{"network_id": "network-1", "name": "application", "display_name": "Application", "region": "eu-central-1", "ipv4_cidr": "10.40.10.0/24", "catalog_revision": strings.Repeat("a", 64), "labels": map[string]any{"tier": "web"}, "deletion_protection": true, "zone": "must-not-send", "public": true}
	if path := subnetDescriptor.CreatePath("project-one", createValues); path != "/workspaces/project-one/network/networks/network-1/subnets" {
		t.Fatalf("unexpected create path %q", path)
	}
	if path := subnetDescriptor.ReadPath("project-one", "subnet-1"); path != "/workspaces/project-one/network/subnets/subnet-1" {
		t.Fatalf("unexpected read path %q", path)
	}
	if subnetDescriptor.UpdateMethod != http.MethodPut || subnetDescriptor.UpdatePath("project-one", "subnet-1", nil) != "/workspaces/project-one/network/subnets/subnet-1" {
		t.Fatal("Subnet update is not on the stable flat resource route")
	}
	body, err := subnetDescriptor.CreateBody(createValues)
	if err != nil {
		t.Fatal(err)
	}
	if public, ok := body["public"].(bool); !ok || !public {
		t.Fatalf("public subnet intent was not sent: %#v", body)
	}
	for _, output := range []string{"network_id", "zone", "ipv6_cidr", "status"} {
		if _, exists := body[output]; exists {
			t.Fatalf("create body leaked non-body/provider field %q: %#v", output, body)
		}
	}
	update, err := subnetDescriptor.UpdateBody(map[string]any{"name": "frontend", "display_name": "Frontend", "labels": map[string]any{"tier": "edge"}, "deletion_protection": false, "region": "other", "ipv4_cidr": "10.0.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if len(update) != 4 || update["region"] != nil || update["ipv4_cidr"] != nil {
		t.Fatalf("unexpected immutable Subnet update body %#v", update)
	}
}

func TestNetworkPolicyDescriptorsRoundTripCanonicalAPIBodies(t *testing.T) {
	t.Parallel()

	rules := []any{map[string]any{
		"id": "https-from-edge", "direction": "ingress", "protocol": "tcp",
		"from_port": int64(443), "to_port": int64(443), "source_group_id": "edge-group",
	}}
	securityValues := map[string]any{
		"name": "web-tier", "display_name": "Web tier", "description": "HTTPS from edge",
		"region": "eu-central-1", "catalog_revision": strings.Repeat("a", 64),
		"rules": rules, "labels": map[string]any{"tier": "web"}, "deletion_protection": true,
	}
	for operation, build := range map[string]func(map[string]any) (map[string]any, error){
		"create": securityGroupDescriptor.CreateBody,
		"update": securityGroupDescriptor.UpdateBody,
	} {
		body, err := build(securityValues)
		if err != nil {
			t.Fatalf("security group %s body: %v", operation, err)
		}
		if body["rules"] == nil || body["catalog_revision"] != strings.Repeat("a", 64) || body["deletion_protection"] != true {
			t.Fatalf("security group %s loses canonical intent: %#v", operation, body)
		}
	}

	routes := []any{map[string]any{
		"id": "default-egress", "destination": "0.0.0.0/0",
		"target_type": "internet_gateway", "target_id": "internet-one",
	}}
	routeValues := map[string]any{
		"network_id": "network-one", "name": "public", "display_name": "Public routes",
		"region": "eu-central-1", "catalog_revision": strings.Repeat("b", 64),
		"routes": routes, "subnet_ids": []any{"subnet-one"},
		"labels": map[string]any{"exposure": "public"}, "deletion_protection": true,
		"desired_generation": int64(7),
	}
	createBody, err := routeTableDescriptor.CreateBody(routeValues)
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := createBody["desired_generation"]; leaked {
		t.Fatalf("route table create leaked read-only generation: %#v", createBody)
	}
	updateBody, err := routeTableDescriptor.UpdateBody(routeValues)
	if err != nil {
		t.Fatal(err)
	}
	if updateBody["expected_generation"] != int64(7) || updateBody["routes"] == nil || updateBody["subnet_ids"] == nil {
		t.Fatalf("route table update loses canonical intent or generation fence: %#v", updateBody)
	}

	apiState := map[string]any{"routes": []any{
		map[string]any{"id": "local", "destination": "10.0.0.0/16", "is_system": true},
		map[string]any{"id": "default-egress", "destination": "0.0.0.0/0", "is_system": false},
	}}
	transformed := routeTableDescriptor.ReadTransform(apiState)
	got, ok := transformed["routes"].([]any)
	if !ok || len(got) != 1 || got[0].(map[string]any)["id"] != "default-egress" {
		t.Fatalf("route table read exposed provider-owned routes: %#v", transformed)
	}
}

func TestPrivateConnectivityDescriptorsUseCanonicalBodies(t *testing.T) {
	t.Parallel()
	serviceValues := map[string]any{
		"name": "database-service", "display_name": "Database service", "region": "eu-central-1",
		"backend_load_balancer_id": "lb-private", "port_mappings": []any{map[string]any{"protocol": "tcp", "frontend_port": int64(5432), "backend_port": int64(5432)}},
		"acceptance_required": true, "allowed_consumers": []any{map[string]any{"type": "organization", "id": "org-acme"}},
		"labels": map[string]string{"tier": "data"}, "deletion_protection": true,
	}
	serviceBody, err := endpointServiceDescriptor.CreateBody(serviceValues)
	if err != nil {
		t.Fatal(err)
	}
	if serviceBody["backend_load_balancer_id"] != "lb-private" || serviceBody["port_mappings"] == nil || serviceBody["allowed_consumers"] == nil {
		t.Fatalf("EndpointService body lost canonical connectivity intent: %#v", serviceBody)
	}
	if endpointServiceDescriptor.CreatePath("project-one", nil) != "/workspaces/project-one/network/endpoint-services" || endpointServiceDescriptor.ReadPath("project-one", "service-one") != "/workspaces/project-one/network/endpoint-services/service-one" {
		t.Fatal("EndpointService descriptor does not use the stable resource routes")
	}
	if endpointServiceDescriptor.UpdateMethod != http.MethodPut || endpointServiceDescriptor.UpdatePath("project-one", "service-one", nil) != "/workspaces/project-one/network/endpoint-services/service-one" {
		t.Fatal("EndpointService governance update is not one atomic resource request")
	}

	endpointValues := map[string]any{
		"name": "database-client", "endpoint_service_id": "service-one", "region": "eu-central-1",
		"vpc_id": "network-one", "subnet_id": "subnet-one", "requested_ipv4": "auto",
		"private_dns_enabled": true, "security_group_ids": []string{"sg-one"},
		"labels": map[string]string{"consumer": "app"}, "deletion_protection": true,
	}
	endpointBody, err := privateEndpointDescriptor.CreateBody(endpointValues)
	if err != nil {
		t.Fatal(err)
	}
	if endpointBody["private_ipv4"] != "auto" || endpointBody["requested_ipv4"] != nil || endpointBody["private_ipv4"] == nil || endpointBody["security_group_ids"] == nil {
		t.Fatalf("PrivateEndpoint body did not translate requested address intent: %#v", endpointBody)
	}
	for _, providerOutput := range []string{"endpoint_hostname", "service_hostname", "producer_region"} {
		if _, exists := endpointBody[providerOutput]; exists {
			t.Fatalf("PrivateEndpoint create leaked provider output %q: %#v", providerOutput, endpointBody)
		}
	}
	if privateEndpointDescriptor.UpdateMethod != http.MethodPut || privateEndpointDescriptor.UpdatePath("project-one", "endpoint-one", nil) != "/workspaces/project-one/network/private-endpoints/endpoint-one" {
		t.Fatal("PrivateEndpoint governance update is not one atomic resource request")
	}
}

func TestNetworkPolicyDescriptorsExposeValidatedVersionedSchemas(t *testing.T) {
	t.Parallel()
	for _, descriptor := range []resourceDescriptor{securityGroupDescriptor, routeTableDescriptor} {
		schema := schemaFor(context.Background(), descriptor.Description, descriptor.Fields)
		if diagnostics := schema.ValidateImplementation(context.Background()); diagnostics.HasError() {
			t.Fatalf("%s schema is invalid: %v", descriptor.TypeName, diagnostics)
		}
		if !descriptor.Async || !descriptor.DeleteAsync {
			t.Errorf("%s does not wait for durable operations", descriptor.TypeName)
		}
		if descriptor.UpdateMethod != http.MethodPut {
			t.Errorf("%s update method = %q, want PUT", descriptor.TypeName, descriptor.UpdateMethod)
		}
		for _, field := range []string{"catalog_revision", "labels", "deletion_protection"} {
			_ = descriptorField(t, descriptor, field)
		}
	}
	project := "project-one"
	if got := securityGroupDescriptor.CreatePath(project, nil); got != "/workspaces/project-one/network/security-groups" {
		t.Errorf("security group create path = %q", got)
	}
	if got := routeTableDescriptor.ReadPath(project, "routes-one"); got != "/workspaces/project-one/network/route-tables/routes-one" {
		t.Errorf("route table read path = %q", got)
	}
}

func TestNetworkPolicyDescriptorsUseVersionedCustomerAPI(t *testing.T) {
	t.Parallel()

	requests := make(chan string, 12)
	securityDeleted := false
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		defer func() { _ = request.Body.Close() }()
		requests <- request.Method + " " + request.URL.Path
		response.Header().Set("Content-Type", "application/json")
		decodeBody := func() map[string]any {
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode %s request: %v", request.URL.Path, err)
			}
			return body
		}
		switch request.Method + " " + request.URL.Path {
		case "POST /api/v1/workspaces/project-one/network/security-groups":
			body := decodeBody()
			if body["catalog_revision"] != strings.Repeat("a", 64) || body["name"] != "web-tier" {
				t.Errorf("security group request lost desired state: %#v", body)
			}
			response.WriteHeader(http.StatusAccepted)
			_, _ = response.Write([]byte(`{"data":{"id":"security-create","resource_id":"security-one","status":"queued"}}`))
		case "GET /api/v1/workspaces/project-one/operations/security-create":
			_, _ = response.Write([]byte(`{"data":{"id":"security-create","resource_id":"security-one","status":"succeeded"}}`))
		case "GET /api/v1/workspaces/project-one/network/security-groups/security-one":
			if securityDeleted {
				response.WriteHeader(http.StatusNotFound)
				_, _ = response.Write([]byte(`{"message":"security group not found"}`))
				return
			}
			_, _ = response.Write([]byte(`{"data":{"id":"security-one","name":"web-tier","region":"eu-central-1","status":"ready","rules":[],"labels":{"tier":"web"},"deletion_protection":true,"desired_generation":1,"observed_generation":1}}`))
		case "PUT /api/v1/workspaces/project-one/network/route-tables/routes-one":
			body := decodeBody()
			if body["expected_generation"] != float64(7) || body["network_id"] != "network-one" {
				t.Errorf("route table request lost generation fence: %#v", body)
			}
			response.WriteHeader(http.StatusAccepted)
			_, _ = response.Write([]byte(`{"data":{"id":"route-update","resource_id":"routes-one","status":"queued"}}`))
		case "GET /api/v1/workspaces/project-one/operations/route-update":
			_, _ = response.Write([]byte(`{"data":{"id":"route-update","resource_id":"routes-one","status":"succeeded"}}`))
		case "GET /api/v1/workspaces/project-one/network/route-tables/routes-one":
			_, _ = response.Write([]byte(`{"data":{"id":"routes-one","network_id":"network-one","name":"private","region":"eu-central-1","status":"ready","routes":[{"id":"local","destination":"10.0.0.0/16","is_system":true},{"id":"egress","destination":"0.0.0.0/0","target_type":"internet_gateway","target_id":"internet-one","is_system":false}],"subnet_ids":[],"desired_generation":8,"observed_generation":8}}`))
		case "DELETE /api/v1/workspaces/project-one/network/security-groups/security-one":
			securityDeleted = true
			response.WriteHeader(http.StatusAccepted)
			_, _ = response.Write([]byte(`{"data":{"id":"security-delete","resource_id":"security-one","status":"queued"}}`))
		case "GET /api/v1/workspaces/project-one/operations/security-delete":
			_, _ = response.Write([]byte(`{"data":{"id":"security-delete","resource_id":"security-one","status":"succeeded"}}`))
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			response.WriteHeader(http.StatusNotFound)
			_, _ = response.Write([]byte(`{"message":"not found"}`))
		}
	}))
	t.Cleanup(server.Close)

	api, err := client.New(server.URL, "test-token", "", "provider-test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.PollInterval = time.Millisecond
	configured := &configuredClient{Client: api}
	securityBody, _ := securityGroupDescriptor.CreateBody(map[string]any{
		"name": "web-tier", "region": "eu-central-1", "catalog_revision": strings.Repeat("a", 64),
	})
	var securityOperation client.Operation
	if err := configured.Do(context.Background(), http.MethodPost, securityGroupDescriptor.CreatePath("project-one", securityBody), securityBody, "stable-security-create", &securityOperation); err != nil {
		t.Fatal(err)
	}
	securityID, err := configured.WaitOperation(context.Background(), "project-one", securityOperation)
	if err != nil {
		t.Fatal(err)
	}
	if securityID != "security-one" {
		t.Fatalf("unexpected security group operation: %#v", securityOperation)
	}
	securityResource := &managedResource{descriptor: securityGroupDescriptor, client: configured}
	securityState, err := securityResource.refreshState(context.Background(), "project-one", securityID)
	if err != nil || securityState["name"] != "web-tier" || securityState["deletion_protection"] != true {
		t.Fatalf("security group read-state failed: state=%#v err=%v", securityState, err)
	}
	routeBody, _ := routeTableDescriptor.UpdateBody(map[string]any{
		"network_id": "network-one", "name": "public", "region": "eu-central-1",
		"catalog_revision": strings.Repeat("b", 64), "desired_generation": int64(7),
	})
	var routeOperation client.Operation
	if err := configured.Do(context.Background(), routeTableDescriptor.UpdateMethod, routeTableDescriptor.UpdatePath("project-one", "routes-one", routeBody), routeBody, "stable-route-update", &routeOperation); err != nil {
		t.Fatal(err)
	}
	if _, err := configured.WaitOperation(context.Background(), "project-one", routeOperation); err != nil {
		t.Fatal(err)
	}
	routeResource := &managedResource{descriptor: routeTableDescriptor, client: configured}
	routeState, err := routeResource.refreshState(context.Background(), "project-one", "routes-one")
	routes, _ := routeState["routes"].([]any)
	if err != nil || len(routes) != 1 || routes[0].(map[string]any)["id"] != "egress" {
		t.Fatalf("route table read-state did not filter provider routes: state=%#v err=%v", routeState, err)
	}
	var deleteOperation client.Operation
	if err := configured.Do(context.Background(), http.MethodDelete, securityGroupDescriptor.DeletePath("project-one", securityID), nil, "stable-security-delete", &deleteOperation); err != nil {
		t.Fatal(err)
	}
	if _, err := configured.WaitOperation(context.Background(), "project-one", deleteOperation); err != nil {
		t.Fatal(err)
	}
	if err := configured.WaitDeleted(context.Background(), securityGroupDescriptor.ReadPath("project-one", securityID)); err != nil {
		t.Fatal(err)
	}
	close(requests)
	seen := map[string]bool{}
	for request := range requests {
		seen[request] = true
	}
	for _, expected := range []string{
		"POST /api/v1/workspaces/project-one/network/security-groups",
		"GET /api/v1/workspaces/project-one/network/security-groups/security-one",
		"PUT /api/v1/workspaces/project-one/network/route-tables/routes-one",
		"GET /api/v1/workspaces/project-one/network/route-tables/routes-one",
		"DELETE /api/v1/workspaces/project-one/network/security-groups/security-one",
	} {
		if !seen[expected] {
			t.Errorf("CRUD lifecycle omitted %q; saw %#v", expected, seen)
		}
	}
}

func TestWorkloadGovernanceUsesDedicatedIdempotentEndpoints(t *testing.T) {
	t.Parallel()

	requests := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		requests <- request.Method + " " + request.URL.Path + " " + request.Header.Get("Idempotency-Key")
		response.Header().Set("Content-Type", "application/json")
		_, _ = response.Write([]byte(`{"data":{"uid":"vm-one"}}`))
	}))
	defer server.Close()
	api, err := client.New(server.URL, "test-token", "", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"labels": map[string]any{"team": "cloud"}, "deletion_protection": true}
	if err := reconcileWorkloadGovernance("/compute/instances")(context.Background(), &configuredClient{Client: api}, "project-one", "vm-one", values, "stable"); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"PUT /api/v1/workspaces/project-one/compute/instances/vm-one/resource-labels stable-labels",
		"PUT /api/v1/workspaces/project-one/compute/instances/vm-one/protection stable-protection",
	} {
		select {
		case got := <-requests:
			if got != expected {
				t.Fatalf("request = %q, want %q", got, expected)
			}
		default:
			t.Fatalf("missing request %q", expected)
		}
	}
}

func TestLoadBalancerUsesCustomerRevisionName(t *testing.T) {
	t.Parallel()

	body, err := loadBalancerDescriptor.UpdateBody(map[string]any{
		"desired_generation": int64(7), "listeners": []any{}, "target_groups": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if body["expected_revision"] != int64(7) {
		t.Fatalf("expected_revision = %#v, want 7", body["expected_revision"])
	}
	if _, leaked := body["expected_generation"]; leaked {
		t.Fatalf("provider leaked internal expected_generation: %#v", body)
	}
}

func TestDeployApplicationUsesManagedEndpointAndIdempotencyKey(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		if request.URL.Path != "/api/v1/workspaces/project-one/applications/app-one/deploy" {
			t.Errorf("path = %s", request.URL.Path)
		}
		var deployBody map[string]any
		_ = json.NewDecoder(request.Body).Decode(&deployBody)
		if deployBody["estimate_receipt"] != "signed-receipt" || deployBody["estimate_option_code"] != "payg" {
			t.Errorf("deploy did not forward estimate consent: %#v", deployBody)
		}
		if request.Header.Get("Idempotency-Key") != "stable-deploy-key" {
			t.Errorf("idempotency key = %q", request.Header.Get("Idempotency-Key"))
		}
		response.Header().Set("Content-Type", "application/json")
		response.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(response).Encode(map[string]any{
			"data": map[string]any{
				"id":          "operation-one",
				"resource_id": "app-one",
				"status":      "queued",
			},
		})
	}))
	t.Cleanup(server.Close)

	api, err := client.New(server.URL, "test-token", "", "provider-test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := deployApplication(
		context.Background(),
		&configuredClient{Client: api, OperationTimeout: time.Second},
		"project-one",
		"app-one",
		"stable-deploy-key",
		map[string]any{"estimate_receipt": "signed-receipt", "estimate_option_code": "payg"},
	)
	if err != nil {
		t.Fatalf("deploy application: %v", err)
	}
	if operation.ID != "operation-one" || operation.ResourceID != "app-one" {
		t.Fatalf("unexpected deployment operation: %#v", operation)
	}
}
