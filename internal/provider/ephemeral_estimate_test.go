// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func openEstimate(t *testing.T, maximum string, amountMicros int64) (*ephemeral.OpenResponse, map[string]any) {
	t.Helper()
	api, err := client.New("https://api.test", "token", "project-one", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.MaxRetries = 0
	var sent map[string]any
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		payload := ""
		switch request.Method + " " + request.URL.Path {
		case "GET /api/v1/workspaces/project-one":
			payload = `{"data":{"id":514,"organization_id":7}}`
		case "POST /api/v1/organizations/7/billing/estimates":
			_ = json.NewDecoder(request.Body).Decode(&sent)
			raw, _ := json.Marshal(map[string]any{"data": map[string]any{"available": true, "orderable": true, "monthly_amount_micros": amountMicros,
				"consent": map[string]any{"receipt": "signed-receipt", "option_code": "payg", "expires_at": "2026-12-08T10:00:00Z"}}})
			payload = string(raw)
		default:
			t.Error("unexpected request", request.Method, request.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	resource := &estimateEphemeralResource{api: &configuredClient{Client: api}}
	var schemaResponse ephemeral.SchemaResponse
	resource.Schema(context.Background(), ephemeral.SchemaRequest{}, &schemaResponse)
	typ := schemaResponse.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	itemType := typ.AttributeTypes["items"].(tftypes.List).ElementType.(tftypes.Object)
	str := func(value string) tftypes.Value { return tftypes.NewValue(tftypes.String, value) }
	null := tftypes.NewValue(tftypes.String, nil)
	item := tftypes.NewValue(itemType, map[string]tftypes.Value{
		"resource_kind": str("instance"), "offering_code": str("lightweight-compute-1"), "count": tftypes.NewValue(tftypes.Number, 1),
		"engine": null, "class_code": null, "deployment_mode": null, "topology_role": null,
	})
	config := tftypes.NewValue(typ, map[string]tftypes.Value{
		"project_id": null, "region": str("eu-central-1"), "space": str("computespace"),
		"items": tftypes.NewValue(typ.AttributeTypes["items"], []tftypes.Value{item}), "option_code": null,
		"max_monthly_eur": str(maximum), "receipt": null, "selected_option_code": null, "monthly_amount_eur": null, "expires_at": null,
	})
	response := &ephemeral.OpenResponse{Result: tfsdk.EphemeralResultData{Schema: schemaResponse.Schema, Raw: tftypes.NewValue(typ, nil)}}
	resource.Open(context.Background(), ephemeral.OpenRequest{Config: tfsdk.Config{Schema: schemaResponse.Schema, Raw: config}}, response)
	return response, sent
}

// Terraform must obtain a signed price consent without persisting it, and
// refuse prices above the caller's ceiling (provider audit LA-02).
func TestEstimateEphemeralResourceReturnsConsentWithinCeiling(t *testing.T) {
	response, sent := openEstimate(t, "5", 4_200_000)
	if response.Diagnostics.HasError() {
		t.Fatal(response.Diagnostics)
	}
	if sent["project_id"] != float64(514) || sent["space"] != "computespace" || sent["region"] != "eu-central-1" {
		t.Fatalf("estimate request %#v", sent)
	}
	var model estimateModel
	response.Diagnostics.Append(response.Result.Get(context.Background(), &model)...)
	if model.Receipt.ValueString() != "signed-receipt" || model.SelectedOptionCode.ValueString() != "payg" ||
		model.MonthlyAmountEUR.ValueString() != "4.200000" || model.ExpiresAt.ValueString() != "2026-12-08T10:00:00Z" {
		t.Fatalf("estimate result %#v", model)
	}
}

func TestEstimateEphemeralResourceRefusesPriceAboveCeiling(t *testing.T) {
	response, _ := openEstimate(t, "4.19", 4_200_000)
	if !response.Diagnostics.HasError() || !strings.Contains(response.Diagnostics.Errors()[0].Detail(), "exceeds max_monthly_eur") {
		t.Fatalf("ceiling not enforced: %v", response.Diagnostics)
	}
	if strings.Contains(response.Diagnostics.Errors()[0].Detail(), "signed-receipt") {
		t.Fatal("receipt leaked into diagnostics")
	}
}

func TestEurosToMicros(t *testing.T) {
	for input, want := range map[string]int64{"0": 0, "5": 5_000_000, "4.19": 4_190_000, "0.000001": 1} {
		if got, err := eurosToMicros(input); err != nil || got != want {
			t.Fatalf("%s = %d, %v", input, got, err)
		}
	}
	for _, bad := range []string{"", "-1", "1.", "1.1234567", "abc", "+1"} {
		if _, err := eurosToMicros(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestPricedResourcesCarryWriteOnlyEstimateConsent(t *testing.T) {
	for _, descriptor := range []resourceDescriptor{computeDescriptor, kubernetesDescriptor, volumeDescriptor, loadBalancerDescriptor, applicationDescriptor} {
		found := 0
		for _, item := range descriptor.Fields {
			if (item.Name == "estimate_receipt" && item.WriteOnly && item.Sensitive) || (item.Name == "estimate_option_code" && item.WriteOnly) {
				found++
			}
		}
		if found != 2 {
			t.Fatalf("%s lacks write-only estimate consent", descriptor.TypeName)
		}
		body, err := descriptor.CreateBody(map[string]any{"name": "x", "region": "eu-central-1", "estimate_receipt": "r", "estimate_option_code": "payg"})
		if err != nil || body["estimate_receipt"] != "r" || body["estimate_option_code"] != "payg" {
			t.Fatalf("%s create body %#v err=%v", descriptor.TypeName, body, err)
		}
	}
}

func TestEstimateNamesOptionsWhenAChoiceIsRequired(t *testing.T) {
	var estimate estimateResponse
	_ = json.Unmarshal([]byte(`{"available":true,"orderable":false,"options":[{"option_code":"payg"},{"option_code":"reserved"}]}`), &estimate)
	if _, _, err := acceptEstimate(estimate, 10_000_000); err == nil || !strings.Contains(err.Error(), "option_code to one of: payg, reserved") {
		t.Fatalf("err=%v", err)
	}
}
