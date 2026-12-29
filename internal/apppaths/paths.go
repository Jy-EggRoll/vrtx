// Package apppaths 定位配置、日志、本地数据、资源与搜索输出目录；核心进程、
// 设置界面与浏览器桥接共用同一套路径规则。
package apppaths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// ConfigDirEnv 覆盖配置目录，供测试隔离真实用户目录。
	ConfigDirEnv = "VRTX_CONFIG_DIR"
	// TempDirEnv 与 LogDirEnv 传给 AutoHotkey 脚本，覆盖其默认路径。
	TempDirEnv = "VRTX_TEMP_DIR"
	LogDirEnv  = "VRTX_LOG_DIR"

	// AppID 同时是 nsgo 的应用 id 与运行时目录名。
	AppID = "dev.eggroll.vrtx"

	// 日志文件名。核心与桥接程序共用 LogDir，各自写自己的文件。
	LogFileName       = "vrtx.log"
	BridgeLogFileName = "bridge.log"

	// 搜索输出子目录，由核心提取、监控与清理共同引用。
	BookmarksDirName = "Bookmarks"
	ShortcutsDirName = "Shortcuts"

	// CoreMutexName 与 AutoStartTaskName 是对外契约，改名会让旧进程或旧计划任务失控。
	CoreMutexName     = `Local\VRTX.Core`
	AutoStartTaskName = "VRTX"

	// 浏览器桥接的固定名称、扩展来源、管道前缀与快照目录。
	BridgeExecutableName   = "vrtx-bridge.exe"
	BridgeNativeHostName   = "com.vrtx.tabs"
	BridgeNativeHostOrigin = "chrome-extension://jglipgbkeebjnhbngdckjffmfmcpaggd/"
	BridgePipeNamePrefix   = "vrtx-tabs-"
	BridgeSnapshotDirName  = "browser-tabs"

	logDirName         = "Logs"
	nativeHostsDirName = "native-hosts"
)

// ConfigDir 返回用户配置目录，Windows 上是 %APPDATA%\dev.eggroll.vrtx。
func ConfigDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv(ConfigDirEnv)); dir != "" {
		return filepath.Clean(dir), nil
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		// 旧版本在拿不到用户目录时退回可执行文件目录，这里保持一致。
		exe, exeErr := os.Executable()
		if exeErr != nil {
			return "", fmt.Errorf("定位用户配置目录：%w", errors.Join(err, exeErr))
		}
		return filepath.Dir(filepath.Clean(exe)), nil
	}
	return filepath.Join(base, AppID), nil
}

// DataDir 返回本地持久数据根目录，Windows 上是 %LOCALAPPDATA%\dev.eggroll.vrtx；
// 拿不到用户缓存目录时退回可执行文件目录下的同名目录。
func DataDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			return "", fmt.Errorf("定位本地数据目录：%w", errors.Join(err, exeErr))
		}
		base = filepath.Dir(filepath.Clean(exe))
	}
	return filepath.Join(base, AppID), nil
}

// LogDir 返回日志目录；该目录同时是 nsgo 崩溃报告（crashes）所在位置。
func LogDir() (string, error) {
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, logDirName), nil
}

// NativeHostManifestPath 返回浏览器桥接 Native Messaging 清单路径。
func NativeHostManifestPath(localAppData, fileName string) string {
	return filepath.Join(localAppData, AppID, nativeHostsDirName, fileName)
}

// TempDirIn 返回指定临时目录根下的应用临时目录。
func TempDirIn(tempBase string) string {
	return filepath.Join(tempBase, AppID)
}

// OutputDir 返回系统临时目录下的应用临时根目录，供搜索结果、发现文件与桥接快照共用。
func OutputDir() string {
	return TempDirIn(os.TempDir())
}

// ResourceDirectory 返回随包资源目录：安装后的 exe 同级目录优先，开发时
// 回退到仓库的 resources 目录。
func ResourceDirectory(name string) (string, error) {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(filepath.Clean(exe)), name))
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "resources", name))
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("缺少随包资源目录 %s", name)
}
