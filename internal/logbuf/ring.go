// Package logbuf 保存核心进程最近的内存日志，供设置界面的日志页读取快照与
// 增量。日志序号单调递增，界面据此只拉取新增条目。
package logbuf

import (
	"sync"
	"time"
)

// Level 是日志级别，与落盘日志使用的级别一致。
type Level string

// Entry 是一条内存日志。
type Entry struct {
	Level Level     `json:"level"`
	Time  time.Time `json:"time"`
	Msg   string    `json:"msg"`
	Seq   uint64    `json:"seq"`
}

// Ring 是有界、线程安全的日志缓冲；装满后丢弃最旧条目。
type Ring struct {
	mu   sync.Mutex
	buf  []Entry
	size int
	next uint64
}

// New 创建容量为 size 的缓冲。
func New(size int) *Ring {
	if size <= 0 {
		size = 1
	}
	return &Ring{buf: make([]Entry, 0, size), size: size}
}

// Capacity 返回缓冲容量。
func (r *Ring) Capacity() int { return r.size }

// Append 写入一条日志并返回带序号的条目。
func (r *Ring) Append(level Level, t time.Time, msg string) Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	e := Entry{Level: level, Time: t, Msg: msg, Seq: r.next}
	r.buf = append(r.buf, e)
	if len(r.buf) > r.size {
		r.buf = r.buf[len(r.buf)-r.size:]
	}
	return e
}

// Snapshot 返回当前缓冲的副本，按写入顺序排列。
func (r *Ring) Snapshot() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Entry, len(r.buf))
	copy(out, r.buf)
	return out
}

// LastSeq 返回最新一条日志的序号，空缓冲为 0。
func (r *Ring) LastSeq() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.next
}

// After 返回序号大于 after 的条目。after 之前已有条目被丢弃时 reset 为 true，
// 并返回完整快照，界面据此替换本地列表；after 为 0 时同样返回完整快照。
func (r *Ring) After(after uint64) (entries []Entry, reset bool, lastSeq uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	lastSeq = r.next
	if len(r.buf) == 0 {
		return nil, false, lastSeq
	}
	if after == 0 {
		out := make([]Entry, len(r.buf))
		copy(out, r.buf)
		return out, false, lastSeq
	}
	if oldest := r.buf[0].Seq; oldest > after+1 {
		out := make([]Entry, len(r.buf))
		copy(out, r.buf)
		return out, true, lastSeq
	}
	for i := range r.buf {
		if r.buf[i].Seq > after {
			out := make([]Entry, len(r.buf)-i)
			copy(out, r.buf[i:])
			return out, false, lastSeq
		}
	}
	return nil, false, lastSeq
}
