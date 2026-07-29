// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"unicode"
)

type sshCommandRunner struct {
	commandDirectory string
	host             string
	user             string
	port             int64
	identityFile     string
	knownHostsFile   string
	sshExecutable    string
}

func (r *sshCommandRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	sshArgs, err := r.arguments(name, args...)
	if err != nil {
		return "", &commandError{command: name, err: err}
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, r.executable(), sshArgs...)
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

func (r *sshCommandRunner) executable() string {
	if r.sshExecutable != "" {
		return r.sshExecutable
	}

	return "ssh"
}

func (r *sshCommandRunner) arguments(name string, args ...string) ([]string, error) {
	sshArgs := []string{
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
	}
	if r.port != 0 {
		sshArgs = append(sshArgs, "-p", strconv.FormatInt(r.port, 10))
	}
	if r.identityFile != "" {
		sshArgs = append(sshArgs, "-i", r.identityFile)
	}
	if r.knownHostsFile != "" {
		knownHostsFile, err := quoteOpenSSHConfigValue(r.knownHostsFile)
		if err != nil {
			return nil, fmt.Errorf("invalid known_hosts_file: %w", err)
		}
		sshArgs = append(sshArgs, "-o", "UserKnownHostsFile="+knownHostsFile)
	}

	target := r.host
	if r.user != "" {
		target = r.user + "@" + target
	}

	command := name
	if r.commandDirectory != "" {
		command = path.Join(r.commandDirectory, name)
	}
	remoteArgs := make([]string, 0, len(args)+1)
	remoteArgs = append(remoteArgs, command)
	remoteArgs = append(remoteArgs, args...)

	return append(sshArgs, "--", target, remoteShellCommand(remoteArgs)), nil
}

func quoteOpenSSHConfigValue(value string) (string, error) {
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("path contains a control character")
	}

	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`, nil
}

func remoteShellCommand(args []string) string {
	quoted := make([]string, len(args))
	for index, arg := range args {
		quoted[index] = quoteShellArgument(arg)
	}

	return "LC_ALL=C " + strings.Join(quoted, " ")
}

func quoteShellArgument(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}
