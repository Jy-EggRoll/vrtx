package main

import (
	"os"
	"path/filepath"
	"sync/atomic"

	"vrtx/internal/config"
)

// Config 与 ExtractConfig 保留原类型名，供提取、监控等核心代码直接使用。
type Config = config.Config
type ExtractConfig = config.ExtractConfig

// 轮询间隔的合法范围（秒）。
const (
	minIntervalSeconds = config.MinIntervalSeconds
	maxIntervalSeconds = config.MaxIntervalSeconds
)

// defaultConfig 唯一事实源：首次启动、恢复默认、损坏兜底都从这里取值。
func defaultConfig() *Config {
	return config.Default()
}

var (
	configPath string
	cfgPtr     atomic.Pointer[Config]
)

// current 返回当前生效配置的快照指针。
func current() *Config { return cfgPtr.Load() }

// initConfig 从用户配置目录加载 vrtx.json；不存在时创建默认配置。
// 旧版本把配置放在 exe 同目录，首次启动新布局时迁移一次，避免升级后设置丢失。
func initConfig() {
	path, err := config.Path()
	if err != nil {
		logWarn("无法定位配置目录，配置文件将放在工作目录：%v", err)
		path = config.FileName
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		logWarn("无法创建配置目录 %s：%v", filepath.Dir(path), err)
	}
	configPath = path

	cfg, readErr := config.LoadFrom(configPath)
	if readErr != nil {
		logWarn("%v，使用默认配置", readErr)
	}
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if executable, exeErr := os.Executable(); exeErr == nil {
			legacyPath := filepath.Join(filepath.Dir(filepath.Clean(executable)), config.FileName)
			if legacyPath != configPath {
				if _, legacyErr := os.Stat(legacyPath); legacyErr == nil {
					if legacyCfg, legacyErr := config.LoadFrom(legacyPath); legacyErr == nil {
						cfg = legacyCfg
						logInfo("已从旧位置迁移配置：%s", legacyPath)
					}
				}
			}
		}
	}
	cfgPtr.Store(cfg)

	// 启动即落盘：首跑生成默认文件；老文件补齐缺失字段并规范化。
	if err := config.SaveTo(configPath, cfg); err != nil {
		logWarn("无法写入配置文件（exe 位于只读目录？），改动仅本次运行生效：%v", err)
	} else {
		logDebug("配置文件：%s", configPath)
	}
}

// updateConfig 应用新配置并返回落盘结果。即使写盘失败，本次运行仍使用新配置，
// 让用户可以立即验证设置，再由界面明确提示保存失败。
func updateConfig(c *Config) error {
	c.Sanitize()
	saveErr := config.SaveTo(configPath, c)
	cfgPtr.Store(c)

	// 日志级别允许热更新：面板保存后立即生效，无需重启。
	setLogLevel(c.LogLevel)
	return saveErr
}
