// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"lvm": providerserver.NewProtocol6WithError(New("test")()),
}

func TestAccLogicalVolumeResource_basicAndImport(t *testing.T) {
	commandDirectory := t.TempDir()
	stateDirectory := t.TempDir()
	t.Setenv("LVM_TEST_STATE_DIRECTORY", stateDirectory)
	writeFakeLVMCommands(t, commandDirectory)

	resourceName := "lvm_logical_volume.test"
	config := fmt.Sprintf(`
provider "lvm" {
  command_directory = %[1]q
}

resource "lvm_logical_volume" "test" {
  name         = "example"
  size         = 2
  volume_group = "testvg"
}
`, commandDirectory)
	updatedConfig := fmt.Sprintf(`
provider "lvm" {
  command_directory = %[1]q
}

resource "lvm_logical_volume" "test" {
  name         = "example"
  size         = 3
  volume_group = "testvg"
}
`, commandDirectory)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			entries, err := os.ReadDir(stateDirectory)
			if err != nil {
				return err
			}
			if len(entries) != 0 {
				return fmt.Errorf("fake LVM state still contains %d volume(s)", len(entries))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", "testvg/example"),
					resource.TestCheckResourceAttr(resourceName, "name", "example"),
					resource.TestCheckResourceAttr(resourceName, "size", "2"),
					resource.TestCheckResourceAttr(resourceName, "volume_group", "testvg"),
					resource.TestCheckResourceAttr(resourceName, "path", "/dev/testvg/example"),
					resource.TestCheckResourceAttr(resourceName, "uuid", "testvg-example-uuid"),
					resource.TestCheckResourceAttr(resourceName, "actual_size_bytes", "2147483648"),
				),
			},
			{
				Config: updatedConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "size", "3"),
					resource.TestCheckResourceAttr(resourceName, "actual_size_bytes", "3221225472"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func writeFakeLVMCommands(t *testing.T, directory string) {
	t.Helper()

	commands := map[string]string{
		"lvcreate": `#!/bin/sh
set -eu
size=""
name=""
volume_group=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --size) size="$2"; shift 2 ;;
    --name) name="$2"; shift 2 ;;
    --wipesignatures|--zero) shift 2 ;;
    --yes) shift ;;
    *) volume_group="$1"; shift ;;
  esac
done
size_gib="${size%G}"
size_bytes=$((size_gib * 1073741824))
printf '%s|%s|%s|/dev/%s/%s|%s-%s-uuid|linear\n' "$name" "$volume_group" "$size_bytes" "$volume_group" "$name" "$volume_group" "$name" > "$LVM_TEST_STATE_DIRECTORY/${volume_group}__${name}"
`,
		"lvs": `#!/bin/sh
set -eu
for target do :; done
volume_group="${target%/*}"
name="${target#*/}"
state="$LVM_TEST_STATE_DIRECTORY/${volume_group}__${name}"
if [ ! -f "$state" ]; then
  printf 'Failed to find logical volume %s\n' "$target" >&2
  exit 5
fi
cat "$state"
`,
		"lvremove": `#!/bin/sh
set -eu
for target do :; done
volume_group="${target%/*}"
name="${target#*/}"
state="$LVM_TEST_STATE_DIRECTORY/${volume_group}__${name}"
if [ ! -f "$state" ]; then
  printf 'Failed to find logical volume %s\n' "$target" >&2
  exit 5
fi
rm "$state"
`,
	}

	for name, contents := range commands {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
			t.Fatalf("writing fake %s command: %v", name, err)
		}
	}
}
