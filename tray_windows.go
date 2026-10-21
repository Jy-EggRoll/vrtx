//go:build windows

package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/lutischan-ferenc/systray"
	"golang.org/x/sys/windows"
)

//go:embed assets/icon.ico
var iconData []byte

// user32 是 user32.dll 的延迟加载句柄。声明在包级是因为 DPI 声明与失败提示
// 都要用它，各自 NewLazySystemDLL 一次会得到两个互不相干的句柄。
var user32 = windows.NewLazySystemDLL("user32.dll")

// setDPIAware 让进程声明 DPI 感知，避免系统拉伸托盘菜单导致文字模糊。
// 必须在创建任何窗口（含托盘菜单）之前调用；优先使用 Per-Monitor V2，
// 旧系统回退到 SetProcessDPIAware（系统级 DPI 感知）。
func setDPIAware() {
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4；64 位下即 0xFFFF…FC（用 ^uintptr(3) 表示，避免负常量大转 uintptr 溢出）
		p.Call(^uintptr(3))
		return
	}
	if p := user32.NewProc("SetProcessDPIAware"); p.Find() == nil {
		p.Call()
	}
}

// singleInstanceName 是跨实例互斥体名称，避免双击 exe 多次产生多个托盘图标
const singleInstanceName = `Global\VRTX-SingleInstance`

// singleInstanceHandle 保存互斥体句柄，供重启时手动释放
var singleInstanceHandle uintptr

// restarting 标记本次退出属于“重启”而不是“退出”。重启时输出目录必须原样
// 留给新实例：新实例会在同一目录里重新创建内容，父进程这时再清理一遍，
// 删掉的正是新实例刚写好的条目。而监控循环只在源目录发生变化时才重建，
// 不会因为输出目录被清空而自行恢复，用户看到的是跳转列表变空且长期不恢复。
var restarting atomic.Bool

// acquireSingleInstance 尝试创建命名互斥体，若已存在说明已有实例在运行，返回 false
func acquireSingleInstance() bool {
	h, err := windows.CreateMutex(nil, true, windows.StringToUTF16Ptr(singleInstanceName))
	if err == nil {
		singleInstanceHandle = uintptr(h)
		return true
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		return false
	}
	// 其他错误（如权限不足）也视为无法获取单实例
	return false
}

// releaseSingleInstance 手动释放互斥体，使新实例可以获取所有权
func releaseSingleInstance() {
	if singleInstanceHandle != 0 {
		windows.CloseHandle(windows.Handle(singleInstanceHandle))
		singleInstanceHandle = 0
	}
}

// handOff 把运行权交给新实例。必须先释放互斥体再启动新进程：新实例一进来就会
// 尝试获取同一个互斥体，只要它发现互斥体已存在，就会把自己当成重复启动直接
// 退出，重启就退化成“只是关掉了”。
// 返回 false 表示新进程没有起来：拿不到自身路径时互斥体没有被释放；启动失败时
// 本进程已重新占住互斥体，两种情况都可以继续运行。
func handOff() bool {
	exe, err := os.Executable()
	if err != nil {
		logWarn("无法获取可执行文件路径：%v", err)
		return false
	}
	releaseSingleInstance()

	// 释放互斥体到新实例取得它之间有极短的窗口：此时用户双击 exe 或由启动项
	// 再次拉起，就能成功占住互斥体并常驻，出现两个托盘图标。这个窗口要靠跨进程
	// 交接才能彻底消除，为此引入一套握手协议并不划算，这里接受它足够短。
	// 下面只在 Start 返回错误时恢复守卫：新实例若启动成功却随即自己退出，
	// 本进程无从得知，用户需要再启动一次。
	cmd := exec.Command(exe)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		logWarn("无法启动新实例：%v", err)
		// 启动失败就重新占住互斥体，否则本进程会处于“没人守门”的状态，
		// 之后用户再双击 exe 就能起出第二个实例
		if !acquireSingleInstance() {
			logError("重新获取单实例互斥体失败，重启后可能出现双实例")
		}
		return false
	}
	// 交接成功才标记本次退出属于重启：输出目录要留给新实例，退出流程不清理它。
	// 放在启动成功之后，是因为启动失败时本进程会继续运行，提前置位会让之后的
	// 正常退出也跳过清理。
	restarting.Store(true)
	return true
}

// restart 退出当前进程并启动新实例，实现托盘菜单的重启功能
func restart() {
	if handOff() {
		systray.Quit()
	}
}

// trayReady 标记 onReady 是否已经执行过。库在初始化失败时既不通知调用方也不
// 重试，只能靠 onReady 迟迟不来反推。
var trayReady atomic.Bool

// trayInitTimeout 是判定托盘初始化失败的时间。库在失败后消息循环继续空转，
// 没有任何事件可等，只能用时间衡量。
const trayInitTimeout = 10 * time.Second

// MessageBoxW 的按钮与图标参数，以及用户选择对应的返回值。
// 取值见 https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-messageboxw
// 与 winuser.h 中的 MB_*、ID* 定义。
const (
	mbRetryCancel   = 0x00000005 // MB_RETRYCANCEL：按钮为重试与取消
	mbIconError     = 0x00000010 // MB_ICONERROR：显示错误图标
	mbSetForeground = 0x00010000 // MB_SETFOREGROUND：把消息框提到前台，否则可能被其他窗口盖住
	idRetry         = 4          // 用户点了重试
	idCancel        = 2          // 用户点了取消，按 ESC 也归到这里
)

// messageBox 是 MessageBoxW 的入口。它是独立的包级变量而不是每次调用重新解析，
// 与其他 NewProc 用法保持一致。
var messageBox = user32.NewProc("MessageBoxW")

// watchTrayInit 在托盘初始化迟迟没有完成时询问用户怎么办。
// 库失败后消息循环继续空转，进程既不退出也没有入口，只能由这里把决定权交回
// 用户：重试就换一个进程重来，取消就退出，不再留下没有图标的空壳。
func watchTrayInit() {
	defer recoverLog("托盘初始化检测")

	time.Sleep(trayInitTimeout)
	if trayReady.Load() {
		return
	}
	retry := askTrayRetry()
	// 消息框会一直停在屏幕上等用户点击，这段时间里初始化可能已经完成。
	// 不重新确认就按用户的选择去退出或重启，会把一个已经正常的实例杀掉。
	if trayReady.Load() {
		logInfo("等待用户选择期间托盘初始化已经完成，继续运行")
		return
	}
	if !retry {
		logError("托盘初始化失败，已按用户选择退出")
		os.Exit(1)
	}
	logInfo("用户选择重试托盘初始化，重启自身")
	if !handOff() {
		logError("托盘初始化失败，且无法重启自身")
		os.Exit(1)
	}
	systray.Quit()
	// 初始化失败时窗口可能从没建出来，Quit 投递的 WM_CLOSE 没有接收窗口，
	// 这条保底保证进程一定会让位给新实例。
	time.AfterFunc(3*time.Second, func() { os.Exit(1) })
}

// askTrayRetry 用系统消息框把失败原因告诉用户，并询问是重试还是退出。
// 返回 true 表示用户选择重试。
//
// 用 MB_RETRYCANCEL 而不是自己画对话框：系统消息框在 windowsgui 进程里同样
// 可用，且不需要任何窗口句柄（此时托盘窗口可能根本没建起来，hwnd 传 0）。
// 返回值见 MessageBoxW 文档里的 IDRETRY(4) 与 IDCANCEL(2)；按 ESC 也算取消。
func askTrayRetry() bool {
	// 文件日志不可用时 logFilePath 为空，此时不能把一个空路径写进提示
	logPath := logFilePath
	if logPath == "" {
		logPath = "本次未能写入日志文件"
	}
	text := fmt.Sprintf("VRTX 的托盘图标没能建立，因此托盘菜单和后台功能都没有启动。\n\n"+
		"常见原因是登录后系统资源紧张的那几秒里菜单创建失败，稍等一会儿重试通常就能成功。\n\n"+
		"重试：重新启动 VRTX\n"+
		"取消：退出 VRTX\n\n"+
		"日志文件：%s", logPath)

	r, _, err := messageBox.Call(0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("VRTX 托盘启动失败"))),
		mbRetryCancel|mbIconError|mbSetForeground)
	switch uint32(r) {
	case idRetry:
		return true
	case idCancel:
		return false
	default:
		// 0 表示消息框自身失败（例如会话已断开），其余值目前不会出现。
		// 两种都按取消处理：没有用户明确的“重试”，就不该再起一个进程。
		logWarn("系统消息框未返回有效选择：%v", err)
		return false
	}
}

// runTray 进入系统托盘模式：显示图标与菜单，后台运行提取+监控，直到用户退出。
// 行为配置全部来自全局配置快照（vrtx.json / 网页设置面板），不再经参数传入。
func runTray(ctx context.Context, cancel context.CancelFunc) {
	// 库初始化失败时不会返回错误，只能靠 onReady 迟迟不来反推。检测必须在
	// systray.Run 之前启动，否则控制流会一直阻塞在 Run 里，没有机会判定
	go watchTrayInit()

	systray.Run(func() {
		// 必须放在最前面：紧接着的菜单构造里会同步执行 schtasks 查询，
		// 慢的时候要好几秒，检测不能把它误判成初始化失败
		trayReady.Store(true)

		systray.SetIcon(iconData)
		systray.SetTitle("VRTX")
		systray.SetTooltip("VRTX 运行中")

		mConsole := systray.AddMenuItem("打开控制台", "在浏览器中查看实时日志")
		mSettings := systray.AddMenuItem("打开设置", "在浏览器中调整运行行为")
		mAuto := systray.AddMenuItemCheckbox("开机自动启动", "在系统启动时自动运行 VRTX", detectAutoStart() == autostartOn)
		mRestart := systray.AddMenuItem("重启", "退出并重新启动 VRTX")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("退出", "退出 VRTX")

		// 单击托盘图标即打开网页控制台（按用户习惯：单击开控制台）
		systray.SetOnClick(func(menu systray.IMenu) { openConsole("") })

		// 菜单点击事件：控制台 / 设置 / 自启开关 / 重启 / 退出
		mConsole.Click(func() { openConsole("") })
		mSettings.Click(func() { openConsole("#settings") })
		mAuto.Click(func() { toggleAutoStart(mAuto) })
		mRestart.Click(func() { restart() })
		mQuit.Click(func() { systray.Quit() })

		// 后台执行首次提取并进入监控循环，避免阻塞托盘消息循环；
		// 提取范围与监控行为均实时读取配置快照
		go func() {
			// 提取与监控都在这个 goroutine 里。panic 不会跨 goroutine 传播，
			// 缺了这道保护就会直接带走整个进程：托盘图标消失，日志里也没有任何记录
			defer recoverLog("后台监控")

			// 自启动任务若仍指向旧路径（升级或更换安装位置之后），在这里修正
			repairAutoStartTask()

			runFullExtract(getOutputDir())
			logDebug("首次提取完成，进入监控模式（输出目录：%s）", getOutputDir())

			if current().AHK {
				if err := launchAHK(); err != nil {
					logDebug("未启动 AutoHotkey：%v", err)
				} else {
					logDebug("已拉起 AutoHotkey 脚本（管理员权限，随本程序退出自动结束）")
				}
			}

			startWatch(ctx)
		}()
	}, func() {
		// 退出流程里同样可能 panic，而且此刻正在做清理，更需要留下痕迹
		defer recoverLog("退出流程")

		// 退出标记：与启动标记配对。它必须写在任何清理动作之前，
		// 否则清理一旦出错提前返回，日志里就只剩启动、没有退出，
		// 事后会被误判成“进程被外部终止”。
		logInfo("VRTX 开始退出，PID %d", os.Getpid())

		// 退出时停止监控并关闭网页控制台服务
		cancel()
		if logServer != nil {
			// 立即关闭所有连接（含 SSE 长连接），不等待浏览器断开，否则 Shutdown 会阻塞到网页关闭才返回
			_ = logServer.Close()
		}
		// 退出时清理输出目录，不留任何痕迹；重启时跳过，目录要留给新实例
		if !restarting.Load() {
			if err := os.RemoveAll(getOutputDir()); err != nil {
				logWarn("退出时清理输出目录失败：%v", err)
			}
		}
	})
}
