// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func (f field) attribute() schema.Attribute {
	return f.attributeForSchema(true)
}

func (f field) attributeForSchema(enableWriteOnly bool) schema.Attribute {
	computed := f.Computed || (f.Optional && !f.WriteOnly)
	writeOnly := enableWriteOnly && f.nativeWriteOnly()
	switch f.Kind {
	case intField:
		var modifiers []planmodifier.Int64
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, int64planmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, int64planmodifier.RequiresReplace())
		}
		return schema.Int64Attribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, WriteOnly: writeOnly, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	case floatField:
		var modifiers []planmodifier.Float64
		if f.Replace {
			modifiers = append(modifiers, float64planmodifier.RequiresReplace())
		}
		return schema.Float64Attribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, WriteOnly: writeOnly, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	case boolField:
		var modifiers []planmodifier.Bool
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, boolplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, boolplanmodifier.RequiresReplace())
		}
		return schema.BoolAttribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, WriteOnly: writeOnly, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	case stringListField:
		var modifiers []planmodifier.List
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, listplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, listplanmodifier.RequiresReplace())
		}
		return schema.ListAttribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, WriteOnly: writeOnly, ElementType: types.StringType, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	case stringSetField:
		var modifiers []planmodifier.Set
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, setplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, setplanmodifier.RequiresReplace())
		}
		return schema.SetAttribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, ElementType: types.StringType, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	case stringMapField:
		var modifiers []planmodifier.Map
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, mapplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, mapplanmodifier.RequiresReplace())
		}
		return schema.MapAttribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, WriteOnly: writeOnly, ElementType: types.StringType, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	case objectListField:
		var modifiers []planmodifier.List
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, listplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, listplanmodifier.RequiresReplace())
		}
		return schema.ListNestedAttribute{
			Required:            f.Required,
			Optional:            f.Optional,
			Computed:            computed,
			Sensitive:           f.Sensitive,
			WriteOnly:           writeOnly,
			MarkdownDescription: f.Description,
			NestedObject: schema.NestedAttributeObject{
				Attributes: resourceNestedAttributes(f.Nested),
			},
			PlanModifiers: modifiers,
		}
	case objectField:
		var modifiers []planmodifier.Object
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, objectplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, objectplanmodifier.RequiresReplace())
		}
		return schema.SingleNestedAttribute{
			Required:            f.Required,
			Optional:            f.Optional,
			Computed:            computed,
			Sensitive:           f.Sensitive,
			WriteOnly:           writeOnly,
			MarkdownDescription: f.Description,
			Attributes:          resourceNestedAttributes(f.Nested),
			PlanModifiers:       modifiers,
		}
	default:
		var modifiers []planmodifier.String
		if f.Optional && computed && f.Replace {
			modifiers = append(modifiers, stringplanmodifier.UseStateForUnknown())
		}
		if f.Replace {
			modifiers = append(modifiers, stringplanmodifier.RequiresReplace())
		}
		return schema.StringAttribute{Required: f.Required, Optional: f.Optional, Computed: computed, Sensitive: f.Sensitive, WriteOnly: writeOnly, MarkdownDescription: f.Description, PlanModifiers: modifiers}
	}
}
