// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	frameworktimeouts "github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func (r *managedResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	versionZero := schemaForVersion(ctx, r.descriptor.Description, r.descriptor.Fields, false, false, 0)
	versionOne := schemaForVersion(ctx, r.descriptor.Description, r.descriptor.Fields, true, false, 1)
	return map[int64]resource.StateUpgrader{
		0: {
			PriorSchema: &versionZero,
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				resp.State.Raw = tftypes.NewValue(resp.State.Schema.Type().TerraformType(ctx), nil)
				copyStringStateAttribute(ctx, req.State, &resp.State, "id", &resp.Diagnostics)
				for _, item := range r.descriptor.Fields {
					if item.nativeWriteOnly() {
						continue
					}
					copyFieldStateAttribute(ctx, req.State, &resp.State, item, &resp.Diagnostics)
				}
				// The initialized current state already contains typed-null timeouts.
			},
		},
		1: {
			PriorSchema: &versionOne,
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				resp.State.Raw = tftypes.NewValue(resp.State.Schema.Type().TerraformType(ctx), nil)
				copyStringStateAttribute(ctx, req.State, &resp.State, "id", &resp.Diagnostics)
				for _, item := range r.descriptor.Fields {
					if item.nativeWriteOnly() {
						continue
					}
					copyFieldStateAttribute(ctx, req.State, &resp.State, item, &resp.Diagnostics)
				}
				var configuredTimeouts frameworktimeouts.Value
				resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("timeouts"), &configuredTimeouts)...)
				if !configuredTimeouts.IsUnknown() {
					resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("timeouts"), configuredTimeouts)...)
				}
			},
		},
	}
}

func copyStringStateAttribute(ctx context.Context, source *tfsdk.State, target *tfsdk.State, name string, diagnostics *diag.Diagnostics) {
	var value types.String
	diagnostics.Append(source.GetAttribute(ctx, path.Root(name), &value)...)
	if !value.IsUnknown() {
		diagnostics.Append(target.SetAttribute(ctx, path.Root(name), value)...)
	}
}

func copyFieldStateAttribute(ctx context.Context, source *tfsdk.State, target *tfsdk.State, item field, diagnostics *diag.Diagnostics) {
	var value attr.Value
	switch item.Kind {
	case intField:
		var typed types.Int64
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	case floatField:
		var typed types.Float64
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	case boolField:
		var typed types.Bool
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	case stringListField, objectListField:
		var typed types.List
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	case stringSetField:
		var typed types.Set
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	case stringMapField:
		var typed types.Map
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	case objectField:
		var typed types.Object
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	default:
		var typed types.String
		diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &typed)...)
		value = typed
	}
	if value != nil && !value.IsUnknown() {
		diagnostics.Append(target.SetAttribute(ctx, path.Root(item.Name), value)...)
	}
}
