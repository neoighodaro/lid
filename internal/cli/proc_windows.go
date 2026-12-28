package cli

import (
	"errors"
	"fmt"
	"syscall"
)

var errNoProcessControl = fmt.Errorf("managing background processes on Windows: %w", errors.ErrUnsupported)

func alive(pid int) bool { return false }

func terminate(pid int) error { return errNoProcessControl }

func processGone(pid int) (bool, error) { return false, errNoProcessControl }

func detachedAttr() *syscall.SysProcAttr { return nil }
