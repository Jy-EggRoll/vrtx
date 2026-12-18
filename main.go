package main

import (
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/updater"
)

// main 保持很薄。单实例、托盘、窗口、重启和更新生命周期均由 NSGo 管理，
// VRTX 自己的配置、日志、文件提取和 Chrome 桥接留在独立业务层。
func main() {
	initLog()

	defer func() {
		if r := recover(); r != nil {
			logFatal("主流程发生 panic: %v\n%s", r, debug.Stack())
		}
	}()

	if handleMaintenanceCommand() {
		return
	}
	if err := updater.Configure(updater.Config{Policy: updatePolicy}); err != nil {
		logFatal("初始化更新策略失败：%v", err)
	}

	nsgo.Run(
		runApplication,
		nsgo.StartHidden(),
		nsgo.WindowMaterial(core.WindowMaterialMica),
	)
	logInfo("VRTX 已退出，PID %d", os.Getpid())
}

// 多文件便携包不能由 NSGo 原地替换主程序：AHK、桥接程序和扩展都独立存放。
// 这类副本只提供手动下载入口，不执行自升级；NSGo 安装版继续使用默认安装策略。
func updatePolicy(origin updater.Origin) updater.Action {
	if origin.Kind == updater.OriginPortable || origin.Kind == updater.OriginBinary {
		return updater.ActionPage
	}
	return updater.DefaultPolicy(origin)
}

// getOutputDir 按 TEMP → TMP → AppData\Local\Temp 优先级回退，并在其下使用 VRTX
// 子目录。该目录是 AHK 读取的临时生成结果，不属于需要长期保存的应用数据。
func getOutputDir() string {
	tempDir := os.Getenv("TEMP")
	if tempDir == "" {
		tempDir = os.Getenv("TMP")
	}
	if tempDir == "" {
		homeDir, _ := os.UserHomeDir()
		tempDir = filepath.Join(homeDir, "AppData", "Local", "Temp")
	}
	return filepath.Join(tempDir, "VRTX")
}
