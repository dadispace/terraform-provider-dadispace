// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	frameworktimeouts "github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type fieldKind uint8

const (
	stringField fieldKind = iota
	intField
	boolField
	stringListField
	stringMapField
	objectListField
	objectField
	stringSetField
	floatField
)

type field struct {
	Name        string
	APIName     string
	Description string
	Kind        fieldKind
	Required    bool
	Optional    bool
	Computed    bool
	Sensitive   bool
	Replace     bool
	WriteOnly   bool
	Nested      []field
}

func (f field) apiName() string {
	if f.APIName != "" {
		return f.APIName
	}
	return f.Name
}

func (f field) nativeWriteOnly() bool {
	return f.WriteOnly && !f.Computed && (f.Required || f.Optional)
}

func resourceNestedAttributes(fields []field) map[string]schema.Attribute {
	attributes := make(map[string]schema.Attribute, len(fields))
	for _, item := range fields {
		attributes[item.Name] = item.attribute()
	}
	return attributes
}

func schemaFor(ctx context.Context, description string, fields []field) schema.Schema {
	return schemaForVersion(ctx, description, fields, true, true, 2)
}

func schemaForVersion(ctx context.Context, description string, fields []field, includeTimeouts, enableWriteOnly bool, version int64) schema.Schema {
	attributes := make(map[string]schema.Attribute, len(fields)+2)
	attributes["id"] = schema.StringAttribute{Computed: true, MarkdownDescription: "Stable DadiSpace resource identifier."}
	if includeTimeouts {
		attributes["timeouts"] = frameworktimeouts.AttributesAll(ctx)
	}
	for _, item := range fields {
		attributes[item.Name] = item.attributeForSchema(enableWriteOnly)
	}
	return schema.Schema{MarkdownDescription: description, Attributes: attributes, Version: version}
}

type attributeSource interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}

func readAttributes(ctx context.Context, source attributeSource, fields []field, diagnostics *diag.Diagnostics) map[string]any {
	result := make(map[string]any, len(fields))
	for _, item := range fields {
		switch item.Kind {
		case intField:
			var value types.Int64
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueInt64()
			}
		case floatField:
			var value types.Float64
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueFloat64()
			}
		case boolField:
			var value types.Bool
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueBool()
			}
		case stringListField:
			var value types.List
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				var elements []string
				diagnostics.Append(value.ElementsAs(ctx, &elements, false)...)
				result[item.apiName()] = elements
			}
		case stringSetField:
			var value types.Set
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				var elements []string
				diagnostics.Append(value.ElementsAs(ctx, &elements, false)...)
				result[item.apiName()] = elements
			}
		case stringMapField:
			var value types.Map
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				var elements map[string]string
				diagnostics.Append(value.ElementsAs(ctx, &elements, false)...)
				result[item.apiName()] = elements
			}
		case objectListField:
			var value types.List
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = objectListToAPI(ctx, value, item.Nested, diagnostics)
			}
		case objectField:
			var value types.Object
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = objectToAPI(ctx, value, item.Nested, diagnostics)
			}
		default:
			var value types.String
			diagnostics.Append(source.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueString()
			}
		}
	}
	return result
}

func readPlan(ctx context.Context, plan tfsdk.Plan, fields []field, diagnostics *diag.Diagnostics) map[string]any {
	return readAttributes(ctx, plan, fields, diagnostics)
}

func readState(ctx context.Context, state tfsdk.State, fields []field, diagnostics *diag.Diagnostics) map[string]any {
	return readAttributes(ctx, state, fields, diagnostics)
}

// Native write-only attributes intentionally never enter Terraform's plan or
// state. The Framework exposes their configured values only through the
// operation request Config, so merge them explicitly after reading the plan.
func readWriteOnlyConfig(ctx context.Context, config tfsdk.Config, fields []field, result map[string]any, diagnostics *diag.Diagnostics) {
	for _, item := range fields {
		if !item.nativeWriteOnly() {
			continue
		}
		switch item.Kind {
		case intField:
			var value types.Int64
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueInt64()
			}
		case floatField:
			var value types.Float64
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueFloat64()
			}
		case boolField:
			var value types.Bool
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueBool()
			}
		case stringListField:
			var value types.List
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				var elements []string
				diagnostics.Append(value.ElementsAs(ctx, &elements, false)...)
				result[item.apiName()] = elements
			}
		case stringSetField:
			var value types.Set
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				var elements []string
				diagnostics.Append(value.ElementsAs(ctx, &elements, false)...)
				result[item.apiName()] = elements
			}
		case stringMapField:
			var value types.Map
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				var elements map[string]string
				diagnostics.Append(value.ElementsAs(ctx, &elements, false)...)
				result[item.apiName()] = elements
			}
		case objectListField:
			var value types.List
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = objectListToAPI(ctx, value, item.Nested, diagnostics)
			}
		case objectField:
			var value types.Object
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = objectToAPI(ctx, value, item.Nested, diagnostics)
			}
		default:
			var value types.String
			diagnostics.Append(config.GetAttribute(ctx, path.Root(item.Name), &value)...)
			if !value.IsNull() && !value.IsUnknown() {
				result[item.apiName()] = value.ValueString()
			}
		}
	}
}

func setPlannedState(ctx context.Context, plan tfsdk.Plan, state *tfsdk.State, fields []field, diagnostics *diag.Diagnostics) {
	for _, item := range fields {
		if item.nativeWriteOnly() {
			continue
		}
		var value attr.Value
		switch item.Kind {
		case intField:
			var v types.Int64
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case floatField:
			var v types.Float64
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case boolField:
			var v types.Bool
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case stringListField:
			var v types.List
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case stringSetField:
			var v types.Set
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case stringMapField:
			var v types.Map
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case objectListField:
			var v types.List
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		case objectField:
			var v types.Object
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		default:
			var v types.String
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(item.Name), &v)...)
			value = v
		}
		if value != nil && !value.IsUnknown() {
			diagnostics.Append(state.SetAttribute(ctx, path.Root(item.Name), value)...)
		}
	}
	var configuredTimeouts frameworktimeouts.Value
	diagnostics.Append(plan.GetAttribute(ctx, path.Root("timeouts"), &configuredTimeouts)...)
	if !configuredTimeouts.IsUnknown() {
		diagnostics.Append(state.SetAttribute(ctx, path.Root("timeouts"), configuredTimeouts)...)
	}
}

func setAPIState(ctx context.Context, state *tfsdk.State, fields []field, data map[string]any, includeWriteOnly bool, diagnostics *diag.Diagnostics) {
	for _, item := range fields {
		if item.nativeWriteOnly() {
			continue
		}
		if item.WriteOnly && !includeWriteOnly {
			continue
		}
		raw, ok := data[item.apiName()]
		if skipAbsentAPIField(ctx, state, item, raw, ok, diagnostics) {
			continue
		}
		var value attr.Value
		switch item.Kind {
		case intField:
			value = types.Int64Value(asInt64(raw))
		case floatField:
			value = types.Float64Value(asFloat64(raw))
		case boolField:
			value = types.BoolValue(asBool(raw))
		case stringListField:
			items := asStrings(raw)
			v, diags := types.ListValueFrom(ctx, types.StringType, items)
			diagnostics.Append(diags...)
			value = v
		case stringSetField:
			v, diags := types.SetValueFrom(ctx, types.StringType, asStrings(raw))
			diagnostics.Append(diags...)
			value = v
		case stringMapField:
			items := asStringMap(raw)
			v, diags := types.MapValueFrom(ctx, types.StringType, items)
			diagnostics.Append(diags...)
			value = v
		case objectListField:
			value = objectListValue(ctx, item.Nested, raw, diagnostics)
		case objectField:
			value = objectValue(ctx, item.Nested, raw, diagnostics)
		default:
			value = types.StringValue(asString(raw))
		}
		diagnostics.Append(state.SetAttribute(ctx, path.Root(item.Name), value)...)
	}
}

func asString(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}
func asInt64(value any) int64 {
	switch item := value.(type) {
	case float64:
		return int64(item)
	case int64:
		return item
	case int:
		return int64(item)
	default:
		var result int64
		_, _ = fmt.Sscan(fmt.Sprint(item), &result)
		return result
	}
}
func asFloat64(value any) float64 {
	switch item := value.(type) {
	case float64:
		return item
	case int64:
		return float64(item)
	case int:
		return float64(item)
	default:
		var result float64
		_, _ = fmt.Sscan(fmt.Sprint(item), &result)
		return result
	}
}
func asBool(value any) bool {
	switch item := value.(type) {
	case bool:
		return item
	default:
		return fmt.Sprint(item) == "true"
	}
}
func asStrings(value any) []string {
	switch items := value.(type) {
	case []string:
		return items
	case []any:
		result := make([]string, 0, len(items))
		for _, item := range items {
			result = append(result, asString(item))
		}
		return result
	default:
		return []string{}
	}
}
func asStringMap(value any) map[string]string {
	result := map[string]string{}
	switch items := value.(type) {
	case map[string]string:
		return items
	case map[string]any:
		for key, item := range items {
			result[key] = asString(item)
		}
	}
	return result
}

func importID(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
