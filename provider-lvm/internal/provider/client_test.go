// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type runnerCall struct {
	name string
	args []string
}

type fakeCommandRunner struct {
	output string
	err    error
	calls  []runnerCall
}

func (r *fakeCommandRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	r.calls = append(r.calls, runnerCall{name: name, args: args})
	return r.output, r.err
}

func TestLVMClientCreateLogicalVolume(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{}
	client := &lvmClient{runner: runner, timeout: time.Second}

	if err := client.createLogicalVolume(context.Background(), "vg0", "example", 10); err != nil {
		t.Fatalf("createLogicalVolume returned an error: %v", err)
	}

	want := []runnerCall{{
		name: "lvcreate",
		args: []string{"--size", "10G", "--name", "example", "--wipesignatures", "y", "--yes", "--zero", "y", "vg0"},
	}}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("unexpected command calls: got %#v, want %#v", runner.calls, want)
	}
}

func TestLVMClientReadLogicalVolume(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{output: " example | vg0 | 10737418240.00 | /dev/vg0/example | test-uuid | linear\n"}
	client := &lvmClient{runner: runner, timeout: time.Second}

	volume, exists, err := client.readLogicalVolume(context.Background(), "vg0", "example")
	if err != nil {
		t.Fatalf("readLogicalVolume returned an error: %v", err)
	}
	if !exists {
		t.Fatal("readLogicalVolume unexpectedly reported that the volume does not exist")
	}

	want := &logicalVolume{Name: "example", VolumeGroup: "vg0", SizeGiB: 10, ActualSizeBytes: 10737418240, Path: "/dev/vg0/example", UUID: "test-uuid", SegmentType: "linear"}
	if !reflect.DeepEqual(volume, want) {
		t.Fatalf("unexpected volume: got %#v, want %#v", volume, want)
	}
}

func TestLVMClientReadMultiSegmentLogicalVolume(t *testing.T) {
	t.Parallel()

	line := " example | vg0 | 10737418240 | /dev/vg0/example | test-uuid | linear\n"
	runner := &fakeCommandRunner{output: line + line}
	client := &lvmClient{runner: runner, timeout: time.Second}

	volume, exists, err := client.readLogicalVolume(context.Background(), "vg0", "example")
	if err != nil {
		t.Fatalf("readLogicalVolume returned an error: %v", err)
	}
	if !exists {
		t.Fatal("readLogicalVolume unexpectedly reported that the volume does not exist")
	}

	want := &logicalVolume{Name: "example", VolumeGroup: "vg0", SizeGiB: 10, ActualSizeBytes: 10737418240, Path: "/dev/vg0/example", UUID: "test-uuid", SegmentType: "linear"}
	if !reflect.DeepEqual(volume, want) {
		t.Fatalf("unexpected volume: got %#v, want %#v", volume, want)
	}
}

func TestLVMClientResizeLogicalVolume(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{output: " example | vg0 | 2147483648 | /dev/vg0/example | test-uuid | linear\n"}
	client := &lvmClient{runner: runner, timeout: time.Second}

	if err := client.resizeLogicalVolume(context.Background(), "vg0", "example", "test-uuid", 3); err != nil {
		t.Fatalf("resizeLogicalVolume returned an error: %v", err)
	}

	if len(runner.calls) != 2 {
		t.Fatalf("unexpected command calls: %#v", runner.calls)
	}
	want := runnerCall{name: "lvresize", args: []string{"--size", "3G", "--yes", "vg0/example"}}
	if !reflect.DeepEqual(runner.calls[1], want) {
		t.Fatalf("unexpected resize command: got %#v, want %#v", runner.calls[1], want)
	}
}

func TestLVMClientRefusesShrink(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{output: " example | vg0 | 3221225472 | /dev/vg0/example | test-uuid | linear\n"}
	client := &lvmClient{runner: runner, timeout: time.Second}

	if err := client.resizeLogicalVolume(context.Background(), "vg0", "example", "test-uuid", 2); err == nil {
		t.Fatal("resizeLogicalVolume unexpectedly accepted shrinking")
	}
	if len(runner.calls) != 1 || runner.calls[0].name != "lvs" {
		t.Fatalf("unexpected command calls: %#v", runner.calls)
	}
}

func TestLVMClientReadMissingVolumeGroup(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{err: &commandError{
		command: "lvs",
		stderr:  `Volume group "missing" not found`,
		err:     errors.New("exit status 5"),
	}}
	client := &lvmClient{runner: runner, timeout: time.Second}

	volume, exists, err := client.readLogicalVolume(context.Background(), "missing", "example")
	if err != nil {
		t.Fatalf("readLogicalVolume returned an error: %v", err)
	}
	if exists || volume != nil {
		t.Fatalf("expected a missing volume group, got volume=%#v exists=%t", volume, exists)
	}
}

func TestLVMClientRejectsUnsupportedSegmentType(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{output: " example | vg0 | 10737418240 | /dev/vg0/example | test-uuid | thin\n"}
	client := &lvmClient{runner: runner, timeout: time.Second}

	if _, _, err := client.readLogicalVolume(context.Background(), "vg0", "example"); err == nil {
		t.Fatal("readLogicalVolume unexpectedly accepted a thin logical volume")
	}
}

func TestLVMClientRefusesDeleteOnUUIDMismatch(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{output: " example | vg0 | 10737418240 | /dev/vg0/example | replacement-uuid | linear\n"}
	client := &lvmClient{runner: runner, timeout: time.Second}

	if err := client.removeLogicalVolume(context.Background(), "vg0", "example", "original-uuid"); err == nil {
		t.Fatal("removeLogicalVolume unexpectedly accepted a UUID mismatch")
	}
	if len(runner.calls) != 1 || runner.calls[0].name != "lvs" {
		t.Fatalf("unexpected command calls: %#v", runner.calls)
	}
}

func TestLVMClientReadLogicalVolumeNotFound(t *testing.T) {
	t.Parallel()

	runner := &fakeCommandRunner{err: &commandError{
		command: "lvs",
		stderr:  "Failed to find logical volume vg0/missing",
		err:     errors.New("exit status 5"),
	}}
	client := &lvmClient{runner: runner, timeout: time.Second}

	volume, exists, err := client.readLogicalVolume(context.Background(), "vg0", "missing")
	if err != nil {
		t.Fatalf("readLogicalVolume returned an error: %v", err)
	}
	if exists || volume != nil {
		t.Fatalf("expected a missing volume, got volume=%#v exists=%t", volume, exists)
	}
}

func TestParseLogicalVolumeRejectsMalformedOutput(t *testing.T) {
	t.Parallel()

	if _, err := parseLogicalVolume("not|enough|fields"); err == nil {
		t.Fatal("parseLogicalVolume unexpectedly accepted malformed output")
	}
}

func TestParseLogicalVolumeRejectsInconsistentSegments(t *testing.T) {
	t.Parallel()

	output := "example|vg0|10737418240|/dev/vg0/example|test-uuid|linear\n" +
		"example|vg0|10737418240|/dev/vg0/example|test-uuid|thin\n"
	if _, err := parseLogicalVolume(output); err == nil {
		t.Fatal("parseLogicalVolume unexpectedly accepted inconsistent segments")
	}
}

func TestParseLogicalVolumeID(t *testing.T) {
	t.Parallel()

	volumeGroup, name, err := parseLogicalVolumeID("vg0/example")
	if err != nil {
		t.Fatalf("parseLogicalVolumeID returned an error: %v", err)
	}
	if volumeGroup != "vg0" || name != "example" {
		t.Fatalf("unexpected parsed identifier: %q/%q", volumeGroup, name)
	}

	if _, _, err := parseLogicalVolumeID("invalid"); err == nil {
		t.Fatal("parseLogicalVolumeID unexpectedly accepted an invalid identifier")
	}
}
