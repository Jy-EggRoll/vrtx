package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"vrtx/internal/apppaths"
	"vrtx/internal/config"
	"vrtx/internal/control"
	"vrtx/internal/launch"
	"vrtx/internal/logbuf"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

// isolateTempDir 把系统临时目录指向测试目录，避免创建真实的 VRTX 临时目录。
func isolateTempDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
}

// fakeBackend 是内存中的核心控制接口，用来验证界面只通过接口读写状态。
type fakeBackend struct {
	mu sync.Mutex

	state        control.State
	stateErr     error
	stateCalls   int
	stateEntered chan struct{}
	stateGate    <-chan struct{}
	applyErr     error
	applyWarning string
	applied      []config.Config
	applyCount   int

	logs        control.Logs
	logsErr     error
	logsCalls   []uint64
	logsEntered chan struct{}
	logsGate    <-chan struct{}

	autoStartErr   error
	autoStartCalls int
	lastAutoStart  bool

	rebuildErr   error
	rebuildCalls int
	bridgeErr    error
	registers    int
	removes      int
	quitCalls    int

	logLevel string
	logMsg   string
	logCalls []string
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{state: control.State{Config: *config.Default()}}
}

func (f *fakeBackend) setLogs(logs control.Logs) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs = logs
}

func (f *fakeBackend) logsCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.logsCalls)
}

func (f *fakeBackend) lastLogsAfter() (uint64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.logsCalls) == 0 {
		return 0, false
	}
	return f.logsCalls[len(f.logsCalls)-1], true
}

func (f *fakeBackend) State(context.Context) (control.State, error) {
	f.mu.Lock()
	f.stateCalls++
	entered, gate := f.stateEntered, f.stateGate
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stateErr != nil {
		return control.State{}, f.stateErr
	}
	return f.state, nil
}

func (f *fakeBackend) Logs(_ context.Context, after uint64) (control.Logs, error) {
	f.mu.Lock()
	f.logsCalls = append(f.logsCalls, after)
	entered, gate := f.logsEntered, f.logsGate
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.logsErr != nil {
		return control.Logs{}, f.logsErr
	}
	return f.logs, nil
}

func (f *fakeBackend) stateCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stateCalls
}

func (f *fakeBackend) ApplyConfig(_ context.Context, cfg config.Config) (control.ApplyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.applyErr != nil {
		return control.ApplyResult{}, f.applyErr
	}
	f.applyCount++
	f.applied = append(f.applied, cfg)
	f.state.Config = cfg
	return control.ApplyResult{State: f.state, Warning: f.applyWarning}, nil
}

func (f *fakeBackend) SetAutoStart(_ context.Context, on bool) (control.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoStartCalls++
	f.lastAutoStart = on
	if f.autoStartErr != nil {
		return control.State{}, f.autoStartErr
	}
	f.state.AutoStart = on
	return f.state, nil
}

func (f *fakeBackend) Rebuild(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rebuildCalls++
	return f.rebuildErr
}

func (f *fakeBackend) RegisterBridge(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registers++
	return f.bridgeErr
}

func (f *fakeBackend) RemoveBridge(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removes++
	return f.bridgeErr
}

func (f *fakeBackend) Log(_ context.Context, level, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logLevel, f.logMsg = level, message
	f.logCalls = append(f.logCalls, message)
	return nil
}

func (f *fakeBackend) Quit(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quitCalls++
	return nil
}

func (f *fakeBackend) applyCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.applyCount
}

func (f *fakeBackend) quitCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quitCalls
}

func startTestApp(t *testing.T, b backend, opts launch.Options) *nsgotest.App {
	t.Helper()
	t.Setenv(apppaths.ConfigDirEnv, t.TempDir())
	isolateTempDir(t)
	return nsgotest.StartApp(t, newAppWith(func() (backend, error) { return b, nil }, opts),
		nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
	)
}

func startOfflineApp(t *testing.T, connectErr error, opts launch.Options) *nsgotest.App {
	t.Helper()
	t.Setenv(apppaths.ConfigDirEnv, t.TempDir())
	isolateTempDir(t)
	return nsgotest.StartApp(t, newAppWith(func() (backend, error) { return nil, connectErr }, opts),
		nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
	)
}

// startStateApp 构造只含状态与日志逻辑的界面，便于直接验证后台探测的回帖行为。
func startStateApp(t *testing.T, b backend, liveness bool) (*nsgotest.App, *state) {
	t.Helper()
	t.Setenv(apppaths.ConfigDirEnv, t.TempDir())
	isolateTempDir(t)
	var s *state
	app := nsgotest.StartApp(t, func(app *core.Scope) {
		s = newState(app, *config.Default(), launch.Options{Page: launch.PageSettings})
		s.backend = b
		setMainViewForTest(app, s)
		if liveness {
			s.startCoreLiveness()
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.Surface("index:0").Find("id:vrtx-root")
	return app, s
}

// connectionFailure 构造控制包会判定为连接中断的错误。
func connectionFailure(text string) error {
	return fmt.Errorf("%s：%w", text, control.ErrConnection)
}

func TestSettingsShowsCoreState(t *testing.T) {
	b := newFakeBackend()
	b.state.AutoStart = true
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Find("id:vrtx-root")
	if got := surface.Find("id:version").Text; got != "vdev" {
		t.Fatalf("version = %q, want vdev", got)
	}
	if surface.Exists("id:logs-page") {
		t.Fatal("logs page shown on settings startup")
	}
	surface.Find("id:check-for-updates")
	if b.logsCallCount() != 0 {
		t.Fatalf("logs requested on settings page: %d", b.logsCallCount())
	}

	// 核心给出 AutoStart=true，首次点击开关应请求关闭，说明启动时已同步核心状态。
	surface.Press("id:autostart-switch")
	app.WaitUntil(time.Second, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.autoStartCalls == 1
	})
	b.mu.Lock()
	last := b.lastAutoStart
	b.mu.Unlock()
	if last {
		t.Fatal("autostart toggle did not start from core state")
	}
}

func TestDraftEditingDoesNotApplyUntilSave(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:watch-switch")
	if b.applyCalls() != 0 {
		t.Fatalf("editing draft applied config %d times", b.applyCalls())
	}
	surface.Press("id:save-config")
	app.Settle()
	if b.applyCalls() != 1 {
		t.Fatalf("apply calls = %d, want 1", b.applyCalls())
	}
	b.mu.Lock()
	applied := b.applied[0]
	b.mu.Unlock()
	if applied.Watch {
		t.Fatal("saved config did not carry the edited watch=false")
	}
	if got := surface.Find("id:status").Text; got != "设置已保存并生效" {
		t.Fatalf("status = %q", got)
	}

	surface.Press("id:restore-defaults")
	if got := surface.Find("id:status").Text; got != "已填入默认值，点击保存后生效" {
		t.Fatalf("restore status = %q", got)
	}
	if b.applyCalls() != 1 {
		t.Fatalf("restore defaults applied config: %d", b.applyCalls())
	}
	surface.Press("id:save-config")
	app.Settle()
	if b.applyCalls() != 2 {
		t.Fatalf("apply calls after restore = %d, want 2", b.applyCalls())
	}
	b.mu.Lock()
	applied = b.applied[1]
	b.mu.Unlock()
	if !applied.Watch || applied.IntervalSeconds != 1 {
		t.Fatalf("restored config = %+v", applied)
	}
}

func TestSaveFailureWarningKeepsAppliedState(t *testing.T) {
	b := newFakeBackend()
	b.applyWarning = "磁盘只读"
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:watch-switch")
	surface.Press("id:save-config")
	app.Settle()
	if got := surface.Find("id:status").Text; got != "设置已在本次运行生效，但保存失败，请查看日志" {
		t.Fatalf("status = %q", got)
	}
	if b.applyCalls() != 1 {
		t.Fatalf("apply calls = %d", b.applyCalls())
	}
}

func TestOfflineCoreShowsNoticeAndSavesConfigLocally(t *testing.T) {
	app := startOfflineApp(t, errors.New("no core"), launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	if got := surface.Find("id:status").Text; !strings.Contains(got, "未连接核心进程") {
		t.Fatalf("offline status = %q", got)
	}
	surface.Press("id:watch-switch")
	surface.Press("id:save-config")
	app.Settle()
	if got := surface.Find("id:status").Text; !strings.Contains(got, "配置已保存到本地文件，但核心进程未连接") {
		t.Fatalf("offline save status = %q", got)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Watch {
		t.Fatal("offline save did not persist watch=false")
	}

	surface.Press("id:autostart-switch")
	if got := surface.Find("id:status").Text; !strings.Contains(got, "未连接核心进程") {
		t.Fatalf("offline autostart status = %q", got)
	}
}

func TestSaveAfterCoreDisconnectFallsBackToLocalFile(t *testing.T) {
	b := newFakeBackend()
	b.applyErr = connectionFailure("核心进程已退出")
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:watch-switch")
	surface.Press("id:save-config")
	app.Settle()
	if got := surface.Find("id:status").Text; !strings.Contains(got, "配置已保存到本地文件，但核心进程未连接") {
		t.Fatalf("disconnect save status = %q", got)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Watch {
		t.Fatal("fallback save did not persist watch=false")
	}
}

func TestSaveBusinessErrorDoesNotWriteLocalFile(t *testing.T) {
	b := newFakeBackend()
	b.applyErr = errors.New("核心拒绝：日志目录不可写")
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:watch-switch")
	surface.Press("id:save-config")
	app.Settle()
	if got := surface.Find("id:status").Text; !strings.Contains(got, "保存设置失败：核心拒绝") {
		t.Fatalf("business save status = %q", got)
	}
	path, err := config.Path()
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("business error wrote local config: %v", err)
	}
}

func TestOfflineOperationReconnectsCore(t *testing.T) {
	t.Setenv(apppaths.ConfigDirEnv, t.TempDir())
	isolateTempDir(t)
	b := newFakeBackend()
	var connects int32
	app := nsgotest.StartApp(t, newAppWith(func() (backend, error) {
		if atomic.AddInt32(&connects, 1) == 1 {
			return nil, errors.New("no core")
		}
		return b, nil
	}, launch.Options{Page: launch.PageSettings}),
		nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
	)
	surface := app.Surface("index:0")
	if got := surface.Find("id:status").Text; !strings.Contains(got, "未连接核心进程") {
		t.Fatalf("offline status = %q", got)
	}

	surface.Press("id:watch-switch")
	surface.Press("id:save-config")
	app.WaitUntil(time.Second, func() bool { return b.applyCalls() == 1 })
	if got := surface.Find("id:status").Text; got != "设置已保存并生效" {
		t.Fatalf("reconnect save status = %q", got)
	}
	if atomic.LoadInt32(&connects) != 2 {
		t.Fatalf("connect calls = %d, want 2", connects)
	}
}

func TestAutoStartToggleUsesCoreAndReportsFailure(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:autostart-switch")
	app.WaitUntil(time.Second, func() bool {
		return surface.Find("id:status").Text == "已开启开机自动启动"
	})
	b.mu.Lock()
	if !b.state.AutoStart || b.autoStartCalls != 1 {
		b.mu.Unlock()
		t.Fatalf("autostart not applied: state=%+v calls=%d", b.state, b.autoStartCalls)
	}
	b.mu.Unlock()

	b.mu.Lock()
	b.autoStartErr = errors.New("schtasks 失败")
	b.mu.Unlock()
	surface.Press("id:autostart-switch")
	app.WaitUntil(time.Second, func() bool {
		return surface.Find("id:status").Text == "更新开机自启动失败，请查看日志"
	})
}

func TestRebuildAndBridgeOperationsUseCore(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:rebuild-row")
	app.WaitUntil(time.Second, func() bool {
		return surface.Find("id:status").Text == "清理并重建完成"
	})
	b.mu.Lock()
	if b.rebuildCalls != 1 {
		b.mu.Unlock()
		t.Fatalf("rebuild calls = %d", b.rebuildCalls)
	}
	b.mu.Unlock()

	surface.Press("id:register-bridge-row")
	app.WaitUntil(time.Second, func() bool {
		return strings.Contains(surface.Find("id:status").Text, "已注册浏览器桥接")
	})
	b.mu.Lock()
	if b.registers != 1 {
		b.mu.Unlock()
		t.Fatalf("register calls = %d", b.registers)
	}
	b.mu.Unlock()

	surface.Press("id:remove-bridge-row")
	surface.Find("id:remove-browser-bridge-dialog")
	surface.Press("id:remove-browser-bridge")
	app.WaitUntil(time.Second, func() bool {
		return strings.Contains(surface.Find("id:status").Text, "已移除浏览器桥接注册")
	})
	b.mu.Lock()
	if b.removes != 1 {
		b.mu.Unlock()
		t.Fatalf("remove calls = %d", b.removes)
	}
	b.mu.Unlock()

	b.mu.Lock()
	b.rebuildErr = errors.New("清理失败")
	b.bridgeErr = errors.New("桥接失败")
	b.mu.Unlock()
	surface.Press("id:rebuild-row")
	app.WaitUntil(time.Second, func() bool {
		return surface.Find("id:status").Text == "清理并重建失败，请查看日志"
	})
	surface.Press("id:register-bridge-row")
	app.WaitUntil(time.Second, func() bool {
		return surface.Find("id:status").Text == "注册浏览器桥接失败，请查看日志"
	})
}

func TestClosingWindowExitsSettingsProcess(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	app.Surface("index:0").Find("id:vrtx-root")

	if !app.CloseWindow() {
		t.Fatal("closing the settings window was canceled")
	}
	app.Settle()
	if app.Quits == 0 {
		t.Fatal("closing the settings window did not quit the app")
	}
	if b.quitCount() != 0 {
		t.Fatal("closing the settings window quit the core")
	}
}

func TestOnAppQuitQuitsCoreForPendingInstall(t *testing.T) {
	// nsgotest 关闭窗口只统计退出次数，不执行 OnQuit；这里直接验证退出回调
	// 在有待安装更新时会请求核心退出，普通关闭时不会。
	for _, pending := range []bool{false, true} {
		b := newFakeBackend()
		var quit func()
		app := nsgotest.StartApp(t, func(app *core.Scope) {
			s := newState(app, *config.Default(), launch.Options{Page: launch.PageSettings})
			s.backend = b
			s.installPending.Store(pending)
			quit = s.onAppQuit
			setMainViewForTest(app, s)
		}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
		app.Surface("index:0").Find("id:vrtx-root")
		quit()
		want := 0
		if pending {
			want = 1
		}
		if got := b.quitCount(); got != want {
			t.Fatalf("installPending=%v quit calls = %d, want %d", pending, got, want)
		}
	}
}

func TestLogsOnlyRefreshWhileVisible(t *testing.T) {
	b := newFakeBackend()
	b.setLogs(control.Logs{
		Epoch: "core-a",
		Entries: []logbuf.Entry{
			{Seq: 1, Level: "info", Time: time.Unix(1, 0), Msg: "第一条日志"},
			{Seq: 2, Level: "warn", Time: time.Unix(2, 0), Msg: "第二条日志"},
		},
		LastSeq: 2,
	})
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	app.Advance(logPollInterval * 3)
	if b.logsCallCount() != 0 {
		t.Fatalf("logs requested while on settings page: %d calls", b.logsCallCount())
	}

	surface.Press("id:nav-logs")
	app.WaitUntil(time.Second, func() bool { return b.logsCallCount() == 1 })
	if logs, ok := b.lastLogsAfter(); !ok || logs != 0 {
		t.Fatalf("first logs request after = %d, ok=%v, want full snapshot (0)", logs, ok)
	}
	app.WaitFor("text:第二条日志", time.Second)

	b.setLogs(control.Logs{
		Epoch:   "core-a",
		Entries: []logbuf.Entry{{Seq: 3, Level: "error", Time: time.Unix(3, 0), Msg: "第三条日志"}},
		LastSeq: 3,
	})
	app.Advance(logPollInterval)
	app.WaitUntil(time.Second, func() bool {
		after, ok := b.lastLogsAfter()
		return ok && after == 2
	})
	app.WaitFor("text:第三条日志", time.Second)

	// 核心返回已丢弃期间的完整快照时，界面用快照替换本地列表。
	b.setLogs(control.Logs{
		Epoch:   "core-a",
		Entries: []logbuf.Entry{{Seq: 20, Level: "info", Time: time.Unix(20, 0), Msg: "重置后的日志"}},
		LastSeq: 20,
		Reset:   true,
	})
	app.Advance(logPollInterval)
	app.WaitUntil(time.Second, func() bool {
		after, _ := b.lastLogsAfter()
		return after == 3
	})
	app.WaitFor("text:重置后的日志", time.Second)
	if surface.Exists("text:第一条日志") {
		t.Fatal("old log entry stayed after reset")
	}

	// 切回设置页后不再请求核心。
	surface.Press("id:nav-settings")
	app.Settle()
	calls := b.logsCallCount()
	app.Advance(logPollInterval * 3)
	if b.logsCallCount() != calls {
		t.Fatalf("logs polled after leaving page: %d -> %d", calls, b.logsCallCount())
	}

	// 重新进入日志页先拉全量，随后只保留一条轮询链，不会重复请求。
	before := b.logsCallCount()
	surface.Press("id:nav-logs")
	app.WaitUntil(time.Second, func() bool {
		after, ok := b.lastLogsAfter()
		return ok && after == 0 && b.logsCallCount() > before
	})
	before = b.logsCallCount()
	app.Advance(logPollInterval)
	app.WaitUntil(time.Second, func() bool { return b.logsCallCount() == before+1 })
}

func TestLogsResetWhenCoreEpochChanges(t *testing.T) {
	b := newFakeBackend()
	b.setLogs(control.Logs{
		Epoch: "core-a",
		Entries: []logbuf.Entry{
			{Seq: 1, Level: "info", Time: time.Unix(1, 0), Msg: "旧实例日志"},
			{Seq: 2, Level: "info", Time: time.Unix(2, 0), Msg: "旧实例后续"},
		},
		LastSeq: 2,
	})
	app := startTestApp(t, b, launch.Options{Page: launch.PageLogs})
	surface := app.Surface("index:0")
	app.WaitFor("text:旧实例日志", time.Second)

	b.setLogs(control.Logs{
		Epoch:   "core-b",
		Entries: []logbuf.Entry{{Seq: 1, Level: "info", Time: time.Unix(3, 0), Msg: "新实例日志"}},
		LastSeq: 1,
	})
	app.Advance(logPollInterval)
	app.WaitFor("text:新实例日志", time.Second)
	if surface.Exists("text:旧实例日志") || surface.Exists("text:旧实例后续") {
		t.Fatal("old instance logs stayed after core restart")
	}
}

func TestLogsFetchDoesNotBlockUI(t *testing.T) {
	b := newFakeBackend()
	b.setLogs(control.Logs{
		Epoch:   "core-a",
		Entries: []logbuf.Entry{{Seq: 1, Level: "info", Time: time.Unix(1, 0), Msg: "后台日志"}},
		LastSeq: 1,
	})
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	b.logsGate = gate
	b.logsEntered = entered
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	surface := app.Surface("index:0")

	surface.Press("id:nav-logs")
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("log request did not start in the background")
	}
	// 日志请求被挡住时界面仍能继续取到页面内容。
	surface.Find("id:logs-page")
	close(gate)
	app.WaitFor("text:后台日志", time.Second)
}

func TestCoreExitClosesSettingsWindow(t *testing.T) {
	b := newFakeBackend()
	app, s := startStateApp(t, b, true)
	surface := app.Surface("index:0")

	b.mu.Lock()
	b.stateErr = errors.New("核心进程已退出")
	b.mu.Unlock()
	for miss := 1; miss <= coreLivenessMisses; miss++ {
		app.Advance(coreLivenessInterval)
		app.WaitUntil(time.Second, func() bool { return s.coreMisses >= miss || app.Quits > 0 })
	}
	app.WaitUntil(time.Second, func() bool { return app.Quits > 0 })
	if got := surface.Find("id:status").Text; !strings.Contains(got, "核心进程已退出") {
		t.Fatalf("status = %q", got)
	}
}

func TestCoreRestartKeepsSettingsWindowOpen(t *testing.T) {
	b := newFakeBackend()
	app, s := startStateApp(t, b, true)

	// 一次短暂失败（核心重启中）不应关闭界面，随后恢复即可。
	b.mu.Lock()
	b.stateErr = errors.New("连接被拒绝")
	b.mu.Unlock()
	app.Advance(coreLivenessInterval)
	app.WaitUntil(time.Second, func() bool { return s.coreMisses == 1 })
	b.mu.Lock()
	b.stateErr = nil
	b.mu.Unlock()
	app.Advance(coreLivenessInterval)
	app.WaitUntil(time.Second, func() bool { return s.coreMisses == 0 && b.stateCallCount() >= 2 })
	for range coreLivenessMisses - 1 {
		app.Advance(coreLivenessInterval)
	}
	app.Settle()
	if app.Quits != 0 {
		t.Fatal("settings window closed after a brief core restart")
	}
}

func TestLivenessProbeDoesNotBlockUI(t *testing.T) {
	b := newFakeBackend()
	app, s := startStateApp(t, b, false)
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	b.mu.Lock()
	b.stateGate = gate
	b.stateEntered = entered
	b.mu.Unlock()
	s.startCoreLiveness()
	surface := app.Surface("index:0")

	app.Advance(coreLivenessInterval)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("liveness request did not start in the background")
	}
	// 探测被挡住时界面仍可切换页面。
	surface.Press("id:nav-logs")
	app.Settle()
	surface.Find("id:logs-page")
	close(gate)
	app.WaitUntil(time.Second, func() bool { return s.coreMisses == 0 && b.stateCallCount() >= 1 })
	if app.Quits != 0 {
		t.Fatal("settings window closed after a successful liveness probe")
	}
}

func TestCheckUpdatesButtonStillWorks(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{} }
	surface := app.Surface("index:0")
	surface.Press("id:check-for-updates")
	app.WaitUntil(3*time.Second, func() bool { return len(app.UpdateChecks) == 1 })
}

func TestLogsPageWithoutCoreShowsEmptyState(t *testing.T) {
	app := startOfflineApp(t, errors.New("no core"), launch.Options{Page: launch.PageLogs})
	surface := app.Surface("index:0")
	surface.Find("id:logs-page")
	app.WaitFor("text:当前还没有日志", time.Second)
	app.Advance(logPollInterval * 2)
	if got := surface.Find("id:status").Text; !strings.Contains(got, "未连接核心进程") {
		t.Fatalf("offline logs status = %q", got)
	}
}

func TestLaunchDataSwitchesPageAndChecksUpdates(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings})
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{} }
	surface := app.Surface("index:0")

	payload := launch.Options{Page: launch.PageLogs, CheckUpdates: true}.Encode()
	app.Launch(nsgotest.Launch{Data: payload})
	app.Settle()
	surface.Find("id:logs-page")
	app.WaitUntil(3*time.Second, func() bool { return len(app.UpdateChecks) == 1 })

	// 再次从托盘点击“检查更新…”会再次检查。
	app.Launch(nsgotest.Launch{Data: payload})
	app.WaitUntil(3*time.Second, func() bool { return len(app.UpdateChecks) == 2 })
}

func TestStartupCheckUpdatesOption(t *testing.T) {
	b := newFakeBackend()
	app := startTestApp(t, b, launch.Options{Page: launch.PageSettings, CheckUpdates: true})
	app.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{} }
	app.WaitUntil(3*time.Second, func() bool { return len(app.UpdateChecks) == 1 })

	// 首次收到的启动载荷与启动参数相同，不重复检查。
	app.Launch(nsgotest.Launch{Data: launch.Options{Page: launch.PageSettings, CheckUpdates: true}.Encode()})
	app.Settle()
	if len(app.UpdateChecks) != 1 {
		t.Fatalf("startup payload repeated update check: %d", len(app.UpdateChecks))
	}
}

func setMainViewForTest(app *core.Scope, s *state) {
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node { return rootView(cx, app, s) })
}
