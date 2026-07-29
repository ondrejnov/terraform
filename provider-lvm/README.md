# Terraform Provider for LVM

This provider manages Linux LVM logical volumes locally or on a remote machine
over SSH.

## Behavior

- creates a logical volume with `lvcreate`;
- extends a logical volume in place with `lvresize` when `size` increases;
- refreshes state with `lvs` and detects out-of-band deletion;
- removes a logical volume with `lvremove`;
- imports existing volumes using `volume-group/name`;
- replaces volumes when their name or volume group changes.

Only regular linear logical volumes are supported. Thin, snapshot, cache, and
RAID volumes are rejected. Shrinking is rejected because reducing a block
device without coordinating with its filesystem can destroy data. The provider
tracks the LVM UUID and refuses to modify or delete a different volume recreated
under the same volume-group/name identity.

In local mode the provider executes commands directly without a shell. In SSH
mode it safely quotes each argument before passing the command to the remote
shell used by OpenSSH. It does not manage physical volumes, volume groups, or
filesystems. Extending a logical volume does not extend the filesystem stored
on it.

> **Warning:** Destroying or replacing `lvm_logical_volume` permanently removes
> the underlying block device. Back up important data and consider
> `lifecycle { prevent_destroy = true }`.

## Requirements

- Terraform 1.0 or later
- Linux with LVM2 (`lvcreate`, `lvresize`, `lvs`, and `lvremove`)
- privileges sufficient to manage LVM, usually root
- OpenSSH client (`ssh`) when managing a remote machine
- Go 1.25.8 or later when building from source

## Example

```hcl
terraform {
  required_providers {
    lvm = {
      source  = "github.com/ondrejnov/lvm"
      version = "0.4.0"
    }
  }
}

provider "lvm" {}

resource "lvm_logical_volume" "example" {
  name         = "example"
  size         = 10
  volume_group = "vg0"
}
```

To manage LVM on a remote host, configure the optional `ssh` block:

```hcl
provider "lvm" {
  ssh {
    host             = "storage.example.com"
    user             = "root"
    port             = 22
    identity_file    = pathexpand("~/.ssh/id_ed25519")
    known_hosts_file = pathexpand("~/.ssh/known_hosts")
  }
}
```

The provider starts a separate non-interactive OpenSSH connection for each LVM
command. `BatchMode=yes` prevents password prompts and
`StrictHostKeyChecking=yes` prevents unverified host keys. When optional SSH
attributes are omitted, settings from the SSH agent, `~/.ssh/config`, and the
standard known-hosts files are used. The remote user must be allowed to run the
LVM commands and must have a Bourne-compatible login shell; the provider does
not invoke `sudo`.

Changing between local and SSH mode, or changing the SSH host, user, or port,
retargets every resource using that provider configuration. Terraform cannot
remove a volume from the previous machine after it has been retargeted. Use
provider aliases for multiple machines and move or remove state deliberately
when migrating an existing volume to another provider configuration.

## Development

From the repository root:

```shell
cd provider-lvm
go test ./...
go vet ./...
go build ./...
```

The acceptance test uses isolated fake LVM commands and does not touch host
storage:

```shell
TF_ACC=1 go test ./internal/provider -run TestAcc -v
```

## Local installation

The provider is not published to Terraform Registry. The Linux AMD64 archive
for version `0.4.0` is available from
[`terraform-provider-lvm_0.4.0_linux_amd64.zip`](https://github.com/ondrejnov/terraform/releases/download/lvm-v0.4.0/terraform-provider-lvm_0.4.0_linux_amd64.zip).
Install it into Terraform's local plugin mirror:

```shell
VERSION=0.4.0
ARCH=amd64 # Use arm64 on an ARM server.
ASSET="terraform-provider-lvm_${VERSION}_linux_${ARCH}.zip"
PLUGIN_DIR="$HOME/.terraform.d/plugins/github.com/ondrejnov/lvm/$VERSION/linux_$ARCH"
TMP_DIR="$(mktemp -d)"

curl -fL -o "$TMP_DIR/$ASSET" \
  "https://github.com/ondrejnov/terraform/releases/download/lvm-v${VERSION}/$ASSET"
curl -fL -o "$TMP_DIR/checksums" \
  "https://github.com/ondrejnov/terraform/releases/download/lvm-v${VERSION}/terraform-provider-lvm_${VERSION}_SHA256SUMS"
(cd "$TMP_DIR" && sha256sum --check --ignore-missing checksums)
mkdir -p "$PLUGIN_DIR"
unzip "$TMP_DIR/$ASSET" -d "$PLUGIN_DIR"
rm -rf "$TMP_DIR"
```

Use the source address `github.com/ondrejnov/lvm` and the same version in the
Terraform configuration, as shown above, then run `terraform init`. Terraform
will discover the provider in the local filesystem mirror without contacting a
provider registry for it.

To create a release, push a provider-specific version tag:

```shell
git tag lvm-v0.4.0
git push origin lvm-v0.4.0
```

The GitHub Actions workflow tests the provider and publishes Linux AMD64 and
ARM64 archives with SHA-256 checksums. It can also be started manually from the
Actions tab with a version number.

To build from source instead, run:

```shell
cd provider-lvm
VERSION=0.4.0
TARGET="$(go env GOOS)_$(go env GOARCH)"
PLUGIN_DIR="$HOME/.terraform.d/plugins/github.com/ondrejnov/lvm/$VERSION/$TARGET"
mkdir -p "$PLUGIN_DIR"
go build -ldflags "-X main.version=$VERSION" \
  -o "$PLUGIN_DIR/terraform-provider-lvm_v$VERSION" .
```

To migrate a volume created by the legacy Pulumi resource, first remove it from
Pulumi state without deleting it, then import it with
`terraform import lvm_logical_volume.example vg0/example`. Legacy values such
as `"10G"` are represented as numeric GiB values (`size = 10`). Always review
the resulting plan before applying it.
