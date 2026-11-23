// Package execx runs external tools (ffmpeg, ffprobe, voice engines) with a context, argument slices (never a
// shell) and a useful error that includes the tail of stderr.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// stderrTail is how much of stderr is kept in error messages.
const stderrTail = 2500

// Cmd describes one command.
type Cmd struct {
	Name  string
	Args  []string
	Stdin io.Reader
	Dir   string
	Env   []string // appended to the current environment
}

// Runner runs commands. It is an interface so tests can fake external tools.
type Runner interface {
	Run(ctx context.Context, c Cmd) (stdout []byte, err error)
}

// OS runs real processes.
type OS struct{}

// Run executes c and returns its stdout. A non-zero exit returns *ExitError with stderr's tail.
func (OS) Run(ctx context.Context, c Cmd) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...) //nolint:gosec // tools are resolved by doctor, args are slices
	cmd.Stdin = c.Stdin
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = append(cmd.Environ(), c.Env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", c.Name, ctx.Err())
	}
	if err != nil {
		return stdout.Bytes(), &ExitError{Cmd: c, Stderr: tail(stderr.String()), Err: err}
	}
	return stdout.Bytes(), nil
}

// ExitError reports a failed command.
type ExitError struct {
	Cmd    Cmd
	Stderr string
	Err    error
}

func (e *ExitError) Error() string {
	args := e.Cmd.Args
	if len(args) > 8 {
		args = append(args[:8:8], "…")
	}
	return fmt.Sprintf("%s %s failed: %v\n%s", e.Cmd.Name, strings.Join(args, " "), e.Err, e.Stderr)
}

func (e *ExitError) Unwrap() error { return e.Err }

// IsExit reports whether err is a command failure (as opposed to cancellation).
func IsExit(err error) bool {
	var e *ExitError
	return errors.As(err, &e)
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= stderrTail {
		return s
	}
	return "…" + s[len(s)-stderrTail:]
}
