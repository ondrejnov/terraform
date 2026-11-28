// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// useStateForUnknownUnlessSizeChanges keeps the prior state value of a
// size-derived computed attribute (actual_size_bytes) unless the planned size
// differs from the size in state. LVM rounds allocations to extents, so the
// new value is left unknown on a resize instead of being predicted.
func useStateForUnknownUnlessSizeChanges() planmodifier.Int64 {
	return useStateForUnknownUnlessSizeChangesModifier{}
}

type useStateForUnknownUnlessSizeChangesModifier struct{}

func (m useStateForUnknownUnlessSizeChangesModifier) Description(_ context.Context) string {
	return "Uses the prior state value unless the size attribute changes."
}

func (m useStateForUnknownUnlessSizeChangesModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m useStateForUnknownUnlessSizeChangesModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	// Creation or replacement: there is nothing to carry over.
	if req.StateValue.IsNull() {
		return
	}
	// Respect values that are already known in the plan.
	if !req.PlanValue.IsUnknown() {
		return
	}
	// Destruction.
	if req.Plan.Raw.IsNull() {
		return
	}

	var stateSize, planSize types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("size"), &stateSize)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("size"), &planSize)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if planSize.IsUnknown() || !planSize.Equal(stateSize) {
		return
	}

	resp.PlanValue = req.StateValue
}
