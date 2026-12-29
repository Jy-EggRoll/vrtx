//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"

	"vrtx/internal/apppaths"
	"vrtx/internal/launch"
)

// runMaintenance 处理安装器在卸载前调用的 --cleanup-bridge 参数：注销浏览器
// 原生宿主并删除开机自启动任务。此时桥接程序尚未删除，可以完成注销。
func runMaintenance() {
	initLog()
	defer func() {
		if r := recover(); r != nil {
			logFatal("维护流程发生 panic: %v\n%s", r, debug.Stack())
		}
	}()

	bridgeCleaned := true
	if err := prepareBrowserBridgeRemoval(); err != nil {
		logWarn("清理浏览器原生消息宿主失败：%v", err)
		bridgeCleaned = false
	}
	if detectAutoStart() == autostartOn {
		if err := disableAutoStart(); err != nil {
			logWarn("卸载时删除开机自启动任务失败：%v", err)
		}
	}
	if bridgeCleaned {
		logInfo("已注销浏览器原生消息宿主")
	}
}

func bridgeExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位 VRTX 可执行文件失败：%w", err)
	}
	path := filepath.Join(filepath.Dir(filepath.Clean(executable)), apppaths.BridgeExecutableName)
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("缺少浏览器桥接程序 %s：%w", path, err)
	}
	return path, nil
}

func runBridgeCommand(command string) error {
	bridge, err := bridgeExecutable()
	if err != nil {
		return err
	}
	cmd := exec.Command(bridge, command)
	launch.HideWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s 失败：%w：%s", command, err, string(output))
	}
	return nil
}

// registerBrowserBridge 在核心每次启动时幂等注册浏览器原生消息宿主。NSGo 安装器
// 没有安装后钩子，因此把注册放到启动阶段，卸载则通过 before_uninstall 注销。
func registerBrowserBridge() error {
	if err := runBridgeCommand("register"); err != nil {
		return fmt.Errorf("注册浏览器原生消息宿主失败：%w", err)
	}
	return nil
}

func prepareBrowserBridgeRemoval() error {
	// cleanup 会注销 Native Messaging Host、停止桥接实例并移除临时标签页数据。
	// 停止实例可以避免 NSGo 卸载器随后删除 vrtx-bridge.exe 时遇到文件占用。
	return runBridgeCommand("cleanup")
}
