// Package logfile 提供追加写入的日志文件，并在超过大小上限时轮转为 .1。
package logfile

import (
	"os"
	"sync"
)

// maxRotationBytes 是 Writer 未指定上限时使用的默认值。
const maxRotationBytes = 1 << 20

// Writer 以追加方式写日志文件，超过上限时改名为 .1 后重新开始。
// 轮转失败时继续写原文件：丢日志比文件超限严重得多。
type Writer struct {
	path     string
	maxBytes int64

	mu   sync.Mutex
	size int64
}

// New 创建基于 path 的写入器；上限小于等于 0 时使用 1 MiB。
func New(path string, maxBytes int64) *Writer {
	if maxBytes <= 0 {
		maxBytes = maxRotationBytes
	}
	w := &Writer{path: path, maxBytes: maxBytes}
	if info, err := os.Stat(path); err == nil {
		w.size = info.Size()
	}
	return w
}

// Write 追加一段日志，返回写入字节数与错误。
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.size >= w.maxBytes {
		if err := os.Rename(w.path, w.path+".1"); err == nil {
			w.size = 0
		}
	}
	file, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	n, err := file.Write(p)
	w.size += int64(n)
	return n, err
}
