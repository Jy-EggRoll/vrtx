// Package config 定义 VRTX 的持久化配置及其读写。配置文件位于用户配置目录，
// Windows 上是 %APPDATA%\dev.jyeggroll.vrtx\vrtx.json。
package config

import "vrtx/internal/logbuf"

// 配置文件名与轮询间隔的合法范围（秒）。
const (
	FileName           = "vrtx.json"
	MinIntervalSeconds = 1
	MaxIntervalSeconds = 3600
)

// ExtractConfig 控制各提取类别的启停。
type ExtractConfig struct {
	Bookmarks bool `json:"bookmarks"`
	Software  bool `json:"software"`
	System    bool `json:"system"`
	Drives    bool `json:"drives"`
	Recent    bool `json:"recent"`
	Office    bool `json:"office"`
}

// Config 是 VRTX 的全部运行时行为配置。
type Config struct {
	IntervalSeconds int           `json:"interval_seconds"`
	Watch           bool          `json:"watch"`
	AHK             bool          `json:"ahk"`
	LogLevel        string        `json:"log_level"`
	Extract         ExtractConfig `json:"extract"`
}

// Default 是首次启动、恢复默认和损坏兜底共用的默认配置。
func Default() *Config {
	return &Config{
		IntervalSeconds: 1,
		Watch:           true,
		AHK:             true,
		LogLevel:        "info",
		Extract: ExtractConfig{
			Bookmarks: true,
			Software:  true,
			System:    true,
			Drives:    true,
			Recent:    false,
			Office:    false,
		},
	}
}

// Sanitize 归位非法值。日志级别统一规范化，否则设置页下拉框会一项都选不中。
func (c *Config) Sanitize() {
	if c.IntervalSeconds < MinIntervalSeconds {
		c.IntervalSeconds = MinIntervalSeconds
	}
	if c.IntervalSeconds > MaxIntervalSeconds {
		c.IntervalSeconds = MaxIntervalSeconds
	}
	if lv, ok := logbuf.ParseLevel(c.LogLevel); ok {
		c.LogLevel = string(lv)
	} else {
		c.LogLevel = string(logbuf.LevelInfo)
	}
}
