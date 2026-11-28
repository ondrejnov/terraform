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
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"lvm": providerserver.NewProtocol6WithError(New("test")()),
}

func TestAccLogicalVolumeResource_basicAndImport(t *testing.T) {
	testAccLogicalVolumeResource(t, false)
}

func TestAccLogicalVolumeResource_ssh(t *testing.T) {
	testAccLogicalVolumeResource(t, true)
}

func testAccLogicalVolumeResource(t *testing.T, remote bool) {
	t.Helper()

	commandDirectory := t.TempDir()
	sshDirectory := t.TempDir()
	stateDirectory := t.TempDir()
	removalMarker := filepath.Join(commandDirectory, "lvremove-called")
	sshMarker := filepath.Join(sshDirectory, "ssh-called")
	t.Setenv("LVM_TEST_STATE_DIRECTORY", stateDirectory)
	t.Setenv("LVM_TEST_REMOVAL_MARKER", removalMarker)
	t.Setenv("LVM_TEST_SSH_MARKER", sshMarker)
	writeFakeLVMCommands(t, commandDirectory)

	sshConfig := ""
	if remote {
		t.Setenv("PATH", sshDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))
		writeFakeSSHCommand(t, sshDirectory)
		sshConfig = `

  ssh {
    host             = "storage.example.com"
    user             = "root"
    port             = 2222
    identity_file    = "/keys/test"
    known_hosts_file = "/keys/known_hosts"
  }`
	}

	resourceName := "lvm_logical_volume.test"
	dependentName := "terraform_data.dependent"
	testConfig := func(name string, size int) string {
		return fmt.Sprintf(`
provider "lvm" {
  command_directory = %[1]q
%[2]s
}

resource "lvm_logical_volume" "test" {
  name         = %[3]q
  size         = %[4]d
  volume_group = "testvg"
}

resource "terraform_data" "dependent" {
  triggers_replace = [
    lvm_logical_volume.test.uuid,
    lvm_logical_volume.test.path,
    lvm_logical_volume.test.id,
  ]
}
`, commandDirectory, sshConfig, name, size)
	}

	updatedChecks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(resourceName, "size", "3"),
		resource.TestCheckResourceAttr(resourceName, "actual_size_bytes", "3221225472"),
		resource.TestCheckResourceAttr(resourceName, "uuid", "testvg-example-uuid"),
		testCheckPathDoesNotExist(removalMarker),
	}
	if remote {
		updatedChecks = append(updatedChecks, testCheckPathExists(sshMarker))
	}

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
				Config: testConfig("example", 2),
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
				// An in-place resize must keep the identity attributes known so
				// that dependents using them as replacement triggers stay untouched.
				Config: testConfig("example", 3),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.StringExact("testvg/example")),
						plancheck.ExpectKnownValue(resourceName, tfjsonpath.New("path"), knownvalue.StringExact("/dev/testvg/example")),
						plancheck.ExpectKnownValue(resourceName, tfjsonpath.New("uuid"), knownvalue.StringExact("testvg-example-uuid")),
						plancheck.ExpectUnknownValue(resourceName, tfjsonpath.New("actual_size_bytes")),
						plancheck.ExpectResourceAction(dependentName, plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(updatedChecks...),
			},
			{
				// Renaming replaces the volume, so its identity must be unknown.
				Config: testConfig("renamed", 3),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectUnknownValue(resourceName, tfjsonpath.New("id")),
						plancheck.ExpectUnknownValue(resourceName, tfjsonpath.New("path")),
						plancheck.ExpectUnknownValue(resourceName, tfjsonpath.New("uuid")),
						plancheck.ExpectUnknownValue(resourceName, tfjsonpath.New("actual_size_bytes")),
						plancheck.ExpectResourceAction(dependentName, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "id", "testvg/renamed"),
					resource.TestCheckResourceAttr(resourceName, "uuid", "testvg-renamed-uuid"),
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

func writeFakeSSHCommand(t *testing.T, directory string) {
	t.Helper()

	contents := `#!/bin/sh
set -eu
touch "$LVM_TEST_SSH_MARKER"
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o|-p|-i) shift 2 ;;
    --) shift; break ;;
    *) printf 'Unexpected SSH argument: %s\n' "$1" >&2; exit 2 ;;
  esac
done
destination="$1"
shift
if [ "$#" -ne 1 ]; then
  printf 'Expected one remote command for %s\n' "$destination" >&2
  exit 2
fi
exec /bin/sh -c "$1"
`
	path := filepath.Join(directory, "ssh")
	if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
		t.Fatalf("writing fake SSH command: %v", err)
	}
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
		"lvresize": `#!/bin/sh
set -eu
size=""
target=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --size) size="$2"; shift 2 ;;
    --yes) shift ;;
    *) target="$1"; shift ;;
  esac
done
volume_group="${target%/*}"
name="${target#*/}"
state="$LVM_TEST_STATE_DIRECTORY/${volume_group}__${name}"
if [ ! -f "$state" ]; then
  printf 'Failed to find logical volume %s\n' "$target" >&2
  exit 5
fi
IFS='|' read -r stored_name stored_volume_group old_size path uuid segment_type < "$state"
size_gib="${size%G}"
size_bytes=$((size_gib * 1073741824))
printf '%s|%s|%s|%s|%s|%s\n' "$stored_name" "$stored_volume_group" "$size_bytes" "$path" "$uuid" "$segment_type" > "$state"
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
touch "$LVM_TEST_REMOVAL_MARKER"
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

func testCheckPathDoesNotExist(path string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("path %q unexpectedly exists", path)
		} else if !os.IsNotExist(err) {
			return err
		}

		return nil
	}
}

func testCheckPathExists(path string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("expected path %q to exist: %w", path, err)
		}

		return nil
	}
}
