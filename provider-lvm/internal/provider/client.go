// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const bytesPerGiB = int64(1024 * 1024 * 1024)

type commandRunner interface {
	Run(context.Context, string, ...string) (string, error)
}

type execCommandRunner struct {
	commandDirectory string
}

type commandError struct {
	command string
	stderr  string
	err     error
}

func (e *commandError) Error() string {
	if e.stderr == "" {
		return fmt.Sprintf("%s failed: %v", e.command, e.err)
	}

	return fmt.Sprintf("%s failed: %s", e.command, e.stderr)
}

func (e *commandError) Unwrap() error {
	return e.err
}

func (r *execCommandRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	command := name
	if r.commandDirectory != "" {
		command = filepath.Join(r.commandDirectory, name)
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return "", &commandError{
			command: name,
			stderr:  strings.TrimSpace(stderr.String()),
			err:     err,
		}
	}

	return string(output), nil
}

type lvmClient struct {
	runner  commandRunner
	timeout time.Duration
}

type logicalVolume struct {
	Name            string
	VolumeGroup     string
	SizeGiB         int64
	ActualSizeBytes int64
	Path            string
	UUID            string
	SegmentType     string
}

func newLVMClient(runner commandRunner, timeout time.Duration) *lvmClient {
	return &lvmClient{
		runner:  runner,
		timeout: timeout,
	}
}

func (c *lvmClient) createLogicalVolume(ctx context.Context, volumeGroup, name string, sizeGiB int64) error {
	_, err := c.run(ctx, "lvcreate",
		"--size", fmt.Sprintf("%dG", sizeGiB),
		"--name", name,
		"--wipesignatures", "y",
		"--yes",
		"--zero", "y",
		volumeGroup,
	)
	if err != nil {
		return fmt.Errorf("creating logical volume %q: %w", logicalVolumeID(volumeGroup, name), err)
	}

	return nil
}

func (c *lvmClient) readLogicalVolume(ctx context.Context, volumeGroup, name string) (*logicalVolume, bool, error) {
	output, err := c.run(ctx, "lvs",
		"--noheadings",
		"--separator", "|",
		"--units", "b",
		"--nosuffix",
		"--options", "lv_name,vg_name,lv_size,lv_path,lv_uuid,segtype",
		logicalVolumeID(volumeGroup, name),
	)
	if err != nil {
		if isLogicalVolumeNotFound(err) {
			return nil, false, nil
		}

		return nil, false, fmt.Errorf("reading logical volume %q: %w", logicalVolumeID(volumeGroup, name), err)
	}

	volume, err := parseLogicalVolume(output)
	if err != nil {
		return nil, false, fmt.Errorf("reading logical volume %q: %w", logicalVolumeID(volumeGroup, name), err)
	}

	if volume.VolumeGroup != volumeGroup || volume.Name != name {
		return nil, false, fmt.Errorf(
			"reading logical volume %q: lvs returned unexpected identity %q",
			logicalVolumeID(volumeGroup, name),
			logicalVolumeID(volume.VolumeGroup, volume.Name),
		)
	}
	if volume.SegmentType != "linear" {
		return nil, false, fmt.Errorf(
			"reading logical volume %q: segment type %q is unsupported; only linear logical volumes are managed",
			logicalVolumeID(volumeGroup, name),
			volume.SegmentType,
		)
	}

	return volume, true, nil
}

func (c *lvmClient) resizeLogicalVolume(ctx context.Context, volumeGroup, name, expectedUUID string, sizeGiB int64) error {
	if sizeGiB <= 0 || sizeGiB > int64(^uint64(0)>>1)/bytesPerGiB {
		return fmt.Errorf("invalid logical volume size %d GiB", sizeGiB)
	}

	volume, exists, err := c.readLogicalVolume(ctx, volumeGroup, name)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("logical volume %q does not exist", logicalVolumeID(volumeGroup, name))
	}
	if expectedUUID != "" && volume.UUID != expectedUUID {
		return fmt.Errorf(
			"refusing to resize logical volume %q: expected UUID %q, found %q",
			logicalVolumeID(volumeGroup, name),
			expectedUUID,
			volume.UUID,
		)
	}

	targetBytes := sizeGiB * bytesPerGiB
	if targetBytes < volume.ActualSizeBytes {
		return fmt.Errorf(
			"refusing to shrink logical volume %q from %d bytes to %d bytes; shrinking is not supported because it can destroy data",
			logicalVolumeID(volumeGroup, name),
			volume.ActualSizeBytes,
			targetBytes,
		)
	}
	if targetBytes == volume.ActualSizeBytes {
		return nil
	}

	_, err = c.run(ctx, "lvresize", "--size", fmt.Sprintf("%dG", sizeGiB), "--yes", logicalVolumeID(volumeGroup, name))
	if err != nil {
		return fmt.Errorf("resizing logical volume %q: %w", logicalVolumeID(volumeGroup, name), err)
	}

	return nil
}

func (c *lvmClient) removeLogicalVolume(ctx context.Context, volumeGroup, name, expectedUUID string) error {
	volume, exists, err := c.readLogicalVolume(ctx, volumeGroup, name)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if expectedUUID != "" && volume.UUID != expectedUUID {
		return fmt.Errorf(
			"refusing to remove logical volume %q: expected UUID %q, found %q",
			logicalVolumeID(volumeGroup, name),
			expectedUUID,
			volume.UUID,
		)
	}

	_, err = c.run(ctx, "lvremove", "--yes", logicalVolumeID(volumeGroup, name))
	if err != nil {
		if isLogicalVolumeNotFound(err) {
			return nil
		}

		return fmt.Errorf("removing logical volume %q: %w", logicalVolumeID(volumeGroup, name), err)
	}

	return nil
}

func (c *lvmClient) run(ctx context.Context, name string, args ...string) (string, error) {
	commandContext, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	output, err := c.runner.Run(commandContext, name, args...)
	if err != nil && errors.Is(commandContext.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("command timed out after %s: %w", c.timeout, err)
	}

	return output, err
}

func parseLogicalVolume(output string) (*logicalVolume, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil, errors.New("lvs returned an empty result")
	}

	var volume *logicalVolume
	for index, line := range strings.Split(output, "\n") {
		segment, err := parseLogicalVolumeLine(line)
		if err != nil {
			return nil, fmt.Errorf("invalid lvs result on line %d: %w", index+1, err)
		}
		if volume == nil {
			volume = segment
			continue
		}
		if *segment != *volume {
			return nil, fmt.Errorf("inconsistent lvs result on line %d", index+1)
		}
	}

	return volume, nil
}

func parseLogicalVolumeLine(line string) (*logicalVolume, error) {
	fields := strings.Split(line, "|")
	if len(fields) != 6 {
		return nil, fmt.Errorf("unexpected lvs result with %d fields", len(fields))
	}
	for index := range fields {
		fields[index] = strings.TrimSpace(fields[index])
	}

	sizeBytes, err := parseLVMByteCount(fields[2])
	if err != nil || sizeBytes <= 0 {
		return nil, fmt.Errorf("invalid logical volume size %q", fields[2])
	}

	return &logicalVolume{
		Name:            fields[0],
		VolumeGroup:     fields[1],
		SizeGiB:         (sizeBytes + bytesPerGiB - 1) / bytesPerGiB,
		ActualSizeBytes: sizeBytes,
		Path:            fields[3],
		UUID:            fields[4],
		SegmentType:     fields[5],
	}, nil
}

func parseLVMByteCount(value string) (int64, error) {
	integerPart, fractionalPart, _ := strings.Cut(strings.TrimSpace(value), ".")
	if fractionalPart != "" && strings.Trim(fractionalPart, "0") != "" {
		return 0, fmt.Errorf("fractional byte count %q", value)
	}

	return strconv.ParseInt(integerPart, 10, 64)
}

func isLogicalVolumeNotFound(err error) bool {
	var commandErr *commandError
	if !errors.As(err, &commandErr) {
		return false
	}

	stderr := strings.ToLower(commandErr.stderr)
	return strings.Contains(stderr, "failed to find logical volume") ||
		strings.Contains(stderr, "logical volume") && strings.Contains(stderr, "not found") ||
		strings.Contains(stderr, "volume group") && strings.Contains(stderr, "not found")
}

func logicalVolumeID(volumeGroup, name string) string {
	return volumeGroup + "/" + name
}
