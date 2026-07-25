# Terraform Provider for LVM

This provider manages Linux LVM logical volumes on the machine where the
Terraform provider process runs. It is a Terraform Plugin Framework replacement
for the legacy Pulumi dynamic resource in `infra2/legacy/pulumi_lvm.py`.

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
      source = "infra2/lvm"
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

```shell
go test ./...
go vet ./...
go build ./...
```

The acceptance test uses isolated fake LVM commands and does not touch host
storage:

```shell
TF_ACC=1 go test ./internal/provider -run TestAcc -v
```

Before publishing, confirm that the Go module path and Registry address use the
intended organization namespace.

To migrate a volume created by the legacy Pulumi resource, first remove it from
Pulumi state without deleting it, then import it with
`terraform import lvm_logical_volume.example vg0/example`. Legacy values such
as `"10G"` are represented as numeric GiB values (`size = 10`). Always review
the resulting plan before applying it.
