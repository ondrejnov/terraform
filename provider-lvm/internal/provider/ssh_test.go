// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSSHCommandRunnerArguments(t *testing.T) {
	t.Parallel()

	runner := &sshCommandRunner{
		commandDirectory: "/opt/lvm tools",
		host:             "storage.example.com",
		user:             "root",
		port:             2222,
		identityFile:     "/keys/storage key",
		knownHostsFile:   "/keys/known hosts",
	}

	got, err := runner.arguments("lvcreate", "--name", "data's volume", "vg0")
	if err != nil {
		t.Fatalf("arguments returned an error: %v", err)
	}
	want := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
		"-p", "2222",
		"-i", "/keys/storage key",
		"-o", `UserKnownHostsFile="/keys/known hosts"`,
		"--",
		"root@storage.example.com",
		`LC_ALL=C '/opt/lvm tools/lvcreate' '--name' 'data'"'"'s volume' 'vg0'`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected SSH arguments: got %#v, want %#v", got, want)
	}
}

func TestSSHCommandRunnerUsesOpenSSHDefaults(t *testing.T) {
	t.Parallel()

	runner := &sshCommandRunner{host: "storage"}
	got, err := runner.arguments("lvs", "vg0/example")
	if err != nil {
		t.Fatalf("arguments returned an error: %v", err)
	}
	want := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
		"--",
		"storage",
		"LC_ALL=C 'lvs' 'vg0/example'",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected SSH arguments: got %#v, want %#v", got, want)
	}
}

func TestSSHCommandRunnerRejectsKnownHostsOptionInjection(t *testing.T) {
	t.Parallel()

	runner := &sshCommandRunner{
		host:           "storage",
		knownHostsFile: "/tmp/known_hosts\nProxyCommand=malicious-command",
	}
	if _, err := runner.arguments("lvs"); err == nil {
		t.Fatal("arguments unexpectedly accepted a control character in known_hosts_file")
	}
}

func TestSSHCommandRunnerReturnsCommandError(t *testing.T) {
	t.Parallel()

	executable := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nprintf 'remote failure\\n' >&2\nexit 7\n"), 0o700); err != nil {
		t.Fatalf("writing fake SSH executable: %v", err)
	}

	runner := &sshCommandRunner{host: "storage", sshExecutable: executable}
	_, err := runner.Run(context.Background(), "lvs", "vg0/example")
	if err == nil {
		t.Fatal("Run unexpectedly succeeded")
	}

	var commandErr *commandError
	if !errors.As(err, &commandErr) {
		t.Fatalf("Run returned %T, want *commandError", err)
	}
	if commandErr.command != "lvs" || commandErr.stderr != "remote failure" {
		t.Fatalf("unexpected command error: %#v", commandErr)
	}
}
