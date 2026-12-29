package main

import (
	"io"
	"log"
	"os"
	"path/filepath"

	"vrtx/internal/apppaths"
	"vrtx/internal/logfile"
)

const maxBridgeLogBytes = 1 << 20

// bridgeLogPath 返回与核心日志同目录的桥接日志路径。
func bridgeLogPath() (string, error) {
	dir, err := apppaths.LogDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, apppaths.BridgeLogFileName), nil
}

// setupBridgeLog 让标准日志同时写入 bridge.log 与 stderr，保留原有 stderr
// 输出的同时把启动、退出与错误落到文件；日志目录不可用时仍只写 stderr。
func setupBridgeLog() {
	path, err := bridgeLogPath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	writer := logfile.New(path, maxBridgeLogBytes)
	log.SetOutput(io.MultiWriter(os.Stderr, writer))
}
