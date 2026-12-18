//go:build !windows

package main

import (
	"context"
	"errors"
)

func serveNamedPipe(_ context.Context, _ string, _ func(pipeRequest) pipeResponse) error {
	return errors.New("命名管道仅支持 Windows")
}

func runActivateCommand(_ string, _ int64) error {
	return errors.New("标签页激活仅支持 Windows")
}
