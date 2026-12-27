//go:build windows

package ui

import (
	"os/exec"
	"syscall"
)

// openLocalPath 用资源管理器打开目录。
func openLocalPath(path string) error {
	cmd := exec.Command("explorer.exe", path)
	return cmd.Start()
}

// hideWindow 启动子进程时不弹出控制台窗口。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
}
