# Terraform Provider for LVM

This provider manages Linux LVM logical volumes on the machine where the
Terraform provider process runs.

## Behavior

- creates a logical volume with `lvcreate`;
- refreshes state with `lvs` and detects out-of-band deletion;
- removes a logical volume with `lvremove`;
- imports existing volumes using `volume-group/name`;
- replaces volumes when their name, volume group, or size changes.

Only regular linear logical volumes are supported. Thin, snapshot, cache, and
RAID volumes are rejected. The provider tracks the LVM UUID and refuses to
delete a different volume recreated under the same volume-group/name identity.

The provider executes commands directly without a shell. It does not manage
physical volumes or volume groups and does not connect to remote hosts.

> **Warning:** Destroying or replacing `lvm_logical_volume` permanently removes
> the underlying block device. Back up important data and consider
> `lifecycle { prevent_destroy = true }`.

## Requirements

- Terraform 1.0 or later
- Linux with LVM2 (`lvcreate`, `lvs`, and `lvremove`)
- privileges sufficient to manage LVM, usually root
- Go 1.25.8 or later when building from source

## Example

```hcl
terraform {
  required_providers {
    lvm = {
      source  = "github.com/ondrejnov/lvm"
      version = "0.1.0"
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

The provider is not published to Terraform Registry. Build it into Terraform's
local plugin mirror instead (the example uses version `0.1.0`):

```shell
cd provider-lvm
VERSION=0.1.0
TARGET="$(go env GOOS)_$(go env GOARCH)"
PLUGIN_DIR="$HOME/.terraform.d/plugins/github.com/ondrejnov/lvm/$VERSION/$TARGET"
mkdir -p "$PLUGIN_DIR"
go build -ldflags "-X main.version=$VERSION" \
  -o "$PLUGIN_DIR/terraform-provider-lvm_v$VERSION" .
```

Use the source address `github.com/ondrejnov/lvm` and the same version in the
Terraform configuration, as shown above, then run `terraform init`. Terraform
will discover the provider in the local filesystem mirror without contacting a
provider registry for it.

To migrate a volume created by the legacy Pulumi resource, first remove it from
Pulumi state without deleting it, then import it with
`terraform import lvm_logical_volume.example vg0/example`. Legacy values such
as `"10G"` are represented as numeric GiB values (`size = 10`). Always review
the resulting plan before applying it.
