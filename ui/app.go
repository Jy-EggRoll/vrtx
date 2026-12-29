// Package ui 是 VRTX 的 nsgo 设置界面进程。它只负责设置与日志两个页面，
// 通过控制接口读写核心状态，关闭窗口即退出整个界面进程。
package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/updater"

	"vrtx/internal/apppaths"
	"vrtx/internal/config"
	"vrtx/internal/control"
	"vrtx/internal/launch"
	"vrtx/internal/logbuf"
)

const (
	pageSettings = launch.PageSettings
	pageLogs     = launch.PageLogs

	// coreReadyTimeout 是启动时等待核心就绪的总时长；stateRequestTimeout 是
	// 普通状态请求的上限。重建等长操作由界面单独给出更长的 ctx。
	coreReadyTimeout    = 8 * time.Second
	stateRequestTimeout = 2 * time.Second
	probeTimeout        = time.Second

	// 核心退出后设置界面应随之关闭；连续几次检查都失败才判定核心已退出，
	// 给核心重启留出重新写入发现文件的时间。
	coreLivenessInterval = 2 * time.Second
	coreLivenessMisses   = 4
)

// backend 是设置界面依赖的核心控制接口，测试可以注入内存实现。
type backend interface {
	State(context.Context) (control.State, error)
	Logs(context.Context, uint64) (control.Logs, error)
	ApplyConfig(context.Context, config.Config) (control.ApplyResult, error)
	SetAutoStart(context.Context, bool) (control.State, error)
	Rebuild(context.Context) error
	RegisterBridge(context.Context) error
	RemoveBridge(context.Context) error
	Log(context.Context, string, string) error
	Quit(context.Context) error
}

// Run 启动设置界面。主窗口使用 Mica，关闭窗口后进程退出；页面与检查更新
// 参数来自启动命令行，后续单实例交接也通过 LaunchData 传入同样的参数。
func Run(opts launch.Options) {
	// 更新功能依赖 nsgo.Run 的应用作用域，只能随设置界面进程启动。
	if err := updater.Configure(updater.Config{Policy: updatePolicy}); err != nil {
		fmt.Fprintln(os.Stderr, "初始化更新策略失败：", err)
	}
	nsgo.Run(newAppWith(connectBackend, opts),
		nsgo.WindowMaterial(core.WindowMaterialMica),
		nsgo.LaunchData(encodeLaunch),
	)
}

// encodeLaunch 把启动参数编码为界面进程的页面请求。
func encodeLaunch(args []string) ([]byte, error) {
	return launch.OptionsFromArgs(args).Encode(), nil
}

// updatePolicy 保留便携版只打开下载页的策略；NSGo 安装版继续使用默认安装策略。
func updatePolicy(origin updater.Origin) updater.Action {
	if origin.Kind == updater.OriginPortable || origin.Kind == updater.OriginBinary {
		return updater.ActionPage
	}
	return updater.DefaultPolicy(origin)
}

// newAppWith 允许测试替换核心连接方式与启动参数。
func newAppWith(connect func() (backend, error), opts launch.Options) func(*core.Scope) {
	return func(app *core.Scope) {
		run(app, connect, opts)
	}
}

func run(app *core.Scope, connect func() (backend, error), opts launch.Options) {
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		cfg = config.Default()
	}
	// 默认 ShutdownOnLastWindowClose：关闭设置窗口即结束界面进程。
	app.SetShutdownMode(core.ShutdownOnLastWindowClose)
	s := newState(app, *cfg, opts)
	s.connect = connect
	if cfgErr != nil {
		s.status.Set("配置读取失败，已使用默认值：" + cfgErr.Error())
	}

	if b, err := connect(); err != nil {
		s.status.Set("未连接核心进程，配置会保存到本地文件；再次操作时会尝试重新连接：" + err.Error())
	} else {
		s.backend = b
		ctx, cancel := context.WithTimeout(context.Background(), stateRequestTimeout)
		st, err := b.State(ctx)
		cancel()
		if err != nil {
			s.status.Set("读取核心状态失败：" + err.Error())
		} else {
			s.applyState(st)
		}
	}

	if opts.CheckUpdates {
		s.checkForUpdates()
	}

	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() { applyMainWindowIcon(cx) })
		return rootView(cx, app, s)
	})
	app.Effect(func() { s.syncLogActivity(app) })
	app.OnQuit(func(context.Context) { s.onAppQuit() })
	desktop.OnLaunchData(app, func(data []byte) {
		s.handleLaunch(app, data)
	})
	if s.backend != nil {
		s.startCoreLiveness()
	}
}

// startCoreLiveness 启动核心存活检查；重连成功后再次调用也不会重复启动。
func (s *state) startCoreLiveness() {
	if s.livenessActive || s.backend == nil {
		return
	}
	s.livenessActive = true
	s.watchCoreLiveness()
}

// watchCoreLiveness 在后台探测核心，结果回到界面线程更新状态。托盘“退出”
// 会结束整个 VRTX，而“重启”期间新核心会重新写入发现文件，连接成功后
// 检查计数归零。探测本身不占界面线程。
func (s *state) watchCoreLiveness() {
	s.app.AfterFunc(coreLivenessInterval, func() {
		if s.backend == nil {
			s.livenessActive = false
			return
		}
		b := s.backend
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := b.State(ctx)
			s.app.Post(func() { s.handleLiveness(b, err) })
		}()
	})
}

func (s *state) handleLiveness(b backend, err error) {
	if b != s.backend {
		if s.backend == nil {
			s.livenessActive = false
			return
		}
		s.watchCoreLiveness()
		return
	}
	if err == nil {
		s.coreMisses = 0
	} else {
		s.coreMisses++
		if s.coreMisses >= coreLivenessMisses {
			s.livenessActive = false
			s.status.Set("核心进程已退出，正在关闭设置界面")
			s.app.Quit()
			return
		}
	}
	s.watchCoreLiveness()
}

// onAppQuit 在界面退出时若已有待安装的更新，先请核心退出，避免安装器关闭
// 占用中的可执行文件。
func (s *state) onAppQuit() {
	if s.installPending.Load() {
		s.quitCoreForUpdate(150 * time.Millisecond)
	}
}

type state struct {
	app     *core.Scope
	backend backend
	connect func() (backend, error)

	initialLaunch      launch.Options
	initialPayloadSeen bool

	page   *core.Signal[string]
	logs   *core.Signal[[]logbuf.Entry]
	status *core.Signal[string]

	autoStart *core.Signal[bool]
	config    *core.Signal[config.Config]

	logActive      atomic.Bool
	logLastSeq     uint64
	logEpoch       string
	logGeneration  uint64
	logPollPending bool

	cleanupOpen  *core.Signal[bool]
	extensionDir string

	updateFinding  *core.Signal[bool]
	updateNotice   *core.Signal[string]
	installPending atomic.Bool

	coreMisses     int
	livenessActive bool
	disconnected   bool
}

func newState(app *core.Scope, cfg config.Config, opts launch.Options) *state {
	extensionDir, _ := apppaths.ResourceDirectory("browser-extension")
	page := opts.Page
	if page != pageLogs {
		page = pageSettings
	}
	opts.Page = page
	return &state{
		app:           app,
		initialLaunch: opts,
		page:          core.NewSignal(app, page),
		logs:          core.NewSignalFunc(app, []logbuf.Entry(nil), nil),
		status:        core.NewSignal(app, ""),
		autoStart:     core.NewSignal(app, false),
		config:        core.NewSignal(app, cfg),
		cleanupOpen:   core.NewSignal(app, false),
		extensionDir:  extensionDir,
		updateFinding: core.NewSignal(app, false),
		updateNotice:  core.NewSignal(app, ""),
	}
}

// applyState 用核心状态初始化界面。
func (s *state) applyState(st control.State) {
	s.config.Set(st.Config)
	s.autoStart.Set(st.AutoStart)
}

// handleLaunch 处理单实例交接来的页面请求；首次启动的载荷与启动参数相同，
// 只刷新页面，不重复触发启动时已经执行过的检查更新。
func (s *state) handleLaunch(app *core.Scope, data []byte) {
	opts := launch.Decode(data)
	s.showPage(app, opts.Page)
	sameAsStartup := !s.initialPayloadSeen && opts == s.initialLaunch
	s.initialPayloadSeen = true
	if opts.CheckUpdates && !sameAsStartup {
		s.checkForUpdates()
	}
}

// showPage 切换页面并在需要时把已有窗口带到前台。
func (s *state) showPage(app *core.Scope, page string) {
	if page != pageLogs {
		page = pageSettings
	}
	s.page.Set(page)
	if window := desktop.MainWindow(app); window != nil {
		window.Show()
		window.Focus()
	}
}

// editConfig 修改本地草稿；点击“保存并应用”后才提交给核心。
func (s *state) editConfig(change func(*config.Config)) {
	next := s.config.Get()
	change(&next)
	s.config.Set(next)
}

// ensureBackend 在核心未连接时尝试重新连接。只在用户操作时调用，不做常驻轮询。
func (s *state) ensureBackend() bool {
	if s.backend != nil {
		return true
	}
	if s.connect == nil {
		s.status.Set("未连接核心进程")
		return false
	}
	b, err := s.connect()
	if err != nil {
		s.status.Set("未连接核心进程，配置会保存到本地文件；再次操作时会尝试重新连接：" + err.Error())
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), stateRequestTimeout)
	st, err := b.State(ctx)
	cancel()
	if err != nil {
		s.status.Set("连接核心进程失败：" + err.Error())
		return false
	}
	s.backend = b
	// 重连只同步自启动状态，保留用户尚未保存的配置草稿。
	s.autoStart.Set(st.AutoStart)
	s.startCoreLiveness()
	s.status.Set("已重新连接核心进程")
	if s.page.Get() == pageLogs && s.logActive.Load() {
		s.reloadLogs()
	}
	return true
}

func (s *state) saveConfig() {
	next := s.config.Get()
	next.Sanitize()
	if !s.ensureBackend() {
		s.saveOffline(next)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := s.backend.ApplyConfig(ctx, next)
	if err != nil {
		if control.IsConnectionError(err) {
			// 连接中断时与离线状态一样写入本地配置文件，核心下次启动会读取它。
			s.backend = nil
			s.saveOffline(next)
			return
		}
		// 核心已经收到请求并拒绝时不能回退本地写盘，否则会掩盖真实错误。
		s.status.Set("保存设置失败：" + err.Error())
		return
	}
	s.config.Set(result.State.Config)
	s.autoStart.Set(result.State.AutoStart)
	if result.Warning != "" {
		s.status.Set("设置已在本次运行生效，但保存失败，请查看日志")
		return
	}
	s.status.Set("设置已保存并生效")
}

func (s *state) saveOffline(next config.Config) {
	if err := config.Save(&next); err != nil {
		s.status.Set("保存设置失败：" + err.Error())
		return
	}
	s.config.Set(next)
	s.status.Set("配置已保存到本地文件，但核心进程未连接，连接后生效")
}

// reportOperationError 区分连接中断与核心业务错误，前者清空连接以便下次重连。
func (s *state) reportOperationError(action string, err error) {
	if control.IsConnectionError(err) {
		s.backend = nil
		s.status.Set("与核心进程的连接已断开，请重试：" + err.Error())
		return
	}
	s.status.Set(action + "，请查看日志")
}

func (s *state) toggleAutoStart() {
	if !s.ensureBackend() {
		return
	}
	next := !s.autoStart.Get()
	s.status.Set("正在更新开机自启动设置…")
	b := s.backend
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := b.SetAutoStart(ctx, next)
		s.app.Post(func() {
			if err != nil {
				s.reportOperationError("更新开机自启动失败", err)
				return
			}
			s.autoStart.Set(st.AutoStart)
			if st.AutoStart {
				s.status.Set("已开启开机自动启动")
			} else {
				s.status.Set("已关闭开机自动启动")
			}
		})
	}()
}

func (s *state) rebuild() {
	if !s.ensureBackend() {
		return
	}
	s.status.Set("正在清理并重建…")
	b := s.backend
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := b.Rebuild(ctx)
		s.app.Post(func() {
			if err != nil {
				s.reportOperationError("清理并重建失败", err)
				return
			}
			s.status.Set("清理并重建完成")
		})
	}()
}

func (s *state) removeBrowserBridge() {
	if !s.ensureBackend() {
		return
	}
	s.status.Set("正在移除浏览器桥接注册…")
	b := s.backend
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := b.RemoveBridge(ctx)
		s.app.Post(func() {
			if err != nil {
				s.reportOperationError("移除浏览器桥接注册失败", err)
				return
			}
			s.status.Set("已移除浏览器桥接注册；请在 edge://extensions 或 chrome://extensions 中移除 VRTX Browser Tabs")
		})
	}()
}

func (s *state) reconnectBrowserBridge() {
	if !s.ensureBackend() {
		return
	}
	s.status.Set("正在注册浏览器桥接…")
	b := s.backend
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := b.RegisterBridge(ctx)
		s.app.Post(func() {
			if err != nil {
				s.reportOperationError("注册浏览器桥接失败", err)
				return
			}
			s.status.Set("已注册浏览器桥接；请在 Edge 的扩展页重新加载 VRTX Browser Tabs")
		})
	}()
}

// logCore 把界面中的关键动作交给核心写入统一日志；核心未连接时忽略。
func (s *state) logCore(level logbuf.Level, format string, args ...any) {
	if s.backend == nil {
		return
	}
	b := s.backend
	message := fmt.Sprintf(format, args...)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = b.Log(ctx, string(level), message)
	}()
}

// quitCoreForUpdate 在安装更新前请核心退出，释放可执行文件。
func (s *state) quitCoreForUpdate(timeout time.Duration) {
	b := s.backend
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = b.Quit(ctx)
}

// connectBackend 优先连接已运行的核心；没有核心时拉起一个再重试。
func connectBackend() (backend, error) {
	if c := probeCore(); c != nil {
		return c, nil
	}
	if err := launchCore(); err != nil {
		return nil, fmt.Errorf("启动核心进程：%w", err)
	}
	deadline := time.Now().Add(coreReadyTimeout)
	for time.Now().Before(deadline) {
		if c := probeCore(); c != nil {
			return c, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, errors.New("核心进程未在预期时间内就绪")
}

// probeCore 用一次 State 请求确认核心已就绪，并直接返回可复用的客户端。
func probeCore() backend {
	remote := control.NewRemote()
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	if _, err := remote.State(ctx); err != nil {
		return nil
	}
	return remote
}

func launchCore() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, launch.CoreArg)
	launch.HideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
