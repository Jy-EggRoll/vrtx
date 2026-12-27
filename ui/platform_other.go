//go:build !windows

package ui

import (
	"errors"
	"os/exec"
)

// openLocalPath 在非 Windows 平台不可用。
func openLocalPath(string) error {
	return errors.New("当前平台不支持打开本地目录")
}

// hideWindow 在非 Windows 平台无操作。
func hideWindow(*exec.Cmd) {}
