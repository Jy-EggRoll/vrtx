//go:build windows

package launch

import (
	"os/exec"
	"syscall"
)

// HideWindow 让通过 os/exec 创建的控制台子进程不弹出窗口。HideWindow 单独
// 使用不够可靠，同时加 CREATE_NO_WINDOW(0x08000000) 禁止创建控制台。
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
}
