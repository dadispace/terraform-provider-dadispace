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
)

func TestAutoscalingDescriptorsUsePortableSignedApply(t *testing.T) {
	descriptors := []resourceDescriptor{
		computeLaunchTemplateDescriptor,
		computeInstanceGroupDescriptor,
		autoscalingPolicyDescriptor,
	}
	for _, descriptor := range descriptors {
		for _, field := range descriptor.Fields {
			nonPortableID := strings.HasSuffix(field.Name, "_uid") ||
				(strings.HasSuffix(field.Name, "_id") && field.Name != "project_id")
			if strings.Contains(field.Name, "receipt") || nonPortableID {
				t.Fatalf("%s exposes non-portable authority field %s", descriptor.TypeName, field.Name)
			}
		}
		if descriptor.PrepareCreate == nil || descriptor.DeleteStateHook == nil || descriptor.ValidateResponse == nil {
			t.Fatalf("%s bypasses signed declarative lifecycle", descriptor.TypeName)
		}
	}
}

func TestDeclarativeMutationPlansBeforeEffect(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		requests++
		if request.URL.Path != "/api/v1/workspaces/project-one/apply" {
			t.Fatalf("unexpected path %s", request.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"receipt":{"schema":"receipt/v1"}}}`))
	}))
	defer server.Close()
	api, err := client.New(server.URL, "token", "project-one", "test", 0)
	if err != nil {
		t.Fatal(err)
	}
	body, err := declarativeMutationBody("ComputeInstanceGroup", map[string]any{
		"project_id": "project-one", "name": "web", "launch_template": "web-template",
		"min_size": int64(1), "desired_size": int64(2), "max_size": int64(5),
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := planDeclarativeMutation(context.Background(), &configuredClient{Client: api}, body)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 1 || planned["plan_receipt"] == nil ||
		strings.Contains(asString(planned["manifests"]), "receipt") {
		t.Fatalf("signed plan was not kept server-side: requests=%d body=%#v", requests, planned)
	}
}

func TestDeclarativeExportStateRestoresPortableNames(t *testing.T) {
	state := declarativeExportState(map[string]any{"yaml": `apiVersion: cloud.dadispace.com/v1
kind: AutoscalingPolicy
metadata:
  name: web-cpu
  labels: {team: edge}
spec:
  targetKind: compute_instance_group
  target: web
  targetBPS: 6000
`})
	if state["name"] != "web-cpu" || state["target"] != "web" ||
		state["target_kind"] != "compute_instance_group" || state["target_bps"] != 6000 ||
		asStringMap(state["labels"])["team"] != "edge" {
		t.Fatalf("unexpected portable state: %#v", state)
	}
}

func TestDeclarativeApplyFailuresAreRejected(t *testing.T) {
	if err := validateDeclarativeApplyResponse(map[string]any{"failures": []any{map[string]any{"code": "failed"}}}); err == nil {
		t.Fatal("expected failed apply response to be rejected")
	}
}
