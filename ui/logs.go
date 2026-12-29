package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"vrtx/internal/logbuf"
)

type logLevel = logbuf.Level

const (
	levelTrace = logbuf.LevelTrace
	levelDebug = logbuf.LevelDebug
	levelInfo  = logbuf.LevelInfo
	levelWarn  = logbuf.LevelWarn
	levelError = logbuf.LevelError
	levelFatal = logbuf.LevelFatal
)

const (
	logPollInterval = 400 * time.Millisecond
	logListLimit    = 1000
)

// syncLogActivity 只在日志页实际可见时拉取更新；重新显示时先同步完整快照，
// 避免隐藏或停留在设置页期间产生的日志丢失。
func (s *state) syncLogActivity(app *core.Scope) {
	active := s.page.Get() == pageLogs
	if active {
		if window := desktop.MainWindow(app); window != nil {
			active = window.Visible()
		} else {
			active = false
		}
	}
	if s.logActive.Swap(active) == active {
		return
	}
	if active {
		s.reloadLogs()
		if s.backend != nil {
			s.scheduleLogPoll()
		}
	}
}

// scheduleLogPoll 安排下一次增量拉取；离开日志页或窗口不可见后不再续订。
func (s *state) scheduleLogPoll() {
	s.app.AfterFunc(logPollInterval, func() {
		if !s.logActive.Load() || s.backend == nil {
			return
		}
		s.pollLogs()
		if s.logActive.Load() {
			s.scheduleLogPoll()
		}
	})
}

// reloadLogs 拉取核心日志的完整快照并替换界面列表。
func (s *state) reloadLogs() {
	if s.backend == nil {
		s.logs.Set(nil)
		s.logLastSeq = 0
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	batch, err := s.backend.Logs(ctx, 0)
	if err != nil {
		s.markDisconnected(err)
		return
	}
	s.disconnected = false
	s.logs.Set(newestFirst(batch.Entries))
	s.logLastSeq = batch.LastSeq
}

// pollLogs 只拉取上次序号之后的日志；核心缓冲已丢弃跨度内的旧条目时用快照替换。
func (s *state) pollLogs() {
	if s.backend == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	batch, err := s.backend.Logs(ctx, s.logLastSeq)
	if err != nil {
		s.markDisconnected(err)
		return
	}
	s.disconnected = false
	if batch.Reset {
		s.logs.Set(newestFirst(batch.Entries))
	} else if len(batch.Entries) > 0 {
		s.logs.Set(appendLogEntries(s.logs.Get(), batch.Entries, logListLimit))
	}
	s.logLastSeq = batch.LastSeq
}

func (s *state) markDisconnected(err error) {
	if s.disconnected {
		return
	}
	s.disconnected = true
	s.status.Set("与核心进程的连接已断开：" + err.Error())
}

// newestFirst 把按时间升序的日志反转为最新在上的显示顺序。
func newestFirst(entries []logbuf.Entry) []logbuf.Entry {
	out := make([]logbuf.Entry, len(entries))
	for i, e := range entries {
		out[len(entries)-1-i] = e
	}
	return out
}

// appendLogEntries 把较早到较新的增量插到列表顶部；等于或旧于现有最新条目的
// 日志直接忽略，结果最多保留 limit 条。
func appendLogEntries(current, added []logbuf.Entry, limit int) []logbuf.Entry {
	if len(added) == 0 {
		return current
	}
	var cutoff uint64
	if len(current) > 0 {
		cutoff = current[0].Seq
	}
	fresh := make([]logbuf.Entry, 0, len(added))
	for _, a := range slices.Backward(added) {
		if a.Seq > cutoff {
			fresh = append(fresh, a)
		}
	}
	if len(fresh) == 0 {
		return current
	}
	next := make([]logbuf.Entry, 0, min(limit, len(fresh)+len(current)))
	next = append(next, fresh...)
	if remaining := limit - len(next); remaining > 0 {
		next = append(next, current[:min(len(current), remaining)]...)
	}
	return next
}

func formatLogEntries(entries []logbuf.Entry) string {
	lines := make([]string, 0, len(entries))
	for _, entry := range entries {
		lines = append(lines, fmt.Sprintf("%s  %s  %s",
			strings.ToUpper(string(entry.Level)), entry.Time.Format("2006-01-02 15:04:05"), entry.Msg))
	}
	return strings.Join(lines, "\r\n")
}
