//go:build windows

package ui

import "os/exec"

// openLocalPath 用资源管理器打开目录。
func openLocalPath(path string) error {
	cmd := exec.Command("explorer.exe", path)
	return cmd.Start()
}
