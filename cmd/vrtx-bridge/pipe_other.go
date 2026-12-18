//go:build !windows

package main

import (
	"context"
	"errors"
)

func serveNamedPipe(_ context.Context, _ string, _ func(pipeRequest) pipeResponse) error {
	return errors.New("命名管道仅支持 Windows")
}

func runTabCommand(_, _ string, _ int64) error {
	return errors.New("浏览器标签页操作仅支持 Windows")
}
