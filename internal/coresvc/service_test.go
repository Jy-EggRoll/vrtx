package coresvc

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vrtx/internal/config"
	"vrtx/internal/control"
	"vrtx/internal/logbuf"
)

type logRecord struct {
	level logbuf.Level
	msg   string
}

type testDeps struct {
	applied      []config.Config
	applyErr     error
	autoStartErr error
	rebuildErr   error
	bridgeErr    error
	logs         []logRecord
	ring         *logbuf.Ring
}

func (d *testDeps) deps() Deps {
	return Deps{
		Config:         *config.Default(),
		AutoStart:      false,
		Ring:           d.ring,
		ApplyConfig:    func(c config.Config) error { d.applied = append(d.applied, c); return d.applyErr },
		SetAutoStart:   func(bool) error { return d.autoStartErr },
		Rebuild:        func() error { return d.rebuildErr },
		RegisterBridge: func() error { return d.bridgeErr },
		RemoveBridge:   func() error { return d.bridgeErr },
		Log: func(level logbuf.Level, format string, args ...any) {
			d.logs = append(d.logs, logRecord{level: level, msg: fmt.Sprintf(format, args...)})
		},
	}
}

func newService(d *testDeps) *Service {
	if d.ring == nil {
		d.ring = logbuf.New(10)
	}
	return New(d.deps())
}

func TestStateStartsWithInjectedValues(t *testing.T) {
	d := &testDeps{}
	svc := newService(d)
	st := svc.State()
	if st.Config.IntervalSeconds != 1 || st.AutoStart {
		t.Fatalf("initial state = %+v", st)
	}
	if got := svc.Logs(0); got.LastSeq != 0 || len(got.Entries) != 0 {
		t.Fatalf("initial logs = %+v", got)
	}
}

func TestApplyConfigSanitizesAppliesAndReportsSaveFailure(t *testing.T) {
	d := &testDeps{}
	svc := newService(d)

	next := *config.Default()
	next.IntervalSeconds = 0
	next.Watch = false
	st, warning := svc.ApplyConfig(next)
	if warning != "" {
		t.Fatalf("unexpected warning: %q", warning)
	}
	if len(d.applied) != 1 || d.applied[0].IntervalSeconds != config.MinIntervalSeconds {
		t.Fatalf("applied config = %+v", d.applied)
	}
	if st.Config.IntervalSeconds != config.MinIntervalSeconds || st.Config.Watch {
		t.Fatalf("state = %+v", st)
	}
	if svc.Config().Watch {
		t.Fatal("service config not updated")
	}
	if len(d.logs) != 1 || d.logs[0].msg != "设置已保存并应用" {
		t.Fatalf("logs = %+v", d.logs)
	}

	d.applyErr = errors.New("磁盘只读")
	next = *config.Default()
	next.Watch = false
	st, warning = svc.ApplyConfig(next)
	if warning != "磁盘只读" {
		t.Fatalf("warning = %q, want 磁盘只读", warning)
	}
	if st.Config.Watch {
		t.Fatal("config not kept in memory after save failure")
	}
	if last := d.logs[len(d.logs)-1]; last.level != "error" || !strings.Contains(last.msg, "保存设置失败（本次运行仍已应用）") {
		t.Fatalf("error log = %+v", last)
	}
}

func TestSetAutoStartUpdatesStateAndLogsFailure(t *testing.T) {
	d := &testDeps{}
	svc := newService(d)

	st, err := svc.SetAutoStart(true)
	if err != nil {
		t.Fatalf("SetAutoStart: %v", err)
	}
	if !st.AutoStart || !svc.State().AutoStart {
		t.Fatalf("state = %+v", st)
	}
	if last := d.logs[len(d.logs)-1]; last.msg != "已开启开机自动启动" {
		t.Fatalf("log = %+v", last)
	}

	d.autoStartErr = errors.New("schtasks 失败")
	if _, err := svc.SetAutoStart(false); err == nil {
		t.Fatal("SetAutoStart error not returned")
	}
	if !svc.State().AutoStart {
		t.Fatal("failed toggle changed autoStart state")
	}
	if last := d.logs[len(d.logs)-1]; last.level != "error" || !strings.Contains(last.msg, "更新开机自启动失败") {
		t.Fatalf("error log = %+v", last)
	}
}

func TestRebuildAndBridgeOperations(t *testing.T) {
	d := &testDeps{}
	svc := newService(d)

	if err := svc.Rebuild(); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if err := svc.RegisterBridge(); err != nil {
		t.Fatalf("RegisterBridge: %v", err)
	}
	if err := svc.RemoveBridge(); err != nil {
		t.Fatalf("RemoveBridge: %v", err)
	}
	if got := []string{d.logs[0].msg, d.logs[1].msg}; got[0] != "已重新注册浏览器桥接" || got[1] != "已移除浏览器桥接注册和临时标签页数据" {
		t.Fatalf("bridge logs = %v", got)
	}

	d.rebuildErr = errors.New("清理失败")
	d.bridgeErr = errors.New("桥接清理失败")
	if err := svc.Rebuild(); err == nil {
		t.Fatal("rebuild error not returned")
	}
	if err := svc.RemoveBridge(); err == nil {
		t.Fatal("bridge error not returned")
	}
	if last := d.logs[len(d.logs)-1]; last.level != "error" || !strings.Contains(last.msg, "移除浏览器桥接注册失败") {
		t.Fatalf("bridge error log = %+v", last)
	}
}

func TestLogsIncrementalAndReset(t *testing.T) {
	d := &testDeps{ring: logbuf.New(2)}
	svc := newService(d)
	for i := range 4 {
		d.ring.Append("info", time.Unix(int64(i), 0), "m")
	}

	full := svc.Logs(0)
	if full.Reset || full.LastSeq != 4 || len(full.Entries) != 2 || full.Entries[0].Seq != 3 {
		t.Fatalf("full logs = %+v", full)
	}
	delta := svc.Logs(3)
	if delta.Reset || len(delta.Entries) != 1 || delta.Entries[0].Seq != 4 {
		t.Fatalf("delta logs = %+v", delta)
	}
	reset := svc.Logs(1)
	if !reset.Reset || len(reset.Entries) != 2 || reset.Entries[0].Seq != 3 {
		t.Fatalf("reset logs = %+v", reset)
	}
}

func TestLogValidatesLevel(t *testing.T) {
	d := &testDeps{}
	svc := newService(d)
	svc.Log("WARN", "hello")
	if len(d.logs) != 1 || d.logs[0].level != "warn" || d.logs[0].msg != "hello" {
		t.Fatalf("logs = %+v", d.logs)
	}
	svc.Log("bogus", "fallback")
	if len(d.logs) != 2 || d.logs[1].level != "info" {
		t.Fatalf("logs = %+v", d.logs)
	}
}

func TestQuitAndRestartSignalsAreIdempotent(t *testing.T) {
	d := &testDeps{}
	svc := newService(d)
	select {
	case <-svc.QuitChan():
		t.Fatal("quit channel closed before request")
	case <-svc.RestartChan():
		t.Fatal("restart channel closed before request")
	default:
	}
	svc.RequestQuit()
	svc.RequestQuit()
	svc.RequestRestart()
	svc.RequestRestart()
	select {
	case <-svc.QuitChan():
	case <-time.After(time.Second):
		t.Fatal("quit signal not delivered")
	}
	select {
	case <-svc.RestartChan():
	case <-time.After(time.Second):
		t.Fatal("restart signal not delivered")
	}
	if svc.State().Config != *config.Default() && svc.State().Config.IntervalSeconds != 1 {
		t.Fatalf("state changed: %+v", svc.State())
	}
}

var _ control.Backend = (*Service)(nil)

func TestLogsCarryCoreEpoch(t *testing.T) {
	first := newService(&testDeps{})
	second := newService(&testDeps{})
	firstEpoch := first.Logs(0).Epoch
	if firstEpoch == "" {
		t.Fatal("core epoch is empty")
	}
	if got := first.Logs(0).Epoch; got != firstEpoch {
		t.Fatalf("epoch changed within one service: %q -> %q", firstEpoch, got)
	}
	if second.Logs(0).Epoch == firstEpoch {
		t.Fatal("two core instances share the same epoch")
	}
}

func TestRebuildSingleFlight(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 4)
	var calls int32
	deps := (&testDeps{}).deps()
	deps.Rebuild = func() error {
		if atomic.AddInt32(&calls, 1) == 1 {
			close(started)
		}
		<-release
		return errors.New("重建失败")
	}
	svc := New(deps)

	run := func() { done <- svc.Rebuild() }
	go run()
	<-started
	for range 3 {
		go run()
	}
	// 给并发调用进入单飞等待的时间，释放后所有请求应共享同一次执行。
	time.Sleep(20 * time.Millisecond)
	close(release)
	for range 4 {
		if err := <-done; err == nil || err.Error() != "重建失败" {
			t.Fatalf("concurrent rebuild result = %v", err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("rebuild executions = %d, want 1", got)
	}
}

func TestRebuildRunsAgainAfterPreviousFlight(t *testing.T) {
	calls := 0
	d := &testDeps{}
	deps := d.deps()
	deps.Rebuild = func() error {
		calls++
		return nil
	}
	svc := New(deps)
	for range 2 {
		if err := svc.Rebuild(); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("sequential rebuilds = %d, want 2", calls)
	}
}
