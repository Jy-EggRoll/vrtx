package main

import (
	"os"
	"sync"
)

// outputLock 串行化所有会写入搜索输出目录的操作：手动重建、类别切换触发的
// 重建、监控循环重建与退出清理，避免同时改写同一目录。
var outputLock sync.Mutex

func withOutputLock(fn func()) {
	outputLock.Lock()
	defer outputLock.Unlock()
	fn()
}

// finishCore 按固定顺序收尾：取消后台任务并等待其结束，再拉起新核心或清理
// 搜索输出，最后记录退出日志。把顺序抽成函数便于测试核对。
func finishCore(
	cancel func(),
	wait func(),
	restart bool,
	launchNext func(),
	clearOutput func() error,
	logInfo func(string, ...any),
	logWarn func(string, ...any),
) {
	cancel()
	logInfo("VRTX 开始退出，PID %d", os.Getpid())
	// 后台提取与监控可能仍在写输出目录，必须等它们返回后再清理。
	wait()
	if restart {
		if launchNext != nil {
			launchNext()
		}
	} else if err := clearOutput(); err != nil {
		logWarn("退出时清理搜索输出失败：%v", err)
	}
	logInfo("VRTX 已退出，PID %d", os.Getpid())
}
