//go:build !windows

package launch

import "os/exec"

// HideWindow 在非 Windows 平台无操作，供跨平台代码统一调用。
func HideWindow(*exec.Cmd) {}
