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
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	outText := strings.TrimRight(stdout.String(), "\r\n")
	errText := strings.TrimRight(stderr.String(), "\r\n")
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			recordCommand(ctx, name, args, outText, errText, ee.ExitCode(), err)
			return "", fmt.Errorf("%s: %s", name, errText)
		}
		recordCommand(ctx, name, args, outText, errText, -1, err)
		return "", fmt.Errorf("%s: %w", name, err)
	}
	recordCommand(ctx, name, args, outText, errText, 0, nil)
	return outText, nil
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
	outText := strings.TrimRight(stdout.String(), "\r\n")
	errText := strings.TrimRight(stderr.String(), "\r\n")
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	recordCommand(ctx, name, args, outText, errText, exitCode, err)
	return outText, errText, err
}

// isCommandNotFound reports whether err means the executable itself is missing
// from PATH (as opposed to the command running and failing).
func isCommandNotFound(err error) bool {
	return errors.Is(err, exec.ErrNotFound)
}
