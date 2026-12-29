package backend

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Host struct {
	LookPath func(name string) (string, error)
	Output   func(argv []string) ([]byte, error)
	Exec     func(argv []string, stdout, stderr io.Writer) error
	Stdout   io.Writer
	Stderr   io.Writer
}

func (h Host) exec(argv []string) error {
	stdout, stderr := h.Stdout, h.Stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	if h.Exec != nil {
		return h.Exec(argv, stdout, stderr)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

func (h Host) lookPath(name string) (string, error) {
	if h.LookPath != nil {
		return h.LookPath(name)
	}
	return exec.LookPath(name)
}

func (h Host) output(argv []string) (string, error) {
	out, err := h.capture(argv)
	if err == nil || argv[0] != "sbx" || !strings.Contains(out, sbxMountDenied) {
		return out, err
	}
	if _, refreshErr := h.capture([]string{"sbx", "policy", "refresh"}); refreshErr == nil {
		out, err = h.capture(argv)
	}
	if err != nil && strings.Contains(out, sbxMountDenied) {
		return sbxStillDenied, err
	}
	return out, err
}

func (h Host) capture(argv []string) (string, error) {
	if h.Output != nil {
		out, err := h.Output(argv)
		return string(out), err
	}
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	return string(out), err
}

var errTimedOut = errors.New("it did not answer in time")

// outputBy is capture that gives up at the deadline, for work done behind the
// user's back: a sandbox that stopped answering must not hang lid with it.
func (h Host) outputBy(deadline time.Time, argv []string) (string, error) {
	left := time.Until(deadline)
	if left <= 0 {
		return "", errTimedOut
	}
	if h.Output != nil {
		type result struct {
			out string
			err error
		}
		done := make(chan result, 1)
		go func() {
			out, err := h.Output(argv)
			done <- result{string(out), err}
		}()
		select {
		case r := <-done:
			return r.out, r.err
		case <-time.After(left):
			return "", errTimedOut
		}
	}

	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return string(out), errTimedOut
	}
	return string(out), err
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
