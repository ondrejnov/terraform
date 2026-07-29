// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	providerschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const defaultCommandTimeout = 120

var _ provider.Provider = &lvmProvider{}

type lvmProvider struct {
	version string
}

type lvmProviderModel struct {
	CommandDirectory      types.String `tfsdk:"command_directory"`
	CommandTimeoutSeconds types.Int64  `tfsdk:"command_timeout_seconds"`
	SSH                   types.Object `tfsdk:"ssh"`
}

type sshProviderModel struct {
	Host           types.String `tfsdk:"host"`
	User           types.String `tfsdk:"user"`
	Port           types.Int64  `tfsdk:"port"`
	IdentityFile   types.String `tfsdk:"identity_file"`
	KnownHostsFile types.String `tfsdk:"known_hosts_file"`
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
		Description: "Manages LVM logical volumes locally or on a remote machine over SSH.",
		Attributes: map[string]providerschema.Attribute{
			"command_directory": providerschema.StringAttribute{
				Optional:    true,
				Description: "Directory containing the lvcreate, lvresize, lvs, and lvremove executables. In SSH mode this is a remote directory. When omitted, the provider uses PATH.",
			},
			"command_timeout_seconds": providerschema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("Maximum duration in seconds for each LVM command. Defaults to %d.", defaultCommandTimeout),
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
		},
		Blocks: map[string]providerschema.Block{
			"ssh": providerschema.SingleNestedBlock{
				Description: "Optional OpenSSH connection used to run all LVM commands on a remote machine. Authentication uses the SSH agent, SSH configuration, or identity_file.",
				Attributes: map[string]providerschema.Attribute{
					"host": providerschema.StringAttribute{
						Optional:    true,
						Description: "Remote hostname, IP address, or SSH configuration host alias. Required when the ssh block is configured.",
						Validators: []validator.String{
							stringvalidator.RegexMatches(regexp.MustCompile(`^[^\s@]+$`), "host must not contain whitespace or @"),
						},
					},
					"user": providerschema.StringAttribute{
						Optional:    true,
						Description: "Remote SSH user. When omitted, OpenSSH configuration or the local username is used.",
						Validators: []validator.String{
							stringvalidator.RegexMatches(regexp.MustCompile(`^[^\s@]+$`), "user must not contain whitespace or @"),
						},
					},
					"port": providerschema.Int64Attribute{
						Optional:    true,
						Description: "Remote SSH port. When omitted, OpenSSH configuration or port 22 is used.",
						Validators: []validator.Int64{
							int64validator.Between(1, 65535),
						},
					},
					"identity_file": providerschema.StringAttribute{
						Optional:    true,
						Description: "Path to a private key passed to OpenSSH with -i. The SSH agent and SSH configuration remain available.",
					},
					"known_hosts_file": providerschema.StringAttribute{
						Optional:    true,
						Description: "Path to the known_hosts file used to verify the remote host key. When omitted, OpenSSH defaults are used.",
						Validators: []validator.String{
							stringvalidator.RegexMatches(regexp.MustCompile(`^[^\x00-\x1f\x7f]+$`), "known_hosts_file must not contain control characters"),
						},
					},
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
	if data.CommandDirectory.IsUnknown() {
		resp.Diagnostics.AddError(
			"Unknown command directory",
			"The command_directory attribute must be known when the provider is configured.",
		)
		return
	}
	if !data.CommandDirectory.IsNull() {
		commandDirectory = data.CommandDirectory.ValueString()
	}

	var runner commandRunner = &execCommandRunner{commandDirectory: commandDirectory}
	if data.SSH.IsUnknown() {
		resp.Diagnostics.AddError(
			"Unknown SSH configuration",
			"The ssh block must be known when the provider is configured.",
		)
		return
	}
	if !data.SSH.IsNull() {
		var sshData sshProviderModel
		resp.Diagnostics.Append(data.SSH.As(ctx, &sshData, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}
		if sshData.Host.IsNull() || sshData.Host.IsUnknown() {
			resp.Diagnostics.AddError(
				"Missing SSH host",
				"The ssh.host attribute must be configured when the ssh block is used.",
			)
			return
		}
		if sshData.User.IsUnknown() || sshData.Port.IsUnknown() || sshData.IdentityFile.IsUnknown() || sshData.KnownHostsFile.IsUnknown() {
			resp.Diagnostics.AddError(
				"Unknown SSH configuration",
				"All attributes in the ssh block must be known when the provider is configured.",
			)
			return
		}

		runner = &sshCommandRunner{
			commandDirectory: commandDirectory,
			host:             sshData.Host.ValueString(),
			user:             sshData.User.ValueString(),
			port:             sshData.Port.ValueInt64(),
			identityFile:     sshData.IdentityFile.ValueString(),
			knownHostsFile:   sshData.KnownHostsFile.ValueString(),
		}
	}

	client := newLVMClient(runner, time.Duration(timeoutSeconds)*time.Second)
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
