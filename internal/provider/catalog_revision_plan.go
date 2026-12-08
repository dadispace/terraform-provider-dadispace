// SPDX-FileCopyrightText: 2026 DadiSpace
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var _ resource.ResourceWithModifyPlan = &managedResource{}

func (r *managedResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.modifyEnvironmentPlan(ctx, req, resp)
	if !resp.Diagnostics.HasError() {
		r.suppressCatalogRevisionOnlyUpdate(req, resp)
	}
}

// A regional catalog revision is the precondition a mutation is checked
// against, not desired state: catalogs move on (for example when the Project
// gains a security group or an instance), so a newer revision alone must not
// plan an update. When it is the only configured difference, keep the prior
// state as the plan; any real change still sends the current revision.
func (r *managedResource) suppressCatalogRevisionOnlyUpdate(req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || resp.Plan.Raw.IsNull() || !r.hasField("catalog_revision") {
		return
	}
	var planned, prior, configured map[string]tftypes.Value
	if resp.Plan.Raw.As(&planned) != nil || req.State.Raw.As(&prior) != nil || req.Config.Raw.As(&configured) != nil {
		return
	}
	revisionChanged := false
	for _, item := range r.descriptor.Fields {
		if (!item.Required && !item.Optional) || item.nativeWriteOnly() {
			continue
		}
		config, plan, state := configured[item.Name], planned[item.Name], prior[item.Name]
		if config.IsNull() || plan.Equal(state) {
			continue
		}
		if item.Name != "catalog_revision" || !plan.IsKnown() {
			return
		}
		revisionChanged = true
	}
	if revisionChanged {
		resp.Plan.Raw = req.State.Raw
	}
}

func (r *managedResource) hasField(name string) bool {
	for _, item := range r.descriptor.Fields {
		if item.Name == name {
			return true
		}
	}
	return false
}
