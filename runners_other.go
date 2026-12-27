//go:build !windows

package main

import "vrtx/internal/launch"

// platformRunners 在非 Windows 平台不启动核心与界面，仅让包可以编译和测试分派逻辑。
func platformRunners() runners {
	return runners{
		core:        func() {},
		settings:    func(launch.Options) {},
		maintenance: func() {},
	}
}
