package panes

import "errors"

var ErrUnsupported = errors.New("panes are not supported on Windows")

func Root() (string, error) { return "", ErrUnsupported }

func Path() (string, error) { return "", ErrUnsupported }

func Dir() (string, error) { return "", ErrUnsupported }

func WriteArgv(argv []string) (string, error) { return "", ErrUnsupported }

func Create(name string, body []byte) (string, error) { return "", ErrUnsupported }

func Verify(path string, body []byte) error { return ErrUnsupported }

func TakeArgv(path string) ([]string, error) { return nil, ErrUnsupported }
