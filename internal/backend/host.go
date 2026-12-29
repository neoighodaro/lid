package backend

import (
	"bytes"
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
	if len(argv) > 1 && argv[0] == "sbx" && argv[1] == "rm" {
		out, errOut := &sbxCloneNotice{w: stdout}, &sbxCloneNotice{w: stderr}
		defer out.flush()
		defer errOut.flush()
		stdout, stderr = out, errOut
	}
	if h.Exec != nil {
		return h.Exec(argv, stdout, stderr)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// sbxCloneNotice drops the paragraph sbx prints when it removes a clone
// sandbox, which says the agent's commits go with it. lid has by then copied
// the work out, or shown its own warning that it could not, so the paragraph
// only repeats that, unwrapped and with advice lid's supersedes. Anything
// else sbx prints passes through, as would this if sbx ever rewords it.
type sbxCloneNotice struct {
	w       io.Writer
	pending []byte
	dropped bool
}

func (n *sbxCloneNotice) Write(p []byte) (int, error) {
	n.pending = append(n.pending, p...)
	for {
		end := bytes.IndexByte(n.pending, '\n')
		if end < 0 {
			return len(p), nil
		}
		line := n.pending[:end+1]
		n.pending = n.pending[end+1:]
		text := strings.TrimSpace(string(line))
		switch {
		case strings.HasPrefix(text, "warning: sandbox ") && strings.Contains(text, "in-container clone"):
			n.dropped = true
			continue
		case n.dropped && strings.HasPrefix(text, "try: git fetch sandbox-"):
			n.dropped = false
			continue
		}
		n.dropped = false
		if _, err := n.w.Write(line); err != nil {
			return len(p), err
		}
	}
}

func (n *sbxCloneNotice) flush() {
	if len(n.pending) > 0 {
		n.w.Write(n.pending)
		n.pending = nil
	}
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
