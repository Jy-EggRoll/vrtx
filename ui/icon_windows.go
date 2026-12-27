//go:build windows

package ui

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"golang.org/x/sys/windows"
)

const (
	imageIcon           = 1
	loadIconShared      = 0x8000
	wmSetIcon           = 0x0080
	iconSmall           = 0
	iconBig             = 1
	smCxIcon            = 11
	smCyIcon            = 12
	smCxSmallIcon       = 49
	smCySmallIcon       = 50
	primaryIconResource = 32512
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procLoadImageW       = user32.NewProc("LoadImageW")
	procSendMessageW     = user32.NewProc("SendMessageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procGetModuleHandleW = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	windowIconApplied    bool
)

// applyMainWindowIcon 把可执行文件的主图标设置到设置窗口的标题栏与任务栏。
func applyMainWindowIcon(cx *core.Scope) {
	if windowIconApplied {
		return
	}
	handle, ok := desktop.NativeWindow(cx)
	if !ok || handle.Kind != desktop.NativeHandleWin32 || handle.Handle == 0 {
		return
	}
	module, _, _ := procGetModuleHandleW.Call(0)
	smallWidth, _, _ := procGetSystemMetrics.Call(smCxSmallIcon)
	smallHeight, _, _ := procGetSystemMetrics.Call(smCySmallIcon)
	bigWidth, _, _ := procGetSystemMetrics.Call(smCxIcon)
	bigHeight, _, _ := procGetSystemMetrics.Call(smCyIcon)
	smallIcon, _, _ := procLoadImageW.Call(module, primaryIconResource, imageIcon, smallWidth, smallHeight, loadIconShared)
	bigIcon, _, _ := procLoadImageW.Call(module, primaryIconResource, imageIcon, bigWidth, bigHeight, loadIconShared)
	if smallIcon != 0 {
		procSendMessageW.Call(handle.Handle, wmSetIcon, iconSmall, smallIcon)
	}
	if bigIcon != 0 {
		procSendMessageW.Call(handle.Handle, wmSetIcon, iconBig, bigIcon)
	}
	windowIconApplied = smallIcon != 0 || bigIcon != 0
}
