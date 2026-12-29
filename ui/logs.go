package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"vrtx/internal/control"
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
	logPollInterval   = 400 * time.Millisecond
	logRequestTimeout = 2 * time.Second
	logListLimit      = 1000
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
		return
	}
	// 离开日志页后忽略仍在途中的响应，并让下次进入重新拉取快照。
	s.logGeneration++
}

// scheduleLogPoll 安排下一次增量拉取；离开日志页或窗口不可见后不再续订。
func (s *state) scheduleLogPoll() {
	if s.logPollPending {
		return
	}
	s.logPollPending = true
	s.app.AfterFunc(logPollInterval, func() {
		s.logPollPending = false
		if !s.logActive.Load() || s.backend == nil {
			return
		}
		s.pollLogs()
	})
}

// reloadLogs 拉取核心日志的完整快照并替换界面列表。
func (s *state) reloadLogs() {
	if s.backend == nil {
		s.logGeneration++
		s.logs.Set(nil)
		s.logLastSeq = 0
		s.logEpoch = ""
		return
	}
	s.fetchLogs(0, true, func() {
		if s.logActive.Load() {
			s.scheduleLogPoll()
		}
	})
}

// pollLogs 只拉取上次序号之后的日志；核心缓冲已丢弃旧条目或更换实例时重置。
func (s *state) pollLogs() {
	s.fetchLogs(s.logLastSeq, false, func() {
		if s.logActive.Load() {
			s.scheduleLogPoll()
		}
	})
}

// fetchLogs 在后台请求日志，结果通过 app.Post 回到界面线程。generation 用于
// 丢弃被新快照或页面切换取代的旧响应。
func (s *state) fetchLogs(after uint64, full bool, done func()) {
	b := s.backend
	if b == nil {
		return
	}
	s.logGeneration++
	generation := s.logGeneration
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), logRequestTimeout)
		defer cancel()
		batch, err := b.Logs(ctx, after)
		s.app.Post(func() {
			if generation != s.logGeneration || b != s.backend {
				return
			}
			if err != nil {
				s.markDisconnected(err)
			} else {
				s.disconnected = false
				s.applyLogBatch(batch, full || after == 0)
			}
			if done != nil {
				done()
			}
		})
	}()
}

// applyLogBatch 把一次日志响应合入本地列表。核心实例标识变化或序号回退时
// 视为新实例，整体替换并重置序号，避免新旧日志混排与列表 Key 重复。
func (s *state) applyLogBatch(batch control.Logs, snapshot bool) {
	epochChanged := batch.Epoch != "" && s.logEpoch != "" && batch.Epoch != s.logEpoch
	regressed := batch.LastSeq < s.logLastSeq
	if batch.Epoch != "" {
		s.logEpoch = batch.Epoch
	}
	if snapshot || batch.Reset || epochChanged || regressed {
		s.logs.Set(newestFirst(batch.Entries))
		s.logLastSeq = batch.LastSeq
		return
	}
	if len(batch.Entries) > 0 {
		s.logs.Set(appendLogEntries(s.logs.Get(), batch.Entries, logListLimit))
		s.logLastSeq = batch.LastSeq
	}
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
