// Package coresvc 是核心进程的服务层：持有生效配置、开机自启状态与日志，
// 供控制接口和托盘共同调用；平台动作由 Deps 注入，便于跨平台测试。
package coresvc

import (
	"crypto/rand"
	"encoding/hex"
	"sync"

	"vrtx/internal/config"
	"vrtx/internal/control"
	"vrtx/internal/logbuf"
)

// Deps 注入核心服务的平台动作与日志出口。
type Deps struct {
	Config         config.Config
	AutoStart      bool
	Ring           *logbuf.Ring
	ApplyConfig    func(config.Config) error
	SetAutoStart   func(bool) error
	Rebuild        func() error
	RegisterBridge func() error
	RemoveBridge   func() error
	Log            func(level logbuf.Level, format string, args ...any)
}

// Service 实现 control.Backend，并通知核心主循环退出或重启。
type Service struct {
	mu        sync.Mutex
	cfg       config.Config
	autoStart bool
	deps      Deps
	epoch     string

	rebuild *rebuildFlight

	quitOnce    sync.Once
	restartOnce sync.Once
	quit        chan struct{}
	restart     chan struct{}
}

// New 创建服务；配置会先归位非法值。
func New(d Deps) *Service {
	d.Config.Sanitize()
	return &Service{
		cfg:       d.Config,
		autoStart: d.AutoStart,
		deps:      d,
		epoch:     newEpoch(),
		quit:      make(chan struct{}),
		restart:   make(chan struct{}),
	}
}

// newEpoch 生成核心实例标识，进程重启后值随之变化。
func newEpoch() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(raw[:])
}

// State 返回当前配置与开机自启状态。
func (s *Service) State() control.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return control.State{Config: s.cfg, AutoStart: s.autoStart}
}

// Logs 返回日志快照或增量。
func (s *Service) Logs(after uint64) control.Logs {
	entries, reset, last := s.deps.Ring.After(after)
	return control.Logs{Entries: entries, LastSeq: last, Reset: reset, Epoch: s.epoch}
}

// ApplyConfig 保存并应用配置；写盘失败时配置仍在本次运行生效，并通过 warning 返回。
func (s *Service) ApplyConfig(next config.Config) (control.State, string) {
	next.Sanitize()
	saveErr := s.deps.ApplyConfig(next)
	s.mu.Lock()
	s.cfg = next
	state := control.State{Config: s.cfg, AutoStart: s.autoStart}
	s.mu.Unlock()
	if saveErr != nil {
		s.log(logbuf.Level("error"), "保存设置失败（本次运行仍已应用）：%v", saveErr)
		return state, saveErr.Error()
	}
	s.log(logbuf.Level("info"), "设置已保存并应用")
	return state, ""
}

// SetAutoStart 切换开机自启动并更新状态。
func (s *Service) SetAutoStart(on bool) (control.State, error) {
	if err := s.deps.SetAutoStart(on); err != nil {
		s.log(logbuf.Level("error"), "更新开机自启动失败：%v", err)
		return s.State(), err
	}
	s.mu.Lock()
	s.autoStart = on
	state := control.State{Config: s.cfg, AutoStart: s.autoStart}
	s.mu.Unlock()
	if on {
		s.log(logbuf.Level("info"), "已开启开机自动启动")
	} else {
		s.log(logbuf.Level("info"), "已关闭开机自动启动")
	}
	return state, nil
}

// rebuildFlight 是一次正在执行的重建；并发请求等待 done 后读取同一个结果。
type rebuildFlight struct {
	done chan struct{}
	err  error
}

// Rebuild 清理并重建搜索输出。并发请求复用同一次执行，避免重复写入同一输出目录。
func (s *Service) Rebuild() error {
	s.mu.Lock()
	if flight := s.rebuild; flight != nil {
		s.mu.Unlock()
		<-flight.done
		return flight.err
	}
	flight := &rebuildFlight{done: make(chan struct{})}
	s.rebuild = flight
	s.mu.Unlock()

	flight.err = s.deps.Rebuild()

	s.mu.Lock()
	if s.rebuild == flight {
		s.rebuild = nil
	}
	s.mu.Unlock()
	close(flight.done)
	return flight.err
}

// RegisterBridge 重新注册浏览器桥接。
func (s *Service) RegisterBridge() error {
	if err := s.deps.RegisterBridge(); err != nil {
		s.log(logbuf.Level("warn"), "%v", err)
		return err
	}
	s.log(logbuf.Level("info"), "已重新注册浏览器桥接")
	return nil
}

// RemoveBridge 移除浏览器桥接注册。
func (s *Service) RemoveBridge() error {
	if err := s.deps.RemoveBridge(); err != nil {
		s.log(logbuf.Level("error"), "移除浏览器桥接注册失败：%v", err)
		return err
	}
	s.log(logbuf.Level("info"), "已移除浏览器桥接注册和临时标签页数据")
	return nil
}

// Log 记录设置界面转发来的一条日志。
func (s *Service) Log(level, message string) {
	lv, ok := logbuf.ParseLevel(level)
	if !ok {
		lv = logbuf.LevelInfo
	}
	s.deps.Log(lv, "%s", message)
}

func (s *Service) log(level logbuf.Level, format string, args ...any) {
	if s.deps.Log != nil {
		s.deps.Log(level, format, args...)
	}
}

// RequestQuit 通知核心主循环退出，重复调用无副作用。
func (s *Service) RequestQuit() { s.quitOnce.Do(func() { close(s.quit) }) }

// RequestRestart 通知核心主循环重启，重复调用无副作用。
func (s *Service) RequestRestart() { s.restartOnce.Do(func() { close(s.restart) }) }

// QuitChan 在收到退出请求后关闭。
func (s *Service) QuitChan() <-chan struct{} { return s.quit }

// RestartChan 在收到重启请求后关闭。
func (s *Service) RestartChan() <-chan struct{} { return s.restart }

// Config 返回当前生效配置。
func (s *Service) Config() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}
