package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vrtx/internal/apppaths"
	"vrtx/internal/logbuf"
)

// logLevel 是日志级别，核心与设置界面的日志页据此为每条日志着色。
//
// 级别的语义边界（新增调用点时按此选择，不要随手挑一个）：
//   - trace：逐个文件的操作明细，例如复制了哪个快捷方式、生成了哪个书签
//   - debug：汇总与中间状态，例如一次重建新建了多少项、新建明细
//   - info：用户可感知的进展，例如正在提取、监控已启动、配置已变更
//   - warn：已降级处理的问题，程序继续正常运行
//   - error：操作失败但程序继续运行
//   - fatal：失败且程序必须退出
type logLevel = logbuf.Level

const (
	levelTrace = logbuf.LevelTrace
	levelDebug = logbuf.LevelDebug
	levelInfo  = logbuf.LevelInfo
	levelWarn  = logbuf.LevelWarn
	levelError = logbuf.LevelError
	levelFatal = logbuf.LevelFatal
)

// defaultLogLevel 是首次运行与回退时使用的级别。
const defaultLogLevel = levelInfo

// levelRanks 把级别映射为可比较的序号，用于阈值过滤。
var levelRanks = logbuf.Ranks

// parseLevel 解析配置里的级别字符串，返回规范化后的级别与是否合法。
func parseLevel(s string) (logLevel, bool) {
	return logbuf.ParseLevel(s)
}

const (
	// logFileName 是落盘日志的文件名，位于 %LOCALAPPDATA%\dev.eggroll.vrtx\Logs 下。
	// 不放临时目录：那个目录在程序退出后不保留日志，日志需要比进程活得久。
	logFileName = "vrtx.log"

	// maxLogFileBytes 是单份日志文件的大小上限，超过后轮转为 vrtx.log.1。
	maxLogFileBytes = 1 << 20

	// ringCapacity 是内存日志缓冲容量；日志页只显示最近这么多条。
	ringCapacity = 1000
)

var (
	// ring 是全局日志缓冲，设置界面的日志页通过控制接口读取它。
	ring = logbuf.New(ringCapacity)

	// logFilePath 为空表示文件日志不可用（目录不可写、无法定位用户数据目录等），
	// 此时程序只保留内存日志，其余功能不受影响。
	logFilePath string

	logFileSize int64
	logFileMu   sync.Mutex

	logThreshold atomic.Value
)

// stdLogWriter 把依赖库经标准库 log 打印的内容转进本程序的日志体系。
type stdLogWriter struct{}

func (stdLogWriter) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	if msg != "" {
		logError("[外部库] %s", msg)
	}
	return len(p), nil
}

// initLog 确定日志文件位置并准备落盘。必须在任何 logXxx 之前调用。
func initLog() {
	logThreshold.Store(defaultLogLevel)

	defer func() {
		log.SetOutput(stdLogWriter{})
		log.SetFlags(0)
	}()

	logDir, err := apppaths.LogDir()
	if err != nil || logDir == "" {
		return
	}
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return
	}

	logFilePath = filepath.Join(logDir, logFileName)
	if fi, statErr := os.Stat(logFilePath); statErr == nil {
		logFileSize = fi.Size()
	}
}

// setLogLevel 应用配置中的日志级别；非法值回退为默认级别。
func setLogLevel(s string) {
	lv, ok := parseLevel(s)
	if !ok {
		lv = defaultLogLevel
	}
	logThreshold.Store(lv)
}

// currentLogLevel 返回当前输出阈值，未初始化时按默认级别处理。
func currentLogLevel() logLevel {
	if v, ok := logThreshold.Load().(logLevel); ok {
		return v
	}
	return defaultLogLevel
}

// logAt 是所有日志函数的唯一出口：先按阈值过滤，再同时写入内存缓冲与文件。
func logAt(level logLevel, skip int, format string, v ...any) {
	if levelRanks[level] < levelRanks[currentLogLevel()] {
		return
	}

	msg := fmt.Sprintf(format, v...)
	now := time.Now()

	ring.Append(level, now, msg)
	writeLogFile(now, level, msg, skip)
}

// writeLogFile 把一条日志追加到文件。任何失败都静默放弃：
// 记录日志这件事本身不应该再产生错误，更不该让调用方处理。
func writeLogFile(t time.Time, level logLevel, msg string, skip int) {
	if logFilePath == "" {
		return
	}

	loc := "?"
	if pc, file, line, ok := runtime.Caller(skip); ok {
		name := "?"
		if fn := runtime.FuncForPC(pc); fn != nil {
			full := fn.Name()
			if idx := strings.LastIndex(full, "."); idx >= 0 {
				full = full[idx+1:]
			}
			name = full
		}
		loc = fmt.Sprintf("%s:%d %s", filepath.Base(file), line, name)
	}

	text := fmt.Sprintf("%s [%-5s] %s | %s\n",
		t.Format("2006-01-02 15:04:05.000"),
		strings.ToUpper(string(level)),
		loc,
		msg,
	)

	logFileMu.Lock()
	defer logFileMu.Unlock()

	if logFileSize >= maxLogFileBytes {
		// 轮转失败就继续往原文件追加：丢日志比文件超限严重得多。
		if err := os.Rename(logFilePath, logFilePath+".1"); err == nil {
			logFileSize = 0
		}
	}

	f, err := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	if n, err := f.WriteString(text); err == nil {
		logFileSize += int64(n)
	}
}

func logTrace(format string, v ...any) { logAt(levelTrace, 3, format, v...) }
func logDebug(format string, v ...any) { logAt(levelDebug, 3, format, v...) }
func logInfo(format string, v ...any)  { logAt(levelInfo, 3, format, v...) }
func logWarn(format string, v ...any)  { logAt(levelWarn, 3, format, v...) }
func logError(format string, v ...any) { logAt(levelError, 3, format, v...) }

// logFatal 记录致命错误并结束进程。logAt 是同步写文件，
// 所以这里返回时内容已经落到磁盘上，不存在“日志还没写完就退出”。
func logFatal(format string, v ...any) {
	logAt(levelFatal, 3, format, v...)
	os.Exit(1)
}

// recoverLog 捕获 panic 并把堆栈写进日志，供各 goroutine 用 defer 调用。
func recoverLog(scope string) {
	if r := recover(); r != nil {
		logError("goroutine [%s] 发生 panic: %v\n%s", scope, r, debug.Stack())
	}
}
