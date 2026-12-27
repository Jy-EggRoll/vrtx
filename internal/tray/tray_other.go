//go:build !windows

// Package tray 在非 Windows 平台不显示托盘，核心进程仍可通过控制接口运行。
package tray

// Actions 与 Windows 实现保持一致。
type Actions struct {
	OpenSettings func()
	OpenLogs     func()
	CheckUpdates func()
	AutoStart    func() bool
	SetAutoStart func(bool) error
	Restart      func()
	Quit         func()
}

// Tray 是非 Windows 平台的空实现。
type Tray struct{}

// Start 返回空托盘。
func Start(Actions) (*Tray, error) { return &Tray{}, nil }

// Stop 无操作。
func (t *Tray) Stop() {}
