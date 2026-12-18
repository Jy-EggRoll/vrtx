package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// 配置文件名。目录由 NSGo 分配，不再依赖可执行文件所在目录是否可写。
const configFileName = "vrtx.json"

// 轮询间隔的合法范围（秒）
const (
	minIntervalSeconds = 1
	maxIntervalSeconds = 3600
)

// ExtractConfig 控制各提取类别的启停
type ExtractConfig struct {
	Bookmarks bool `json:"bookmarks"`
	Software  bool `json:"software"`
	System    bool `json:"system"`
	Drives    bool `json:"drives"`
	Recent    bool `json:"recent"`
	Office    bool `json:"office"`
}

// Config 是 vrtx 的全部运行时行为配置
type Config struct {
	IntervalSeconds int           `json:"interval_seconds"` // 监控轮询间隔
	Watch           bool          `json:"watch"`            // 监控模式总开关
	AHK             bool          `json:"ahk"`              // 启动时经 UAC 以管理员权限拉起 AutoHotkey 脚本
	LogLevel        string        `json:"log_level"`        // 日志输出阈值，各级别的含义见 log.go
	Extract         ExtractConfig `json:"extract"`          // 各类别开关
}

// defaultConfig 唯一事实源：首次启动、恢复默认、损坏兜底都从这里取值
func defaultConfig() *Config {
	return &Config{
		IntervalSeconds: 1,
		Watch:           true,
		AHK:             true,
		LogLevel:        string(levelInfo),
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

// sanitize 归位非法值，保证内存与磁盘上的配置永远合法
func (c *Config) sanitize() {
	if c.IntervalSeconds < minIntervalSeconds {
		c.IntervalSeconds = minIntervalSeconds
	}
	if c.IntervalSeconds > maxIntervalSeconds {
		c.IntervalSeconds = maxIntervalSeconds
	}

	// 日志级别写成非法值时回退默认级别。落盘前统一规范化大小写，
	// 否则手工写成 "INFO" 会让设置页的下拉框一项都选不中
	if lv, ok := parseLevel(c.LogLevel); ok {
		c.LogLevel = string(lv)
	} else {
		c.LogLevel = string(levelInfo)
	}
}

// Interval 返回轮询间隔时长
func (c *Config) Interval() time.Duration {
	return time.Duration(c.IntervalSeconds) * time.Second
}

var (
	configPath string
	cfgPtr     atomic.Pointer[Config]
)

// current 返回当前生效配置的快照指针
func current() *Config { return cfgPtr.Load() }

// initConfig 从 NSGo 分配的用户配置目录加载 vrtx.json；不存在时创建默认配置。
// 旧版本把配置放在 exe 同目录，首次启动新布局时迁移一次，避免升级后设置丢失。
func initConfig(dir string) {
	if dir == "" {
		executable, err := os.Executable()
		if err != nil {
			logWarn("无法定位可执行文件，配置文件将放在工作目录：%v", err)
			dir = "."
		} else {
			dir = filepath.Dir(filepath.Clean(executable))
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		logWarn("无法创建配置目录 %s：%v", dir, err)
	}
	configPath = filepath.Join(dir, configFileName)

	cfg := loadConfigFile(configPath)
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if executable, exeErr := os.Executable(); exeErr == nil {
			legacyPath := filepath.Join(filepath.Dir(filepath.Clean(executable)), configFileName)
			if legacyPath != configPath {
				if _, legacyErr := os.Stat(legacyPath); legacyErr == nil {
					cfg = loadConfigFile(legacyPath)
					logInfo("已从旧位置迁移配置：%s", legacyPath)
				}
			}
		}
	}
	cfgPtr.Store(cfg)

	// 启动即落盘：首跑生成默认文件；老文件补齐缺失字段并规范化
	if err := saveConfig(cfg); err != nil {
		logWarn("无法写入配置文件（exe 位于只读目录？），改动仅本次运行生效：%v", err)
	} else {
		logDebug("配置文件：%s", configPath)
	}
}

// loadConfigFile 加载配置：默认值作为基准 + JSON 覆盖合并；
// 仅在启动时调用一次——运行中修改 vrtx.json 需重启生效。
// 文件不存在或损坏时不炸程序，回退默认值且不覆盖坏文件。
//
// 这里只需要 c := *def 一次浅拷贝：Extract 本身是值类型，
// 拷贝后它与 def 已经各不相干，Unmarshal 只会覆盖 JSON 里出现的子字段，
// 缺失的字段自然保留默认值。
func loadConfigFile(path string) *Config {
	def := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			logWarn("读取配置失败，使用默认配置：%v", err)
		}
		return def
	}
	c := *def
	if err := json.Unmarshal(data, &c); err != nil {
		logWarn("解析配置失败（%v），使用默认配置", err)
		return def
	}
	c.sanitize()
	return &c
}

// saveConfig 原子写配置文件（临时文件 + rename）
func saveConfig(c *Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := configPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath)
}

// updateConfig 应用新配置并返回落盘结果。即使写盘失败，本次运行仍使用新配置，
// 让用户可以立即验证设置，再由界面明确提示保存失败。
func updateConfig(c *Config) error {
	c.sanitize()
	saveErr := saveConfig(c)
	cfgPtr.Store(c)

	// 日志级别允许热更新：面板保存后立即生效，无需重启
	setLogLevel(c.LogLevel)
	return saveErr
}

// modifiedFields 对比当前值与默认值，返回每个配置项是否被修改过。
// 键为扁平路径（如 "extract.bookmarks"），供网页面板渲染修改标记。
