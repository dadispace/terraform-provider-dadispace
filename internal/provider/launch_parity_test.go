// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"gopkg.in/yaml.v3"
)

func TestLaunchDescriptorsUseCanonicalValidation(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	valid := map[string]struct {
		descriptor resourceDescriptor
		values     map[string]any
	}{
		"project":          {projectDescriptor, map[string]any{"name": "production", "display_name": "Production", "initial_network_region": "eu-central-1"}},
		"application":      {applicationDescriptor, map[string]any{"name": "api", "region": "eu-central-1", "source_type": "image", "image": "registry.example/api", "tag": "2026.08", "digest": digest, "replicas": int64(2), "ports": []map[string]any{{"container_port": int64(8080), "protocol": "tcp", "scheme": "http"}}, "secret_bindings": []map[string]any{{"environment": "API_TOKEN", "secret": "api-token"}}}},
		"network":          {networkDescriptor, map[string]any{"name": "private", "region": "eu-central-1", "address_allocation": "custom", "ipv4_cidr": "10.42.0.0/16"}},
		"secret":           {secretDescriptor, map[string]any{"name": "api-token", "value": "write-only"}},
		"generated secret": {secretDescriptor, map[string]any{"name": "generated-token", "generate": true, "length": int64(32)}},
	}
	for name, fixture := range valid {
		if fixture.descriptor.ValidateConfig == nil {
			t.Fatalf("%s has no canonical validator", name)
		}
		if err := fixture.descriptor.ValidateConfig(fixture.values); err != nil {
			t.Fatalf("valid %s rejected: %v", name, err)
		}
	}

	invalid := []struct {
		descriptor resourceDescriptor
		values     map[string]any
	}{
		{projectDescriptor, map[string]any{"name": "Production", "display_name": "Production"}},
		{applicationDescriptor, map[string]any{"name": "api", "source_type": "image", "image": "api", "digest": "latest", "replicas": int64(1)}},
		{applicationDescriptor, map[string]any{"name": "api", "source_type": "image", "image": "api", "replicas": int64(1), "secret_bindings": []map[string]any{{"environment": "TOKEN", "secret": "api-token"}, {"environment": "TOKEN", "secret": "other"}}}},
		{networkDescriptor, map[string]any{"name": "private", "region": "eu-central-1", "address_allocation": "automatic", "ipv4_cidr": "10.42.0.0/16"}},
		{secretDescriptor, map[string]any{"name": "api-token"}},
		{secretDescriptor, map[string]any{"name": "api-token", "value": "write-only", "generate": true, "length": int64(32)}},
	}
	for index, fixture := range invalid {
		if err := fixture.descriptor.ValidateConfig(fixture.values); err == nil {
			t.Fatalf("invalid launch fixture %d accepted", index)
		}
	}
}

func TestApplicationSecretBindingFailsBeforeMutationWhenDependencyIsMissing(t *testing.T) {
	api, err := client.New("https://api.test", "token", "project-one", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	mutated := false
	api.MaxRetries = 0
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		payload := `{"data":[]}`
		switch request.URL.Path {
		case "/api/v1/workspaces/project-one/applications/app-one":
			payload = `{"data":{"name":"api"}}`
		case "/api/v1/workspaces/project-one/apply/export":
			payload = `{"data":{"yaml":"apiVersion: cloud.dadispace.com/v1\nkind: Application\nmetadata: {name: api}\nspec: {image: api}\n"}}`
		case "/api/v1/workspaces/project-one/secrets":
			payload = `{"data":[]}`
		default:
			mutated = request.Method != http.MethodGet
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	err = reconcileApplicationEnvironment(context.Background(), &configuredClient{Client: api}, "project-one", "app-one", nil, nil, []map[string]any{{"environment": "API_TOKEN", "secret": "missing"}}, "stable-key")
	if err == nil || !strings.Contains(err.Error(), "missing Project Secret") || mutated {
		t.Fatalf("missing dependency was not rejected before mutation: err=%v mutated=%v", err, mutated)
	}
}

func TestApplicationEnvironmentReconciliationIsExactAndDeterministic(t *testing.T) {
	api, err := client.New("https://api.test", "token", "project-one", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.MaxRetries = 0
	mutations := []string{}
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		payload := `{"data":{}}`
		switch request.Method + " " + request.URL.Path {
		case "GET /api/v1/workspaces/project-one/applications/app-one":
			payload = `{"data":{"name":"api"}}`
		case "GET /api/v1/workspaces/project-one/apply/export":
			payload = `{"data":{"yaml":"apiVersion: cloud.dadispace.com/v1\nkind: Application\nmetadata: {name: api}\nspec:\n  image: api\n  env: {KEEP: same, OLD: stale, INLINE: ''}\n  secretEnv: [INLINE]\n  secretBindings: [{environment: API_TOKEN, secret: old-token}]\n"}}`
		case "GET /api/v1/workspaces/project-one/secrets":
			payload = `{"data":[{"name":"new-token"}]}`
		default:
			entry := request.Method + " " + request.URL.Path
			if request.Method == http.MethodPut {
				var body map[string]any
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				entry += fmt.Sprintf(" %s=%s secret=%v", body["key"], body["value"], body["is_secret"])
			}
			mutations = append(mutations, entry)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	err = reconcileApplicationEnvironment(context.Background(), &configuredClient{Client: api}, "project-one", "app-one", map[string]string{"KEEP": "same", "NEW": "fresh"}, map[string]string{"INLINE": "write-only"}, []map[string]any{{"environment": "API_TOKEN", "secret": "new-token"}}, "stable-key")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"DELETE /api/v1/workspaces/project-one/applications/app-one/env/API_TOKEN",
		"DELETE /api/v1/workspaces/project-one/applications/app-one/env/INLINE",
		"DELETE /api/v1/workspaces/project-one/applications/app-one/env/OLD",
		"PUT /api/v1/workspaces/project-one/applications/app-one/env API_TOKEN=${{ secrets.new-token }} secret=true",
		"PUT /api/v1/workspaces/project-one/applications/app-one/env INLINE=write-only secret=true",
		"PUT /api/v1/workspaces/project-one/applications/app-one/env NEW=fresh secret=false",
	}
	if !slices.Equal(mutations, want) {
		t.Fatalf("environment reconciliation drifted:\n got: %#v\nwant: %#v", mutations, want)
	}
}

func TestProjectBootstrapRequestUsesCanonicalManifest(t *testing.T) {
	values := map[string]any{
		"organization_id": "org-1", "id": "project-uid", "name": "production",
		"display_name": "Production", "description": "Customer workloads",
		"create_default_network": true, "initial_network_region": "eu-central-1",
	}
	body := projectBootstrapBody(values, false)
	if body["dry_run"] != false || body["delete"] != false || body["_organization_id"] != "org-1" {
		t.Fatalf("bootstrap envelope drifted: %#v", body)
	}
	var document projectBootstrapManifest
	if err := yaml.Unmarshal([]byte(asString(body["manifest"])), &document); err != nil {
		t.Fatal(err)
	}
	if document.APIVersion != "cloud.dadispace.com/v1" || document.Kind != "Project" || document.Metadata.UID != "project-uid" || document.Metadata.Name != "production" || document.Spec.DisplayName != "Production" || !document.Spec.DefaultNetwork.Enabled || document.Spec.DefaultNetwork.Region != "eu-central-1" {
		t.Fatalf("canonical Project manifest drifted: %#v", document)
	}
	deleted := projectBootstrapBody(values, true)
	if deleted["delete"] != true || !strings.Contains(asString(deleted["manifest"]), "uid: project-uid") {
		t.Fatalf("delete does not carry exact canonical identity: %#v", deleted)
	}
}

func TestProjectBootstrapDefaultNetworkIntent(t *testing.T) {
	defaulted := map[string]any{"name": "production", "display_name": "Production", "initial_network_region": "eu-central-1"}
	manifest, err := projectManifest(defaulted)
	if err != nil {
		t.Fatal(err)
	}
	var document projectBootstrapManifest
	if err := yaml.Unmarshal([]byte(manifest), &document); err != nil {
		t.Fatal(err)
	}
	if !document.Spec.DefaultNetwork.Enabled || document.Spec.DefaultNetwork.Region != "eu-central-1" {
		t.Fatalf("omitted create_default_network did not default on: %#v", document.Spec.DefaultNetwork)
	}

	disabled := map[string]any{"name": "tools", "display_name": "Tools", "create_default_network": false}
	manifest, err = projectManifest(disabled)
	if err != nil {
		t.Fatal(err)
	}
	document = projectBootstrapManifest{}
	if err := yaml.Unmarshal([]byte(manifest), &document); err != nil {
		t.Fatal(err)
	}
	if document.Spec.DefaultNetwork.Enabled || document.Spec.DefaultNetwork.Region != "" {
		t.Fatalf("explicit opt-out gained regional intent: %#v", document.Spec.DefaultNetwork)
	}
	if err := projectDescriptor.ValidateConfig(map[string]any{"name": "invalid", "display_name": "Invalid"}); err == nil || !strings.Contains(err.Error(), "initial_network_region") {
		t.Fatalf("default-on Project without region was accepted: %v", err)
	}
	if err := projectDescriptor.ValidateConfig(map[string]any{"name": "invalid", "display_name": "Invalid", "create_default_network": false, "initial_network_region": "eu-central-1"}); err == nil || !strings.Contains(err.Error(), "requires create_default_network=true") {
		t.Fatalf("disabled Project with regional intent was accepted: %v", err)
	}
}

func TestProjectBootstrapAcceptsBoundedLegacyRegionAlias(t *testing.T) {
	base := map[string]any{
		"name": "production", "display_name": "Production", "create_default_network": true,
	}
	legacy := maps.Clone(base)
	legacy["default_region"] = "eu-central-1"
	current := maps.Clone(base)
	current["initial_network_region"] = "eu-central-1"
	legacyManifest, err := projectManifest(legacy)
	if err != nil {
		t.Fatal(err)
	}
	currentManifest, err := projectManifest(current)
	if err != nil {
		t.Fatal(err)
	}
	if legacyManifest != currentManifest {
		t.Fatalf("legacy and current region fields produce different intent:\nlegacy:\n%s\ncurrent:\n%s", legacyManifest, currentManifest)
	}
	conflict := maps.Clone(current)
	conflict["default_region"] = "eu-west-1"
	if _, err := projectManifest(conflict); err == nil || !strings.Contains(err.Error(), "conflicting initial_network_region and default_region") {
		t.Fatalf("conflicting region aliases were accepted: %v", err)
	}
}

func TestProjectDescriptorHasNoLegacyWorkspaceMutation(t *testing.T) {
	paths := []string{
		projectDescriptor.CreatePath("org-1", nil),
		projectDescriptor.UpdatePath("org-1", "project-1", nil),
		projectDescriptor.ReadPath("org-1", "project-1"),
	}
	for _, path := range paths {
		if strings.HasPrefix(path, "/workspaces") {
			t.Fatalf("Project lifecycle still reaches legacy workspace CRUD: %s", path)
		}
	}
	if projectDescriptor.DeletePath != nil || projectDescriptor.DeleteHook != nil || projectDescriptor.DeleteStateHook == nil {
		t.Fatal("Project deletion is not exclusively owned by canonical bootstrap apply")
	}
}

func TestProjectBootstrapResultAndManifestRoundTrip(t *testing.T) {
	project := map[string]any{"uid": "project-uid", "name": "production", "display_name": "Production"}
	result := projectBootstrapResult(map[string]any{"plan": map[string]any{}, "project": project})
	if fmt.Sprint(result["uid"]) != "project-uid" {
		t.Fatalf("effect response did not select canonical Project: %#v", result)
	}
	manifest, err := projectManifest(map[string]any{"id": "project-uid", "name": "production", "display_name": "Production", "description": "Customer workloads"})
	if err != nil {
		t.Fatal(err)
	}
	state := projectManifestState(map[string]any{"mode": "portable", "yaml": manifest})
	if state["uid"] != "project-uid" || state["name"] != "production" || state["display_name"] != "Production" {
		t.Fatalf("canonical manifest refresh drifted: %#v", state)
	}
	if _, leaked := state["create_default_network"]; leaked {
		t.Fatalf("create-only bootstrap action was reconstructed from live/provider output: %#v", state)
	}
}

func TestApplicationCanonicalStateContainsReferencesNotSecretValues(t *testing.T) {
	fields := map[string]field{}
	for _, item := range applicationDescriptor.Fields {
		fields[item.Name] = item
	}
	bindings, ok := fields["secret_bindings"]
	if !ok || bindings.Sensitive || bindings.WriteOnly || bindings.Kind != objectListField {
		t.Fatalf("secret binding reference schema drifted: %#v", bindings)
	}
	if _, value := fields["secret_value"]; value {
		t.Fatal("application schema exposed secret plaintext")
	}
	secretEnvironment, ok := fields["secret_environment"]
	if !ok || !secretEnvironment.Sensitive || !secretEnvironment.WriteOnly || secretEnvironment.Kind != stringMapField {
		t.Fatalf("write-only secret environment schema drifted: %#v", secretEnvironment)
	}
	if digest, ok := fields["digest"]; !ok || digest.Computed {
		t.Fatalf("immutable revision selector missing from desired state: %#v", digest)
	}
}

func TestApplicationDigestBodyKeepsPortableImageAndProvenance(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	body, err := applicationDescriptor.CreateBody(map[string]any{"image": "registry.example/api", "tag": "2026.08", "digest": digest})
	if err != nil {
		t.Fatal(err)
	}
	if body["image"] != "registry.example/api@"+digest || body["tag"] != "2026.08" {
		t.Fatalf("canonical revision mapping drifted: %#v", body)
	}
	if _, leaked := body["digest"]; leaked {
		t.Fatalf("provider-only digest field leaked into API body: %#v", body)
	}
}

func TestGeneratedSecretBodyContainsIntentWithoutMaterial(t *testing.T) {
	body, err := secretDescriptor.CreateBody(map[string]any{"name": "generated-token", "generate": true, "length": int64(48)})
	if err != nil {
		t.Fatal(err)
	}
	if body["generate"] != true || body["length"] != int64(48) {
		t.Fatalf("generated secret intent drifted: %#v", body)
	}
	if _, exists := body["value"]; exists {
		t.Fatalf("generated secret body contains value: %#v", body)
	}
}

func TestApplicationCreateCarriesAuthoritativeCapacityPriceProfile(t *testing.T) {
	values := map[string]any{
		"name": "api", "display_name": "API", "region": "eu-central-1", "source_type": "image", "image": "registry.example/api", "replicas": int64(2),
		"profile_code": "general-1", "profile_revision": int64(7), "profile_digest": strings.Repeat("a", 64),
	}
	body, err := applicationDescriptor.CreateBody(values)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"profile_code", "profile_revision", "profile_digest"} {
		if body[field] != values[field] {
			t.Fatalf("authoritative price/capacity coordinate %s missing: %#v", field, body)
		}
	}
	update, err := applicationDescriptor.UpdateBody(values)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"profile_code", "profile_revision", "profile_digest"} {
		if update[field] != values[field] {
			t.Fatalf("update omitted authoritative price/capacity coordinate %s: %#v", field, update)
		}
	}
}

func TestProjectDryRunCarriesAValidIdempotencyKey(t *testing.T) {
	var key string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("Idempotency-Key")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"success":true,"data":{"plan":{}}}`))
	}))
	t.Cleanup(server.Close)
	api, err := client.New(server.URL, "token", "", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planProjectBootstrap(context.Background(), &configuredClient{Client: api}, map[string]any{"manifest": "kind: Project", "_organization_id": "org-1"}); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-Za-z0-9._:-]{8,128}$`).MatchString(key) || body["dry_run"] != true {
		t.Fatalf("dry run key=%q body=%#v", key, body)
	}
	if key != projectPlanKey("kind: Project") || key == projectPlanKey("kind: Other") {
		t.Fatal("dry-run key must be deterministic per manifest")
	}
}

func TestApplicationExportAcceptsDocumentAndProjectBundle(t *testing.T) {
	single := "apiVersion: cloud.dadispace.com/v1\nkind: Application\nmetadata:\n  name: storefront\nspec:\n  image: registry.example/app\n"
	bundle := "apiVersion: cloud.dadispace.com/v1\nkind: Project\nmetadata:\n  name: exported-resources\nspec:\n  resources:\n    - apiVersion: cloud.dadispace.com/v1\n      kind: Secret\n      metadata:\n        name: storefront\n    - apiVersion: cloud.dadispace.com/v1\n      kind: Application\n      metadata:\n        name: storefront\n      spec:\n        image: registry.example/app\n        env:\n          A: b\n"
	for name, encoded := range map[string]string{"document": single, "bundle": bundle} {
		document, err := applicationFromExport(encoded, "storefront")
		if err != nil || document.Kind != "Application" || document.Spec.Image != "registry.example/app" {
			t.Fatalf("%s: %#v %v", name, document, err)
		}
	}
	if _, err := applicationFromExport(strings.Replace(bundle, "kind: Application", "kind: Function", 1), "storefront"); err == nil {
		t.Fatal("bundle without the Application was accepted")
	}
}
