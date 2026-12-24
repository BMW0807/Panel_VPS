package main

import (
	"context"
	"os"
	"os/exec"
)

// inContainer means commands must be run in the host's namespaces via PID 1.
// It needs `pid: host` and `privileged: true` (see docker-compose.yml).
var inContainer = os.Getenv("HOST_NSENTER") == "true"

// hostRoot is where the host's filesystem is visible to this process.
var hostRoot = map[bool]string{true: "/proc/1/root"}[inContainer]

// hostCommand runs a program on the host. Arguments are passed as an argv
// array, never through a shell, so they cannot inject commands. The PID namespace
// is already shared (`pid: host`); entering it would fork and leave orphans behind.
func hostCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	if inContainer {
		args = append([]string{"-t", "1", "-m", "-u", "-i", "-n", "--", name}, args...)
		name = "nsenter"
	}
	return exec.CommandContext(ctx, name, args...)
}
