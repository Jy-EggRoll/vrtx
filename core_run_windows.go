//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strconv"
	"sync"

	"golang.org/x/sys/windows"

	"vrtx/internal/appinfo"
	"vrtx/internal/apppaths"
	"vrtx/internal/config"
	"vrtx/internal/control"
	"vrtx/internal/coresvc"
	"vrtx/internal/launch"
	"vrtx/internal/logbuf"
	"vrtx/internal/tray"
)

// restartWaitEnv 记录触发重启的旧核心 PID，新核心在获取单实例锁前等待它退出。
const restartWaitEnv = "VRTX_RESTART_WAIT_PID"

// runCore 是 --core 显式模式：不初始化 nsgo 窗口与渲染资源，只运行配置、提取、
// 监控、控制接口和 Windows 原生托盘。
func runCore() {
	// 重启时先等旧核心退出，避免两个进程同时持有日志文件。
	waitForRestartParent()
	initLog()
	defer func() {
		if r := recover(); r != nil {
			logFatal("核心流程发生 panic: %v\n%s", r, debug.Stack())
		}
	}()

	release, already, err := acquireCoreInstance()
	if err != nil {
		logFatal("获取单实例锁失败：%v", err)
	}
	if already {
		logInfo("核心进程已在运行，打开设置界面")
		launchSettingsProcess(launch.Options{Page: launch.PageSettings})
		return
	}
	defer release()

	// 已经持有单实例锁，旧的发现文件一定不属于存活的核心进程。
	control.RemoveStaleInfo()
	defer control.RemoveInfoIfPID(os.Getpid())

	initConfig()
	setLogLevel(current().LogLevel)
	logInfo("VRTX v%s (build %s) 启动，PID %d，日志级别 %s",
		appinfo.ResolvedVersion(), appinfo.BuildTime, os.Getpid(), currentLogLevel())

	outputDir := getOutputDir()
	if err := clearSearchOutput(outputDir); err != nil {
		logWarn("启动时清理搜索输出失败：%v", err)
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		logFatal("无法创建输出目录：%v", err)
	}
	logDebug("VRTX 输出目录：%s", outputDir)

	if err := registerBrowserBridge(); err != nil {
		logWarn("%v", err)
	} else {
		logInfo("浏览器原生消息宿主已注册")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc := coresvc.New(coresvc.Deps{
		Config:    *current(),
		AutoStart: detectAutoStart() == autostartOn,
		Ring:      ring,
		ApplyConfig: func(next config.Config) error {
			return updateConfig(&next)
		},
		SetAutoStart:   setAutoStart,
		Rebuild:        cleanAndRebuild,
		RegisterBridge: registerBrowserBridge,
		RemoveBridge:   prepareBrowserBridgeRemoval,
		Log: func(level logbuf.Level, format string, args ...any) {
			logAt(level, 3, format, args...)
		},
	})

	srv, err := control.NewServer(svc)
	if err != nil {
		logFatal("启动控制接口失败：%v", err)
	}
	srv.Start()
	defer srv.Shutdown()
	if err := control.WriteInfo(srv.Info(os.Getpid())); err != nil {
		logFatal("写入核心发现文件失败：%v", err)
	}

	tr, err := tray.Start(tray.Actions{
		OpenSettings: func() { launchSettingsProcess(launch.Options{Page: launch.PageSettings}) },
		OpenLogs:     func() { launchSettingsProcess(launch.Options{Page: launch.PageLogs}) },
		CheckUpdates: func() {
			launchSettingsProcess(launch.Options{Page: launch.PageSettings, CheckUpdates: true})
		},
		AutoStart: func() bool { return svc.State().AutoStart },
		SetAutoStart: func(on bool) error {
			_, err := svc.SetAutoStart(on)
			return err
		},
		Restart: svc.RequestRestart,
		Quit:    svc.RequestQuit,
	})
	if err != nil {
		logWarn("创建托盘图标失败：%v", err)
	} else {
		defer tr.Stop()
	}

	var background sync.WaitGroup
	background.Add(1)
	go func() {
		defer background.Done()
		defer recoverLog("后台监控")
		repairAutoStartTask()
		withOutputLock(func() { runFullExtract(outputDir) })
		logDebug("首次提取完成，进入监控模式（输出目录：%s）", outputDir)

		if current().AHK {
			if err := launchAHK(); err != nil {
				logWarn("未启动 AutoHotkey：%v", err)
			} else {
				logDebug("已拉起 AutoHotkey 脚本")
			}
		}
		startWatch(ctx)
	}()

	restart := false
	select {
	case <-svc.QuitChan():
	case <-svc.RestartChan():
		restart = true
	}

	// 先关闭控制接口，避免退出清理期间又收到新的重建请求。
	srv.Shutdown()
	// 重启不清理输出，新核心启动后会自行清空并重建，因此不等待后台提取：
	// 提取耗时可能超过新核心等待旧进程退出的窗口，导致新核心抢不到单实例锁。
	wait := background.Wait
	if restart {
		wait = func() {}
	}
	finishCore(
		cancel,
		wait,
		restart,
		launchNewCoreProcess,
		func() error {
			var err error
			withOutputLock(func() { err = clearSearchOutput(outputDir) })
			return err
		},
		logInfo,
		logWarn,
	)
}

// acquireCoreInstance 用当前会话的命名互斥量保证只运行一个核心进程。
func acquireCoreInstance() (release func(), already bool, err error) {
	name, err := windows.UTF16PtrFromString(apppaths.CoreMutexName)
	if err != nil {
		return nil, false, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("创建单实例互斥量：%w", err)
	}
	return func() { _ = windows.CloseHandle(handle) }, false, nil
}

// waitForRestartParent 等待触发重启的旧核心退出（最多 10 秒），避免新进程抢不到单实例锁。
func waitForRestartParent() {
	raw := os.Getenv(restartWaitEnv)
	_ = os.Unsetenv(restartWaitEnv)
	pid, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(handle)
	_, _ = windows.WaitForSingleObject(handle, 10_000)
}

// launchSettingsProcess 启动同一可执行文件的设置界面进程；已运行的界面进程
// 会通过 nsgo 单实例交接收到新的页面参数。
func launchSettingsProcess(opts launch.Options) {
	if err := startSelfProcess(opts.Args(), nil); err != nil {
		logWarn("启动设置界面失败：%v", err)
	}
}

// launchNewCoreProcess 在重启时拉起新的核心进程；新进程会先等待当前进程退出。
func launchNewCoreProcess() {
	waitPID := restartWaitEnv + "=" + strconv.Itoa(os.Getpid())
	if err := startSelfProcess([]string{launch.CoreArg}, []string{waitPID}); err != nil {
		logWarn("重启核心进程失败：%v", err)
	}
}

// startSelfProcess 拉起当前可执行文件的子进程并释放句柄，不等待其退出。
func startSelfProcess(args, extraEnv []string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位程序路径失败：%w", err)
	}
	cmd := exec.Command(exe, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	launch.HideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := cmd.Process.Release(); err != nil {
		return fmt.Errorf("释放子进程失败：%w", err)
	}
	return nil
}
