package collector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// run executes name with args and returns stdout with trailing newlines trimmed.
// On failure the error carries the command's stderr.
func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%s: %s", name, strings.TrimRight(string(ee.Stderr), "\r\n"))
		}
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// runCapture executes name with args and returns stdout and stderr even when the
// command exits non-zero. Some tools (notably smartctl) use exit status as a
// warning bitmask while still printing valid data to stdout.
func runCapture(ctx context.Context, name string, args ...string) (string, string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return strings.TrimRight(stdout.String(), "\r\n"), strings.TrimRight(stderr.String(), "\r\n"), err
}

// isCommandNotFound reports whether err means the executable itself is missing
// from PATH (as opposed to the command running and failing).
func isCommandNotFound(err error) bool {
	return errors.Is(err, exec.ErrNotFound)
}
