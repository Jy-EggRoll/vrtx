package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vrtx/internal/apppaths"
)

const discoveryFile = "core.json"

// TempDir 返回 VRTX 在系统临时目录下的专用目录。
func TempDir() string { return apppaths.OutputDir() }

// InfoPath 返回核心发现文件路径。
func InfoPath() string { return filepath.Join(TempDir(), discoveryFile) }

// WriteInfo 原子写入发现文件，权限只允许当前用户读取，因为其中含访问令牌。
func WriteInfo(info Info) error {
	if !info.Valid() {
		return errors.New("control: invalid discovery info")
	}
	dir := TempDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建临时目录：%w", err)
	}
	data, err := json.Marshal(info)
	if err != nil {
		return fmt.Errorf("编码发现文件：%w", err)
	}
	tmp, err := os.CreateTemp(dir, "core-*.json")
	if err != nil {
		return fmt.Errorf("创建临时发现文件：%w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("写入发现文件：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭发现文件：%w", err)
	}
	if err := os.Rename(tmpName, InfoPath()); err != nil {
		return fmt.Errorf("替换发现文件：%w", err)
	}
	return nil
}

// ReadInfo 读取并校验发现文件。
func ReadInfo() (Info, error) {
	data, err := os.ReadFile(InfoPath())
	if err != nil {
		return Info{}, err
	}
	var info Info
	if err := json.Unmarshal(data, &info); err != nil {
		return Info{}, fmt.Errorf("解析发现文件：%w", err)
	}
	if !info.Valid() {
		return Info{}, errors.New("发现文件字段无效")
	}
	return info, nil
}

// RemoveInfoIfPID 只在发现文件仍指向 pid 时删除它，避免误删新核心的文件。
func RemoveInfoIfPID(pid int) {
	info, err := ReadInfo()
	if err != nil || info.PID != pid {
		return
	}
	_ = os.Remove(InfoPath())
}

// RemoveStaleInfo 删除旧核心留下的发现文件。调用方必须已经持有单实例锁，
// 此时旧文件一定不属于存活的核心进程。
func RemoveStaleInfo() {
	if _, err := os.Stat(InfoPath()); err != nil {
		return
	}
	_ = os.Remove(InfoPath())
}

// sanitizeError 去掉错误文本首尾空白，供接口响应使用。
func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}
