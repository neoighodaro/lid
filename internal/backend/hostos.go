package backend

import (
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
)

func NonoOnWindows() *failure.Error {
	return failure.New("the nono backend runs on macOS only").WithFix("use 'backend: %s'", config.BackendSbx)
}
