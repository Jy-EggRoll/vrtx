//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const cleanupBridgeArg = "--cleanup-bridge"

// handleMaintenanceCommand 在 NSGo 启动运行时之前处理安装器调用的维护参数。
// NSGo 在卸载前调用本程序，此时桥接程序尚未删除，可以完成 Chrome 原生宿主注销。
func handleMaintenanceCommand() bool {
	for _, arg := range os.Args[1:] {
		if arg == cleanupBridgeArg {
			bridgeCleaned := true
			if err := prepareBrowserBridgeRemoval(); err != nil {
				logWarn("清理 Chrome 原生消息宿主失败：%v", err)
				bridgeCleaned = false
			}
			if detectAutoStart() == autostartOn {
				if err := disableAutoStart(); err != nil {
					logWarn("卸载时删除开机自启动任务失败：%v", err)
				}
			}
			if bridgeCleaned {
				logInfo("已注销 Chrome 原生消息宿主")
			}
			return true
		}
	}
	return false
}

func bridgeExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位 VRTX 可执行文件失败：%w", err)
	}
	path := filepath.Join(filepath.Dir(filepath.Clean(executable)), "vrtx-bridge.exe")
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("缺少 Chrome 桥接程序 %s：%w", path, err)
	}
	return path, nil
}

func runBridgeCommand(command string) error {
	bridge, err := bridgeExecutable()
	if err != nil {
		return err
	}
	cmd := exec.Command(bridge, command)
	hideWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s 失败：%w：%s", command, err, string(output))
	}
	return nil
}

// registerBrowserBridge 在应用每次启动时幂等注册原生消息宿主。NSGo 安装器没有
// 安装后钩子，因此把注册放到应用启动阶段，卸载则通过 before_uninstall 注销。
func registerBrowserBridge() {
	if err := runBridgeCommand("register"); err != nil {
		logWarn("注册 Chrome 原生消息宿主失败：%v", err)
		return
	}
	logDebug("Chrome 原生消息宿主已注册")
}

func prepareBrowserBridgeRemoval() error {
	// prepare-update 会先注销 Native Messaging Host，再停止正在运行的桥接实例。
	// 停止实例可以避免 NSGo 卸载器随后删除 vrtx-bridge.exe 时遇到文件占用。
	return runBridgeCommand("prepare-update")
}

func openLocalPath(path string) error {
	cmd := exec.Command("explorer.exe", path)
	hideWindow(cmd)
	return cmd.Start()
}

// resourceDirectory 返回 NSGo 解包到安装目录根部的随包资源目录。
// 普通 go run 调试时资源仍位于仓库的 resources/ 下，这里一并兼容。
func resourceDirectory(name string) (string, error) {
	candidates := []string{}
	if executable, err := os.Executable(); err == nil {
		base := filepath.Dir(filepath.Clean(executable))
		candidates = append(candidates, filepath.Join(base, name))
	}
	if workingDir, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(workingDir, "resources", name))
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("缺少随包资源目录 %s", name)
}
