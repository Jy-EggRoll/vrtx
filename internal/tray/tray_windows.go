//go:build windows

// Package tray 提供核心进程自带的 Windows 原生托盘图标，不依赖 nsgo。
package tray

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Actions 是托盘菜单与图标点击触发的操作。
type Actions struct {
	OpenSettings func()
	OpenLogs     func()
	CheckUpdates func()
	AutoStart    func() bool
	SetAutoStart func(bool) error
	Restart      func()
	Quit         func()
}

// Tray 是一个已显示的托盘图标及其隐藏消息窗口。
type Tray struct {
	actions  Actions
	ready    chan error
	done     chan struct{}
	hwnd     uintptr
	stopMu   sync.Mutex
	stopOnce sync.Once
}

const (
	wmClose    = 0x0010
	wmAppQuit  = 0x8002 // WM_APP + 2
	wmTrayIcon = 0x8001 // WM_APP + 1

	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmContext   = 0x007B

	trayIconID = 1

	nimAdd    = 0x00000000
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	idiApplication = 32512

	imageIcon      = 1
	loadIconShared = 0x8000
	smCxSmallIcon  = 49
	smCySmallIcon  = 50

	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmReturnCmd   = 0x0100
	tpmRightButton = 0x0002

	menuOpenSettings = 1
	menuOpenLogs     = 2
	menuCheckUpdates = 3
	menuAutoStart    = 4
	menuRestart      = 5
	menuQuit         = 6
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procUnregisterClassW      = user32.NewProc("UnregisterClassW")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procGetMessageW           = user32.NewProc("GetMessageW")
	procTranslateMessage      = user32.NewProc("TranslateMessage")
	procDispatchMessageW      = user32.NewProc("DispatchMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procPostMessageW          = user32.NewProc("PostMessageW")
	procLoadIconW             = user32.NewProc("LoadIconW")
	procLoadImageW            = user32.NewProc("LoadImageW")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procGetCursorPos          = user32.NewProc("GetCursorPos")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	procAppendMenuW           = user32.NewProc("AppendMenuW")
	procTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	procDestroyMenu           = user32.NewProc("DestroyMenu")
	procRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	procShellNotifyIconW      = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")

	wndProcCallback = syscall.NewCallback(wndProc)

	activeMu sync.Mutex
	active   *Tray
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             windows.Handle
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            windows.Handle
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     windows.Handle
}

type point struct {
	x int32
	y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

// Start 在独立线程创建隐藏消息窗口和托盘图标，返回后图标已添加。
func Start(actions Actions) (*Tray, error) {
	t := &Tray{
		actions: actions,
		ready:   make(chan error, 1),
		done:    make(chan struct{}),
	}
	go t.run()
	if err := <-t.ready; err != nil {
		return nil, err
	}
	return t, nil
}

// Stop 移除托盘图标并退出消息循环，重复调用无副作用。
func (t *Tray) Stop() {
	if t == nil {
		return
	}
	t.stopOnce.Do(func() {
		t.stopMu.Lock()
		hwnd := t.hwnd
		t.stopMu.Unlock()
		if hwnd != 0 {
			procPostMessageW.Call(hwnd, wmAppQuit, 0, 0)
		}
		<-t.done
	})
}

func (t *Tray) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)

	activeMu.Lock()
	active = t
	activeMu.Unlock()
	defer func() {
		activeMu.Lock()
		active = nil
		activeMu.Unlock()
	}()

	className, err := windows.UTF16PtrFromString(fmt.Sprintf("VRTX.TrayWindow.%d", os.Getpid()))
	if err != nil {
		t.ready <- err
		return
	}
	title, _ := windows.UTF16PtrFromString("VRTX")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	icon := loadAppIcon()

	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   wndProcCallback,
		hInstance:     windows.Handle(hInst),
		hIcon:         windows.Handle(icon),
		lpszClassName: className,
	}
	if atom, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		t.ready <- fmt.Errorf("注册托盘窗口类：%w", callErr(e))
		return
	}

	hwnd, _, e := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(className)), hInst)
		t.ready <- fmt.Errorf("创建托盘窗口：%w", callErr(e))
		return
	}
	t.stopMu.Lock()
	t.hwnd = hwnd
	t.stopMu.Unlock()

	if err := t.addIcon(); err != nil {
		procDestroyWindow.Call(hwnd)
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(className)), hInst)
		t.ready <- err
		return
	}
	t.ready <- nil

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// loadAppIcon 读取可执行文件的主图标，失败时退回系统默认图标。
func loadAppIcon() uintptr {
	module, _, _ := procGetModuleHandleW.Call(0)
	width, _, _ := procGetSystemMetrics.Call(smCxSmallIcon)
	height, _, _ := procGetSystemMetrics.Call(smCySmallIcon)
	if icon, _, _ := procLoadImageW.Call(module, idiApplication, imageIcon, width, height, loadIconShared); icon != 0 {
		return icon
	}
	icon, _, _ := procLoadIconW.Call(0, idiApplication)
	return icon
}

func (t *Tray) addIcon() error {
	icon := loadAppIcon()
	var data notifyIconData
	data.cbSize = uint32(unsafe.Sizeof(data))
	data.hWnd = windows.Handle(t.hwnd)
	data.uID = trayIconID
	data.uFlags = nifMessage | nifIcon | nifTip
	data.uCallbackMessage = wmTrayIcon
	data.hIcon = windows.Handle(icon)
	tip, _ := windows.UTF16FromString("VRTX 运行中")
	copy(data.szTip[:len(data.szTip)-1], tip)
	if r, _, e := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&data))); r == 0 {
		return fmt.Errorf("添加托盘图标：%w", callErr(e))
	}
	return nil
}

func (t *Tray) removeIcon() {
	var data notifyIconData
	data.cbSize = uint32(unsafe.Sizeof(data))
	data.hWnd = windows.Handle(t.hwnd)
	data.uID = trayIconID
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
}

func wndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	activeMu.Lock()
	t := active
	activeMu.Unlock()

	if message == wmTrayIcon && t != nil {
		switch uint32(lParam) & 0xFFFF {
		case wmLButtonUp:
			if t.actions.OpenSettings != nil {
				t.actions.OpenSettings()
			}
		case wmRButtonUp, wmContext:
			t.showMenu(hwnd)
		}
		return 0
	}
	if message == wmClose {
		// 安装器与系统会话结束会关闭进程窗口；交给退出动作走正常清理流程。
		if t != nil && t.actions.Quit != nil {
			t.actions.Quit()
		}
		return 0
	}
	if message == wmAppQuit {
		if t != nil {
			t.removeIcon()
		}
		procDestroyWindow.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}
	if t != nil && message == taskbarCreatedMessage() {
		// Explorer 重启后任务栏图标会消失，需要重新添加。
		_ = t.addIcon()
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

var (
	taskbarCreatedOnce sync.Once
	taskbarCreatedMsg  uint32
)

func taskbarCreatedMessage() uint32 {
	taskbarCreatedOnce.Do(func() {
		name, _ := windows.UTF16PtrFromString("TaskbarCreated")
		r, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(name)))
		taskbarCreatedMsg = uint32(r)
	})
	return taskbarCreatedMsg
}

func (t *Tray) showMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	appendItem := func(flags uintptr, id uintptr, label string) {
		text, _ := windows.UTF16PtrFromString(label)
		procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(text)))
	}
	appendItem(0, menuOpenSettings, "打开设置")
	appendItem(0, menuOpenLogs, "查看日志")
	appendItem(0, menuCheckUpdates, "检查更新…")
	appendItem(mfSeparator, 0, "")

	checked := t.actions.AutoStart != nil && t.actions.AutoStart()
	autoStartFlags := uintptr(0)
	if checked {
		autoStartFlags = mfChecked
	}
	appendItem(autoStartFlags, menuAutoStart, "开机自动启动")
	appendItem(mfSeparator, 0, "")
	appendItem(0, menuRestart, "重启")
	appendItem(0, menuQuit, "退出")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		menu, tpmReturnCmd|tpmRightButton,
		uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0,
	)
	procPostMessageW.Call(hwnd, 0, 0, 0)

	switch uint32(cmd) {
	case menuOpenSettings:
		if t.actions.OpenSettings != nil {
			t.actions.OpenSettings()
		}
	case menuOpenLogs:
		if t.actions.OpenLogs != nil {
			t.actions.OpenLogs()
		}
	case menuCheckUpdates:
		if t.actions.CheckUpdates != nil {
			t.actions.CheckUpdates()
		}
	case menuAutoStart:
		if t.actions.SetAutoStart != nil {
			next := !checked
			// 写入任务计划可能耗时，放到后台避免卡住托盘消息循环。
			go func() { _ = t.actions.SetAutoStart(next) }()
		}
	case menuRestart:
		if t.actions.Restart != nil {
			t.actions.Restart()
		}
	case menuQuit:
		if t.actions.Quit != nil {
			t.actions.Quit()
		}
	}
}

func callErr(e error) error {
	if errno, ok := e.(windows.Errno); ok && errno != 0 {
		return errno
	}
	return errors.New("Windows 调用失败且未返回错误码")
}
