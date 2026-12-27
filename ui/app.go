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

	connectTimeout = 3 * time.Second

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
	if cfgErr != nil {
		s.status.Set("配置读取失败，已使用默认值：" + cfgErr.Error())
	}

	if b, err := connect(); err != nil {
		s.status.Set("未连接核心进程，配置修改仍会保存到配置文件，但不能立即生效：" + err.Error())
	} else {
		s.backend = b
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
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
		s.watchCoreLiveness()
	}
}

// watchCoreLiveness 在核心退出后关闭设置界面；托盘“退出”会结束整个 VRTX，
// 而“重启”期间新核心会重新写入发现文件，连接成功后检查计数归零。
func (s *state) watchCoreLiveness() {
	s.app.AfterFunc(coreLivenessInterval, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := s.backend.State(ctx)
		cancel()
		if err == nil {
			s.coreMisses = 0
		} else {
			s.coreMisses++
			if s.coreMisses >= coreLivenessMisses {
				s.status.Set("核心进程已退出，正在关闭设置界面")
				s.app.Quit()
				return
			}
		}
		s.watchCoreLiveness()
	})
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

	initialLaunch      launch.Options
	initialPayloadSeen bool

	page   *core.Signal[string]
	logs   *core.Signal[[]logbuf.Entry]
	status *core.Signal[string]

	autoStart *core.Signal[bool]
	config    *core.Signal[config.Config]

	logActive  atomic.Bool
	logLastSeq uint64

	cleanupOpen  *core.Signal[bool]
	extensionDir string

	updateFinding  *core.Signal[bool]
	updateNotice   *core.Signal[string]
	installPending atomic.Bool

	coreMisses   int
	disconnected bool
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

func (s *state) saveConfig() {
	next := s.config.Get()
	next.Sanitize()
	if s.backend == nil {
		s.saveOffline(next)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := s.backend.ApplyConfig(ctx, next)
	if err != nil {
		// 连接失败时与离线状态一样写入本地配置文件，核心下次启动会读取它。
		s.saveOffline(next)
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
	s.status.Set("配置已保存，但核心进程未连接，重启核心后生效")
}

func (s *state) toggleAutoStart() {
	if s.backend == nil {
		s.status.Set("未连接核心进程，无法更新开机自启动")
		return
	}
	next := !s.autoStart.Get()
	s.status.Set("正在更新开机自启动设置…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := s.backend.SetAutoStart(ctx, next)
		s.app.Post(func() {
			if err != nil {
				s.status.Set("更新开机自启动失败，请查看日志")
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
	if s.backend == nil {
		s.status.Set("未连接核心进程，无法清理并重建")
		return
	}
	s.status.Set("正在清理并重建…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := s.backend.Rebuild(ctx)
		s.app.Post(func() {
			if err != nil {
				s.status.Set("清理并重建失败，请查看日志")
				return
			}
			s.status.Set("清理并重建完成")
		})
	}()
}

func (s *state) removeBrowserBridge() {
	if s.backend == nil {
		s.status.Set("未连接核心进程，无法移除浏览器桥接注册")
		return
	}
	s.status.Set("正在移除浏览器桥接注册…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := s.backend.RemoveBridge(ctx)
		s.app.Post(func() {
			if err != nil {
				s.status.Set("移除浏览器桥接注册失败，请查看日志")
				return
			}
			s.status.Set("已移除浏览器桥接注册；请在 edge://extensions 或 chrome://extensions 中移除 VRTX Browser Tabs")
		})
	}()
}

func (s *state) reconnectBrowserBridge() {
	if s.backend == nil {
		s.status.Set("未连接核心进程，无法注册浏览器桥接")
		return
	}
	s.status.Set("正在注册浏览器桥接…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := s.backend.RegisterBridge(ctx)
		s.app.Post(func() {
			if err != nil {
				s.status.Set("注册浏览器桥接失败，请查看日志")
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
	message := fmt.Sprintf(format, args...)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.backend.Log(ctx, string(level), message)
	}()
}

// quitCoreForUpdate 在安装更新前请核心退出，释放可执行文件。
func (s *state) quitCoreForUpdate(timeout time.Duration) {
	if s.backend == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = s.backend.Quit(ctx)
}

// connectBackend 优先连接已运行的核心；没有核心时拉起一个再重试。
func connectBackend() (backend, error) {
	if c := probeCore(); c != nil {
		return c, nil
	}
	if err := launchCore(); err != nil {
		return nil, fmt.Errorf("启动核心进程：%w", err)
	}
	deadline := time.Now().Add(connectTimeout)
	for time.Now().Before(deadline) {
		if c := probeCore(); c != nil {
			return c, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil, errors.New("核心进程未在预期时间内就绪")
}

func probeCore() backend {
	remote := control.NewRemote()
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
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
	cmd := exec.Command(exe, "--core")
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
