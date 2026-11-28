// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &logicalVolumeResource{}
	_ resource.ResourceWithConfigure   = &logicalVolumeResource{}
	_ resource.ResourceWithImportState = &logicalVolumeResource{}
)

var lvmNamePattern = regexp.MustCompile(`^[A-Za-z0-9_+][A-Za-z0-9_.+-]*$`)

type logicalVolumeResource struct {
	client *lvmClient
}

type logicalVolumeResourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Size            types.Int64  `tfsdk:"size"`
	VolumeGroup     types.String `tfsdk:"volume_group"`
	Path            types.String `tfsdk:"path"`
	UUID            types.String `tfsdk:"uuid"`
	ActualSizeBytes types.Int64  `tfsdk:"actual_size_bytes"`
}

func NewLogicalVolumeResource() resource.Resource {
	return &logicalVolumeResource{}
}

func (r *logicalVolumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_logical_volume"
}

func (r *logicalVolumeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nameValidators := []validator.String{
		stringvalidator.LengthBetween(1, 127),
		stringvalidator.RegexMatches(lvmNamePattern, "must contain only letters, numbers, underscore, plus, period, and hyphen, and must not begin with a period or hyphen"),
	}

	resp.Schema = schema.Schema{
		Description: "Creates, extends, and removes an LVM logical volume. Changes to its name or volume group replace the volume.",
		Attributes: map[string]schema.Attribute{
			"actual_size_bytes": schema.Int64Attribute{
				Computed:    true,
				Description: "Actual logical volume allocation in bytes as reported by LVM. Unknown during planning only when the volume is resized or replaced.",
				PlanModifiers: []planmodifier.Int64{
					useStateForUnknownUnlessSizeChanges(),
				},
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Logical volume identifier in volume-group/name format.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the logical volume.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: nameValidators,
			},
			"size": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(10),
				Description: "Logical volume size in GiB. Defaults to 10. Increasing the size extends the volume in place; shrinking is not supported.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"volume_group": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("vg0"),
				Description: "Name of the existing LVM volume group. Defaults to vg0.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: nameValidators,
			},
			"path": schema.StringAttribute{
				Computed:    true,
				Description: "Device path reported by LVM, such as /dev/vg0/example.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"uuid": schema.StringAttribute{
				Computed:    true,
				Description: "LVM logical volume UUID used to prevent deletion of a different volume recreated under the same name.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *logicalVolumeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*lvmClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected resource configuration type",
			fmt.Sprintf("Expected *lvmClient, got %T. Report this issue to the provider maintainers.", req.ProviderData),
		)
		return
	}

	r.client = client
}

func (r *logicalVolumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan logicalVolumeResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volumeGroup := plan.VolumeGroup.ValueString()
	name := plan.Name.ValueString()
	volume, exists, err := r.client.readLogicalVolume(ctx, volumeGroup, name)
	if err != nil {
		resp.Diagnostics.AddError("Unable to check logical volume before creation", err.Error())
		return
	}
	if exists {
		resp.Diagnostics.AddError(
			"Logical volume already exists",
			fmt.Sprintf("Logical volume %q already exists with UUID %q. Import it instead of creating it.", logicalVolumeID(volumeGroup, name), volume.UUID),
		)
		return
	}

	if err := r.client.createLogicalVolume(ctx, volumeGroup, name, plan.Size.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Unable to create logical volume", err.Error())
		return
	}

	plan.ID = types.StringValue(logicalVolumeID(volumeGroup, name))
	plan.Path = types.StringValue(fmt.Sprintf("/dev/%s/%s", volumeGroup, name))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volume, exists, err = r.client.readLogicalVolume(ctx, volumeGroup, name)
	if err != nil || !exists {
		detail := fmt.Sprintf("Logical volume %q was created but could not be verified. Import it before retrying to avoid creating or deleting the wrong volume.", logicalVolumeID(volumeGroup, name))
		if err != nil {
			detail += " Verification error: " + err.Error()
		}
		resp.Diagnostics.AddError("Unable to verify created logical volume", detail)
		return
	}

	setLogicalVolumeState(&plan, volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *logicalVolumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state logicalVolumeResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volumeGroup, name, diagnostics := identifiersFromState(state)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}

	volume, exists, err := r.client.readLogicalVolume(ctx, volumeGroup, name)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read logical volume", err.Error())
		return
	}
	if !exists {
		resp.State.RemoveResource(ctx)
		return
	}
	if !state.UUID.IsNull() && !state.UUID.IsUnknown() && state.UUID.ValueString() != "" && state.UUID.ValueString() != volume.UUID {
		resp.Diagnostics.AddError(
			"Logical volume identity changed",
			fmt.Sprintf("Refusing to adopt logical volume %q: state UUID is %q, but LVM reports %q.", logicalVolumeID(volumeGroup, name), state.UUID.ValueString(), volume.UUID),
		)
		return
	}

	setLogicalVolumeState(&state, volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *logicalVolumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan logicalVolumeResourceModel
	var state logicalVolumeResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volumeGroup, name, diagnostics := identifiersFromState(state)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}

	expectedUUID := ""
	if !state.UUID.IsNull() && !state.UUID.IsUnknown() {
		expectedUUID = state.UUID.ValueString()
	}
	if err := r.client.resizeLogicalVolume(ctx, volumeGroup, name, expectedUUID, plan.Size.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Unable to resize logical volume", err.Error())
		return
	}

	volume, exists, err := r.client.readLogicalVolume(ctx, volumeGroup, name)
	if err != nil {
		resp.Diagnostics.AddError("Unable to verify resized logical volume", err.Error())
		return
	}
	if !exists {
		resp.Diagnostics.AddError(
			"Unable to verify resized logical volume",
			fmt.Sprintf("Logical volume %q disappeared after resizing.", logicalVolumeID(volumeGroup, name)),
		)
		return
	}
	if expectedUUID != "" && volume.UUID != expectedUUID {
		resp.Diagnostics.AddError(
			"Logical volume identity changed",
			fmt.Sprintf("Refusing to adopt logical volume %q after resizing: state UUID is %q, but LVM reports %q.", logicalVolumeID(volumeGroup, name), expectedUUID, volume.UUID),
		)
		return
	}

	setLogicalVolumeState(&plan, volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *logicalVolumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state logicalVolumeResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	volumeGroup, name, diagnostics := identifiersFromState(state)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}

	expectedUUID := ""
	if !state.UUID.IsNull() && !state.UUID.IsUnknown() {
		expectedUUID = state.UUID.ValueString()
	}
	if err := r.client.removeLogicalVolume(ctx, volumeGroup, name, expectedUUID); err != nil {
		resp.Diagnostics.AddError("Unable to remove logical volume", err.Error())
	}
}

func (r *logicalVolumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	volumeGroup, name, err := parseLogicalVolumeID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid logical volume import identifier", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), logicalVolumeID(volumeGroup, name))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("volume_group"), volumeGroup)...)
}

func identifiersFromState(state logicalVolumeResourceModel) (string, string, diag.Diagnostics) {
	if !state.ID.IsNull() && !state.ID.IsUnknown() && state.ID.ValueString() != "" {
		volumeGroup, name, err := parseLogicalVolumeID(state.ID.ValueString())
		if err != nil {
			var diagnostics diag.Diagnostics
			diagnostics.AddError("Invalid logical volume state identifier", err.Error())
			return "", "", diagnostics
		}

		return volumeGroup, name, nil
	}

	return state.VolumeGroup.ValueString(), state.Name.ValueString(), nil
}

func parseLogicalVolumeID(id string) (string, string, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("expected an identifier in volume-group/name format, got %q", id)
	}
	for _, part := range parts {
		if len(part) > 127 || !lvmNamePattern.MatchString(part) {
			return "", "", fmt.Errorf("identifier component %q is not a valid LVM name", part)
		}
	}

	return parts[0], parts[1], nil
}

func setLogicalVolumeState(state *logicalVolumeResourceModel, volume *logicalVolume) {
	state.ID = types.StringValue(logicalVolumeID(volume.VolumeGroup, volume.Name))
	state.Name = types.StringValue(volume.Name)
	state.Size = types.Int64Value(volume.SizeGiB)
	state.VolumeGroup = types.StringValue(volume.VolumeGroup)
	state.Path = types.StringValue(volume.Path)
	state.UUID = types.StringValue(volume.UUID)
	state.ActualSizeBytes = types.Int64Value(volume.ActualSizeBytes)
}
