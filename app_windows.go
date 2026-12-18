//go:build windows

package main

import (
	"context"
	"os"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/updater"
)

var running atomic.Bool

// runApplication 是 NSGo 的应用入口。它只建立应用壳并把原有业务任务接入
// NSGo 的生命周期；提取、监控和配置逻辑仍由原业务函数负责。
func runApplication(app *core.Scope) {
	if !running.CompareAndSwap(false, true) {
		logWarn("忽略重复的应用初始化")
		return
	}
	defer running.Store(false)

	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	appInfo := core.App()
	if appInfo.Version != "" {
		Version = appInfo.Version
	}
	initConfig(app.ConfigDir())
	setLogLevel(current().LogLevel)
	logInfo("VRTX v%s (build %s) 启动，PID %d，日志级别 %s",
		Version, BuildTime, os.Getpid(), currentLogLevel())

	outputDir := getOutputDir()
	if err := clearSearchOutput(outputDir); err != nil {
		logWarn("启动时清理搜索输出失败：%v", err)
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		logFatal("无法创建输出目录：%v", err)
	}
	logDebug("VRTX 输出目录：%s", outputDir)

	registerBrowserBridge()

	ctx, cancel := context.WithCancel(app.Context())
	state := newAppState(app)
	state.startLogUpdates(ctx)
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		return rootView(cx, app, state)
	})

	mainWindow := desktop.MainWindow(app)
	if mainWindow != nil {
		mainWindow.OnClosing(app, func(closing *desktop.WindowClosing) {
			closing.Cancel()
			mainWindow.Hide()
		})
	}

	desktop.NewTray(app, desktop.TrayOptions{
		Tooltip: "VRTX 运行中",
		Width:   24,
		View: func(cx *core.Scope) core.Node {
			color := core.RGB(0xffffff)
			if !cx.Dark() {
				color = core.RGB(0x171717)
			}
			return core.View{
				Style: core.Style{
					Width:          core.Pt(22),
					Height:         core.Pt(22),
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				Children: []core.Node{core.Icon{
					SVG:   lucide.Command(),
					Style: core.Style{Width: core.Pt(17), Height: core.Pt(17), Color: color},
				}},
			}
		},
		OnClick: func() { state.openPage(app, "settings") },
		Menu: func() []desktop.MenuItem {
			return []desktop.MenuItem{
				{Label: "打开设置", OnSelect: func() { state.openPage(app, "settings") }},
				{Label: "查看日志", OnSelect: func() { state.openPage(app, "logs") }},
				{Label: "检查更新…", OnSelect: func() { updater.Check(app) }},
				{Separator: true},
				{
					Label:     "开机自动启动",
					Checkable: true,
					Checked:   state.autoStart.Get(),
					OnSelect:  func() { state.toggleAutoStart(app) },
				},
				{Separator: true},
				{Label: "重启", OnSelect: func() { desktop.RequestRestart(app) }},
				{Label: "退出", OnSelect: func() { quitAndCleanup(app, cancel) }},
			}
		},
	})

	app.OnQuit(func(_ context.Context) {
		cancel()
		logInfo("VRTX 开始退出，PID %d", os.Getpid())
		if !core.Restarting() {
			if err := clearSearchOutput(getOutputDir()); err != nil {
				logWarn("退出时清理搜索输出失败：%v", err)
			}
		}
	})

	go func() {
		defer recoverLog("后台监控")
		repairAutoStartTask()
		runFullExtract(getOutputDir())
		logDebug("首次提取完成，进入监控模式（输出目录：%s）", getOutputDir())

		if current().AHK {
			if err := launchAHK(); err != nil {
				logWarn("未启动 AutoHotkey：%v", err)
			} else {
				logDebug("已拉起 AutoHotkey 脚本")
			}
		}
		startWatch(ctx)
	}()
}

func quitAndCleanup(app *core.Scope, cancel context.CancelFunc) {
	cancel()
	if err := clearSearchOutput(getOutputDir()); err != nil {
		logWarn("退出前清理搜索输出失败：%v", err)
	}
	app.Quit()
}
