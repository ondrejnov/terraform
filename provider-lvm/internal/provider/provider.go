// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	providerschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const defaultCommandTimeout = 120

var _ provider.Provider = &lvmProvider{}

type lvmProvider struct {
	version string
}

type lvmProviderModel struct {
	CommandDirectory      types.String `tfsdk:"command_directory"`
	CommandTimeoutSeconds types.Int64  `tfsdk:"command_timeout_seconds"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &lvmProvider{version: version}
	}
}

func (p *lvmProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "lvm"
	resp.Version = p.version
}

func (p *lvmProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = providerschema.Schema{
		Description: "Manages LVM logical volumes on the machine where the Terraform provider runs.",
		Attributes: map[string]providerschema.Attribute{
			"command_directory": providerschema.StringAttribute{
				Optional:    true,
				Description: "Directory containing the lvcreate, lvs, and lvremove executables. When omitted, the provider uses PATH.",
			},
			"command_timeout_seconds": providerschema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("Maximum duration in seconds for each LVM command. Defaults to %d.", defaultCommandTimeout),
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
		},
	}
}

func (p *lvmProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data lvmProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeoutSeconds := int64(defaultCommandTimeout)
	if !data.CommandTimeoutSeconds.IsNull() && !data.CommandTimeoutSeconds.IsUnknown() {
		timeoutSeconds = data.CommandTimeoutSeconds.ValueInt64()
	}

	commandDirectory := ""
	if !data.CommandDirectory.IsNull() && !data.CommandDirectory.IsUnknown() {
		commandDirectory = data.CommandDirectory.ValueString()
	}

	client := newLVMClient(commandDirectory, time.Duration(timeoutSeconds)*time.Second)
	resp.ResourceData = client
}

func (p *lvmProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewLogicalVolumeResource,
	}
}

func (p *lvmProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}
