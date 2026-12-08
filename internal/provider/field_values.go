// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func fieldType(item field) attr.Type {
	switch item.Kind {
	case intField:
		return types.Int64Type
	case floatField:
		return types.Float64Type
	case boolField:
		return types.BoolType
	case stringListField:
		return types.ListType{ElemType: types.StringType}
	case stringSetField:
		return types.SetType{ElemType: types.StringType}
	case stringMapField:
		return types.MapType{ElemType: types.StringType}
	case objectListField:
		return types.ListType{ElemType: types.ObjectType{AttrTypes: objectTypes(item.Nested)}}
	case objectField:
		return types.ObjectType{AttrTypes: objectTypes(item.Nested)}
	default:
		return types.StringType
	}
}

func objectTypes(fields []field) map[string]attr.Type {
	result := make(map[string]attr.Type, len(fields))
	for _, item := range fields {
		result[item.Name] = fieldType(item)
	}
	return result
}

func nullValue(item field) attr.Value {
	switch item.Kind {
	case intField:
		return types.Int64Null()
	case floatField:
		return types.Float64Null()
	case boolField:
		return types.BoolNull()
	case stringListField:
		return types.ListNull(types.StringType)
	case stringSetField:
		return types.SetNull(types.StringType)
	case stringMapField:
		return types.MapNull(types.StringType)
	case objectListField:
		return types.ListNull(types.ObjectType{AttrTypes: objectTypes(item.Nested)})
	case objectField:
		return types.ObjectNull(objectTypes(item.Nested))
	default:
		return types.StringNull()
	}
}

func valueFromAPI(ctx context.Context, item field, raw any, diagnostics *diag.Diagnostics) attr.Value {
	if raw == nil {
		return nullValue(item)
	}
	switch item.Kind {
	case intField:
		return types.Int64Value(asInt64(raw))
	case floatField:
		return types.Float64Value(asFloat64(raw))
	case boolField:
		return types.BoolValue(asBool(raw))
	case stringListField:
		value, diags := types.ListValueFrom(ctx, types.StringType, asStrings(raw))
		diagnostics.Append(diags...)
		return value
	case stringSetField:
		value, diags := types.SetValueFrom(ctx, types.StringType, asStrings(raw))
		diagnostics.Append(diags...)
		return value
	case stringMapField:
		value, diags := types.MapValueFrom(ctx, types.StringType, asStringMap(raw))
		diagnostics.Append(diags...)
		return value
	case objectListField:
		return objectListValue(ctx, item.Nested, raw, diagnostics)
	case objectField:
		return objectValue(ctx, item.Nested, raw, diagnostics)
	default:
		return types.StringValue(asString(raw))
	}
}

func objectValue(ctx context.Context, fields []field, raw any, diagnostics *diag.Diagnostics) attr.Value {
	row, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(objectTypes(fields))
	}
	values := make(map[string]attr.Value, len(fields))
	for _, nested := range fields {
		values[nested.Name] = valueFromAPI(ctx, nested, row[nested.apiName()], diagnostics)
	}
	value, diags := types.ObjectValue(objectTypes(fields), values)
	diagnostics.Append(diags...)
	return value
}

func objectListValue(ctx context.Context, fields []field, raw any, diagnostics *diag.Diagnostics) attr.Value {
	rows, ok := raw.([]any)
	if !ok {
		if typed, typedOK := raw.([]map[string]any); typedOK {
			rows = make([]any, len(typed))
			for index := range typed {
				rows[index] = typed[index]
			}
		} else {
			return types.ListNull(types.ObjectType{AttrTypes: objectTypes(fields)})
		}
	}
	values := make([]attr.Value, 0, len(rows))
	for _, row := range rows {
		values = append(values, objectValue(ctx, fields, row, diagnostics))
	}
	value, diags := types.ListValue(types.ObjectType{AttrTypes: objectTypes(fields)}, values)
	diagnostics.Append(diags...)
	return value
}

func attrToAPI(ctx context.Context, value attr.Value, item field, diagnostics *diag.Diagnostics) any {
	if value == nil || value.IsNull() || value.IsUnknown() {
		return nil
	}
	switch item.Kind {
	case intField:
		return value.(types.Int64).ValueInt64()
	case floatField:
		return value.(types.Float64).ValueFloat64()
	case boolField:
		return value.(types.Bool).ValueBool()
	case stringListField:
		var result []string
		diagnostics.Append(value.(types.List).ElementsAs(ctx, &result, false)...)
		return result
	case stringSetField:
		var result []string
		diagnostics.Append(value.(types.Set).ElementsAs(ctx, &result, false)...)
		return result
	case stringMapField:
		var result map[string]string
		diagnostics.Append(value.(types.Map).ElementsAs(ctx, &result, false)...)
		return result
	case objectListField:
		return objectListToAPI(ctx, value.(types.List), item.Nested, diagnostics)
	case objectField:
		return objectToAPI(ctx, value.(types.Object), item.Nested, diagnostics)
	default:
		return value.(types.String).ValueString()
	}
}

func objectToAPI(ctx context.Context, value types.Object, fields []field, diagnostics *diag.Diagnostics) map[string]any {
	result := make(map[string]any, len(fields))
	attributes := value.Attributes()
	for _, item := range fields {
		if converted := attrToAPI(ctx, attributes[item.Name], item, diagnostics); converted != nil {
			result[item.apiName()] = converted
		}
	}
	return result
}

func objectListToAPI(ctx context.Context, value types.List, fields []field, diagnostics *diag.Diagnostics) []map[string]any {
	result := make([]map[string]any, 0, len(value.Elements()))
	for _, element := range value.Elements() {
		object, ok := element.(types.Object)
		if !ok {
			diagnostics.AddError("Invalid nested object", "Terraform returned an unexpected nested list element.")
			continue
		}
		result = append(result, objectToAPI(ctx, object, fields, diagnostics))
	}
	return result
}
