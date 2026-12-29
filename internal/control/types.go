// Package control 定义核心进程与设置界面之间的本地控制接口与发现文件。
// 接口只监听回环地址，请求需要携带随机令牌。
package control

import (
	"vrtx/internal/config"
	"vrtx/internal/logbuf"
)

// Info 是发现文件内容，供设置界面连接核心。
type Info struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

// Valid 校验发现信息是否完整可信。
func (i Info) Valid() bool {
	return i.Port > 0 && i.Port <= 65535 && len(i.Token) >= 16 && i.PID > 0
}

// State 是核心提供给设置界面的状态。
type State struct {
	Config    config.Config `json:"config"`
	AutoStart bool          `json:"autoStart"`
}

// Logs 是一次日志查询的结果。Reset 为 true 时 Entries 是完整快照，
// 界面应用它替换本地列表。Epoch 标识核心实例，重启后变化，界面据此重置日志。
type Logs struct {
	Entries []logbuf.Entry `json:"entries"`
	LastSeq uint64         `json:"lastSeq"`
	Reset   bool           `json:"reset,omitempty"`
	Epoch   string         `json:"epoch,omitempty"`
}

// ApplyResult 是应用配置的结果；Warning 非空表示已在内存生效但写盘失败。
type ApplyResult struct {
	State   State  `json:"state"`
	Warning string `json:"warning,omitempty"`
}

// LogRequest 是设置界面请核心代为记录的一条日志。
type LogRequest struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

// ErrorResponse 是控制接口返回错误时的结构。
type ErrorResponse struct {
	Error string `json:"error"`
}

// Backend 是控制接口背后的核心服务。
type Backend interface {
	State() State
	Logs(after uint64) Logs
	ApplyConfig(config.Config) (State, string)
	SetAutoStart(bool) (State, error)
	Rebuild() error
	RegisterBridge() error
	RemoveBridge() error
	Log(level, message string)
	RequestRestart()
	RequestQuit()
}
