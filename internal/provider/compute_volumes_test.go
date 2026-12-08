// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func computeVolumeClient(t *testing.T, supported bool) *configuredClient {
	t.Helper()
	api, err := client.New("https://api.test", "token", "project-one", "test", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	api.MaxRetries = 0
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet {
			t.Error("read/prepare mutated resources", request.Method)
		}
		payload := `{"data":{"capabilities":{"initial_volumes":false}}}`
		switch request.URL.Path {
		case "/api/v1/workspaces/project-one/compute/catalog":
			if request.URL.Query().Get("region") != "eu-west" {
				t.Error("wrong catalog scope", request.URL)
			}
			if supported {
				payload = `{"data":{"capabilities":{"initial_volumes":true}}}`
			}
		case "/api/v1/workspaces/project-one/compute/instances/compute-one/volumes":
			payload = `{"data":[{"uid":"data-id","independent_network_volume":true,"attachment_status":"attached"},{"uid":"readonly","independent_network_volume":true,"attachment_status":"attached","read_only":true},{"uid":"detaching","independent_network_volume":true,"attachment_status":"detaching"},{"uid":"child","independent_network_volume":false,"attachment_status":"attached"}]}`
		default:
			t.Error("unexpected path", request.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	return &configuredClient{Client: api}
}

func TestComputeVolumesPrepareAndReadCurrentAttachmentState(t *testing.T) {
	field := descriptorField(t, computeDescriptor, "volume_ids")
	if !field.Optional || !field.Computed || !field.Replace {
		t.Fatal("attachment set permits silent in-place mutation", field)
	}
	var diagnostics diag.Diagnostics
	a := valueFromAPI(context.Background(), field, []string{"b", "a"}, &diagnostics)
	b := valueFromAPI(context.Background(), field, []string{"a", "b"}, &diagnostics)
	if diagnostics.HasError() || !a.Equal(b) || !fieldType(field).Equal(types.SetType{ElemType: types.StringType}) {
		t.Fatal("volume ordering causes Terraform drift", diagnostics)
	}
	values := map[string]any{"project_id": "project-one", "region": "eu-west", "volume_ids": []string{"data-id"}}
	body, err := computeDescriptor.CreateBody(values)
	if err != nil {
		t.Fatal(err)
	}
	body, err = computeDescriptor.PrepareCreate(context.Background(), computeVolumeClient(t, true), body)
	if err != nil || !reflect.DeepEqual(body["volume_ids"], []string{"data-id"}) {
		t.Fatal(body, err)
	}
	if _, exists := body["_volume_project"]; exists {
		t.Fatal("private preparation field leaked")
	}
	data := map[string]any{}
	if err := computeDescriptor.ReadAugment(context.Background(), computeVolumeClient(t, true), "project-one", "compute-one", data); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(data["volume_ids"], []string{"data-id"}) {
		t.Fatal("current attachment state changed", data)
	}
}

func TestComputeVolumesRefuseUnsupportedCatalogAndPreserveLegacyBody(t *testing.T) {
	body := map[string]any{"_volume_project": "project-one", "region": "eu-west", "volume_ids": []string{"data-id"}}
	if _, err := prepareComputeVolumes(context.Background(), computeVolumeClient(t, false), body); err == nil {
		t.Fatal("old API accepted volumes")
	}
	legacy := map[string]any{"region": "eu-west"}
	if got, err := prepareComputeVolumes(context.Background(), nil, legacy); err != nil || !reflect.DeepEqual(got, legacy) {
		t.Fatal("legacy create changed", got, err)
	}
}

func TestComputeVolumeReadDoesNotEraseStateOnOldAPI(t *testing.T) {
	api := computeVolumeClient(t, true)
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":[{"uid":"existing","attachment_status":"attached"}]}`))}, nil
	})
	state := map[string]any{"volume_ids": []string{"existing"}}
	if err := readComputeVolumes(context.Background(), api, "project-one", "compute-one", state); err == nil || !reflect.DeepEqual(state["volume_ids"], []string{"existing"}) {
		t.Fatal("unknown attachment state erased prior values", state, err)
	}
}

func TestComputeVolumeDataSourceUsesAttachmentReadback(t *testing.T) {
	ctx := context.Background()
	api := computeVolumeClient(t, true)
	transport := api.HTTP.Transport
	api.HTTP.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/compute/instances/compute-one") {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{"uid":"compute-one"}}`))}, nil
		}
		return transport.RoundTrip(request)
	})
	d := &lookupDataSource{typeName: "compute_instance", client: api, descriptor: resourceDescriptor{
		ProjectScoped: true, ReadPath: computeDescriptor.ReadPath, LookupReadAugment: computeDescriptor.LookupReadAugment,
		Fields: []field{descriptorField(t, computeDescriptor, "volume_ids")},
	}}
	var schema datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schema)
	config := tfsdk.Config{Schema: schema.Schema, Raw: environmentTestRaw(schema.Schema.Type().TerraformType(ctx), map[string]any{"id": "compute-one", "project_id": "project-one"})}
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: config}, &response)
	if response.Diagnostics.HasError() {
		t.Fatal(response.Diagnostics)
	}
	var ids types.Set
	if diagnostics := response.State.GetAttribute(ctx, path.Root("volume_ids"), &ids); diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	expected, diagnostics := types.SetValueFrom(ctx, types.StringType, []string{"data-id"})
	if diagnostics.HasError() || !ids.Equal(expected) {
		t.Fatal("data source silently omitted volume IDs", ids, diagnostics)
	}
}
