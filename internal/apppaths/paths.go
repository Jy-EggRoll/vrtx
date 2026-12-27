// Package apppaths 定位配置、日志、资源与搜索输出目录；核心进程和设置界面
// 共用同一套路径，避免分开运行后写到不同位置。
package apppaths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

const (
	// ConfigDirEnv 覆盖配置目录，供测试隔离真实用户目录。
	ConfigDirEnv = "VRTX_CONFIG_DIR"

	appName     = "VRTX"
	logFileName = "vrtx.log"
)

// ConfigDir 返回用户配置目录，Windows 上是 %APPDATA%\<应用 ID>；本地开发
// 构建没有应用 ID 时沿用 nsgo 的 "default" 目录名。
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
	return filepath.Join(base, appDirName(core.App().ID)), nil
}

// LogDir 返回日志目录；拿不到用户缓存目录时退回可执行文件目录。
func LogDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			return "", fmt.Errorf("定位日志目录：%w", errors.Join(err, exeErr))
		}
		base = filepath.Dir(filepath.Clean(exe))
	}
	return filepath.Join(base, appName), nil
}

// LogFilePath 返回 vrtx.log 的完整路径。
func LogFilePath() (string, error) {
	dir, err := LogDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, logFileName), nil
}

// OutputDir 返回系统临时目录下的 VRTX 根目录，供搜索结果和桥接快照共用。
func OutputDir() string {
	return filepath.Join(os.TempDir(), appName)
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

// appDirName 与 nsgo 的目录规则一致：空或非法 ID 使用 default。
func appDirName(id string) string {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
		return "default"
	}
	return id
}
