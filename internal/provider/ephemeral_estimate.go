// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dadispace/terraform-provider-dadispace/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// estimateEphemeralResource obtains a signed, short-lived price consent from
// the server-owned estimate authority. It never enters state or plan; pass
// its receipt to a priced resource's write-only estimate_receipt.
type estimateEphemeralResource struct{ api *configuredClient }

func newEstimateEphemeralResource() ephemeral.EphemeralResource { return &estimateEphemeralResource{} }

type estimateItemModel struct {
	ResourceKind   types.String `tfsdk:"resource_kind"`
	OfferingCode   types.String `tfsdk:"offering_code"`
	Count          types.Int64  `tfsdk:"count"`
	Engine         types.String `tfsdk:"engine"`
	ClassCode      types.String `tfsdk:"class_code"`
	DeploymentMode types.String `tfsdk:"deployment_mode"`
	TopologyRole   types.String `tfsdk:"topology_role"`
}

type estimateModel struct {
	ProjectID          types.String        `tfsdk:"project_id"`
	Region             types.String        `tfsdk:"region"`
	Space              types.String        `tfsdk:"space"`
	Items              []estimateItemModel `tfsdk:"items"`
	OptionCode         types.String        `tfsdk:"option_code"`
	MaxMonthlyEUR      types.String        `tfsdk:"max_monthly_eur"`
	Receipt            types.String        `tfsdk:"receipt"`
	SelectedOptionCode types.String        `tfsdk:"selected_option_code"`
	MonthlyAmountEUR   types.String        `tfsdk:"monthly_amount_eur"`
	ExpiresAt          types.String        `tfsdk:"expires_at"`
}

func (e *estimateEphemeralResource) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_estimate"
}

func (e *estimateEphemeralResource) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	text := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A signed, short-lived price consent for one priced change. Pass `receipt` and `selected_option_code` to the resource's write-only `estimate_receipt` and `estimate_option_code`. The change is refused if the published monthly price exceeds `max_monthly_eur`.",
		Attributes: map[string]schema.Attribute{
			"project_id": text("Project ID or UID. Defaults to the provider's `default_project`."),
			"region":     schema.StringAttribute{Required: true, MarkdownDescription: "Region of the priced resource."},
			"space":      schema.StringAttribute{Required: true, MarkdownDescription: "Pricing Space from the resource catalog's `pricing.space`, for example `computespace` or `appspace`."},
			"items": schema.ListNestedAttribute{Required: true, MarkdownDescription: "Priced quantities, as described by the resource catalog's `pricing` block.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"resource_kind":   schema.StringAttribute{Required: true},
					"offering_code":   text("Offering, machine type or unit code."),
					"count":           schema.Int64Attribute{Required: true},
					"engine":          text("Database engine, where applicable."),
					"class_code":      text("Database class, where applicable."),
					"deployment_mode": text("Deployment mode, where applicable."),
					"topology_role":   text("Topology role, where applicable."),
				}}},
			"option_code":          text("Published commercial option to price; defaults to the server's selection."),
			"max_monthly_eur":      schema.StringAttribute{Required: true, MarkdownDescription: "Highest accepted published monthly price in EUR (up to six decimals)."},
			"receipt":              schema.StringAttribute{Computed: true, Sensitive: true, MarkdownDescription: "Signed consent receipt."},
			"selected_option_code": schema.StringAttribute{Computed: true},
			"monthly_amount_eur":   schema.StringAttribute{Computed: true},
			"expires_at":           schema.StringAttribute{Computed: true},
		},
	}
}

func (e *estimateEphemeralResource) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	api, ok := req.ProviderData.(*configuredClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("%T", req.ProviderData))
		return
	}
	e.api = api
}

type estimateResponse struct {
	Available           bool   `json:"available"`
	Orderable           bool   `json:"orderable"`
	MonthlyAmountMicros int64  `json:"monthly_amount_micros"`
	SelectedOptionCode  string `json:"selected_option_code"`
	Options             []struct {
		OptionCode string `json:"option_code"`
	} `json:"options"`
	Consent *struct {
		Receipt    string    `json:"receipt"`
		OptionCode string    `json:"option_code"`
		ExpiresAt  time.Time `json:"expires_at"`
	} `json:"consent"`
}

func (e *estimateEphemeralResource) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var model estimateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if e.api == nil {
		resp.Diagnostics.AddError("Provider not configured", "dadispace_estimate requires a configured provider")
		return
	}
	limit, err := eurosToMicros(model.MaxMonthlyEUR.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid max_monthly_eur", err.Error())
		return
	}
	project, err := e.api.Project(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Missing Project", err.Error())
		return
	}
	var owner struct {
		ID             uint64 `json:"id"`
		OrganizationID uint64 `json:"organization_id"`
	}
	if err := e.api.Do(ctx, http.MethodGet, client.ProjectPath(project), nil, "", &owner); err != nil || owner.ID == 0 || owner.OrganizationID == 0 {
		resp.Diagnostics.AddError("Unable to read Project", "the Project and its Organization must be readable to price a change")
		return
	}
	items := make([]map[string]any, 0, len(model.Items))
	for _, item := range model.Items {
		entry := map[string]any{"resource_kind": item.ResourceKind.ValueString(), "count": item.Count.ValueInt64()}
		for key, value := range map[string]types.String{"offering_code": item.OfferingCode, "engine": item.Engine, "class_code": item.ClassCode, "deployment_mode": item.DeploymentMode, "topology_role": item.TopologyRole} {
			if text := strings.TrimSpace(value.ValueString()); text != "" {
				entry[key] = text
			}
		}
		items = append(items, entry)
	}
	body := map[string]any{"project_id": owner.ID, "region": model.Region.ValueString(), "space": model.Space.ValueString(), "items": items}
	if option := strings.TrimSpace(model.OptionCode.ValueString()); option != "" {
		body["option_code"] = option
	}
	var estimate estimateResponse
	path := "/organizations/" + strconv.FormatUint(owner.OrganizationID, 10) + "/billing/estimates"
	if err := e.api.Do(ctx, http.MethodPost, path, body, "", &estimate); err != nil {
		resp.Diagnostics.AddError("Unable to price the change", err.Error())
		return
	}
	receipt, selected, err := acceptEstimate(estimate, limit)
	if err != nil {
		resp.Diagnostics.AddError("Price consent refused", err.Error())
		return
	}
	model.Receipt, model.SelectedOptionCode = types.StringValue(receipt), types.StringValue(selected)
	model.MonthlyAmountEUR = types.StringValue(strconv.FormatFloat(float64(estimate.MonthlyAmountMicros)/1e6, 'f', 6, 64))
	model.ExpiresAt = types.StringNull()
	if !estimate.Consent.ExpiresAt.IsZero() {
		model.ExpiresAt = types.StringValue(estimate.Consent.ExpiresAt.UTC().Format(time.RFC3339))
	}
	resp.Diagnostics.Append(resp.Result.Set(ctx, &model)...)
}

// acceptEstimate enforces the caller's ceiling before any consent is used.
func acceptEstimate(estimate estimateResponse, limitMicros int64) (string, string, error) {
	if !estimate.Available || !estimate.Orderable || estimate.Consent == nil || strings.TrimSpace(estimate.Consent.Receipt) == "" {
		if codes := estimateOptionCodes(estimate); estimate.Available && estimate.SelectedOptionCode == "" && len(codes) > 1 {
			return "", "", fmt.Errorf("this price has several commercial options; set option_code to one of: %s", strings.Join(codes, ", "))
		}
		return "", "", errors.New("the published price is not currently orderable")
	}
	if estimate.MonthlyAmountMicros > limitMicros {
		return "", "", fmt.Errorf("published monthly price %.2f EUR exceeds max_monthly_eur %.2f EUR", float64(estimate.MonthlyAmountMicros)/1e6, float64(limitMicros)/1e6)
	}
	selected := estimate.Consent.OptionCode
	if selected == "" {
		selected = estimate.SelectedOptionCode
	}
	return estimate.Consent.Receipt, selected, nil
}

func estimateOptionCodes(estimate estimateResponse) []string {
	codes := make([]string, 0, len(estimate.Options))
	for _, option := range estimate.Options {
		if code := strings.TrimSpace(option.OptionCode); code != "" {
			codes = append(codes, code)
		}
	}
	return codes
}

func eurosToMicros(value string) (int64, error) {
	value = strings.TrimSpace(value)
	parts := strings.SplitN(value, ".", 2)
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") || len(parts[0]) > 10 || (len(parts) == 2 && (len(parts[1]) == 0 || len(parts[1]) > 6)) {
		return 0, errors.New("use a non-negative EUR amount with at most six decimals")
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, errors.New("use a non-negative EUR amount with at most six decimals")
	}
	fraction := int64(0)
	if len(parts) == 2 {
		digits := parts[1] + strings.Repeat("0", 6-len(parts[1]))
		if fraction, err = strconv.ParseInt(digits, 10, 64); err != nil {
			return 0, errors.New("use a non-negative EUR amount with at most six decimals")
		}
	}
	if whole > (math.MaxInt64-fraction)/1_000_000 {
		return 0, errors.New("amount is too large")
	}
	return whole*1_000_000 + fraction, nil
}
