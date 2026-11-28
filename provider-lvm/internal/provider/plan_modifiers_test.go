// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestUseStateForUnknownUnlessSizeChanges(t *testing.T) {
	ctx := context.Background()

	var schemaResponse resource.SchemaResponse
	NewLogicalVolumeResource().Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	resourceSchema := schemaResponse.Schema
	objectType := resourceSchema.Type().TerraformType(ctx)

	volume := func(size any, actualSize any) tftypes.Value {
		return tftypes.NewValue(objectType, map[string]tftypes.Value{
			"id":                tftypes.NewValue(tftypes.String, "vg0/example"),
			"name":              tftypes.NewValue(tftypes.String, "example"),
			"size":              tftypes.NewValue(tftypes.Number, size),
			"volume_group":      tftypes.NewValue(tftypes.String, "vg0"),
			"path":              tftypes.NewValue(tftypes.String, "/dev/vg0/example"),
			"uuid":              tftypes.NewValue(tftypes.String, "uuid"),
			"actual_size_bytes": tftypes.NewValue(tftypes.Number, actualSize),
		})
	}

	const stateBytes = int64(42949672960)
	testCases := map[string]struct {
		state    tftypes.Value
		plan     tftypes.Value
		expected types.Int64
	}{
		"size unchanged keeps state": {
			state:    volume(40, stateBytes),
			plan:     volume(40, tftypes.UnknownValue),
			expected: types.Int64Value(stateBytes),
		},
		"size changed stays unknown": {
			state:    volume(40, stateBytes),
			plan:     volume(50, tftypes.UnknownValue),
			expected: types.Int64Unknown(),
		},
		"size unknown stays unknown": {
			state:    volume(40, stateBytes),
			plan:     volume(tftypes.UnknownValue, tftypes.UnknownValue),
			expected: types.Int64Unknown(),
		},
		"create stays unknown": {
			state:    tftypes.NewValue(objectType, nil),
			plan:     volume(40, tftypes.UnknownValue),
			expected: types.Int64Unknown(),
		},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			state := tfsdk.State{Schema: resourceSchema, Raw: testCase.state}
			plan := tfsdk.Plan{Schema: resourceSchema, Raw: testCase.plan}

			stateValue := types.Int64Null()
			if !testCase.state.IsNull() {
				stateValue = types.Int64Value(stateBytes)
			}

			request := planmodifier.Int64Request{
				State:       state,
				Plan:        plan,
				StateValue:  stateValue,
				PlanValue:   types.Int64Unknown(),
				ConfigValue: types.Int64Null(),
			}
			response := &planmodifier.Int64Response{PlanValue: request.PlanValue}

			useStateForUnknownUnlessSizeChanges().PlanModifyInt64(ctx, request, response)

			if response.Diagnostics.HasError() {
				t.Fatalf("unexpected diagnostics: %v", response.Diagnostics)
			}
			if !response.PlanValue.Equal(testCase.expected) {
				t.Fatalf("expected %s, got %s", testCase.expected, response.PlanValue)
			}
		})
	}
}
