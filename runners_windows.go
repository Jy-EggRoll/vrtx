//go:build windows

package main

import "vrtx/ui"

// platformRunners 返回 Windows 上的核心、设置界面与维护入口。
func platformRunners() runners {
	return runners{
		core:        runCore,
		settings:    ui.Run,
		maintenance: runMaintenance,
	}
}
