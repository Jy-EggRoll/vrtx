package main

import (
	"os"

	"vrtx/internal/apppaths"
	"vrtx/internal/launch"
)

// runners 是各进程角色的实际入口，测试时可替换。
type runners struct {
	core        func()
	settings    func(launch.Options)
	maintenance func()
}

// main 按参数分派进程角色：默认运行核心进程，--settings 运行设置界面，
// --cleanup-bridge 处理卸载维护。同一可执行文件承担全部角色。
func main() {
	run(os.Args[1:], platformRunners())
}

func run(args []string, r runners) {
	mode, opts := launch.Parse(args)
	switch mode {
	case launch.ModeMaintenance:
		if r.maintenance != nil {
			r.maintenance()
		}
	case launch.ModeSettings:
		if r.settings != nil {
			r.settings(opts)
		}
	default:
		if r.core != nil {
			r.core()
		}
	}
}

// getOutputDir 返回系统临时目录下的应用根目录，搜索结果、核心发现文件与
// 浏览器桥接快照（browser-tabs 子目录）都放在该目录下。
func getOutputDir() string {
	return apppaths.OutputDir()
}
