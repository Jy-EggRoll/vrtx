package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vrtx/internal/apppaths"
)

// Interval 返回轮询间隔时长。
func (c *Config) Interval() time.Duration {
	return time.Duration(c.IntervalSeconds) * time.Second
}

// Path 返回配置文件的完整路径。
func Path() (string, error) {
	dir, err := apppaths.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, FileName), nil
}

// Load 从默认配置路径加载配置；文件不存在时返回默认配置。
func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return Default(), err
	}
	return LoadFrom(path)
}

// LoadFrom 加载配置：默认值作为基准，JSON 覆盖其中出现的字段；缺失或损坏
// 时不覆盖原文件，由调用方决定是否落盘。
func LoadFrom(path string) (*Config, error) {
	def := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, fmt.Errorf("读取配置失败：%w", err)
	}
	c := *def
	if err := json.Unmarshal(data, &c); err != nil {
		return def, fmt.Errorf("解析配置失败（%w）", err)
	}
	c.Sanitize()
	return &c, nil
}

// Save 把配置写到默认配置路径。
func Save(c *Config) error {
	path, err := Path()
	if err != nil {
		return err
	}
	return SaveTo(path, c)
}

// SaveTo 原子写配置文件：同目录临时文件写入、同步、关闭后再改名替换。
// 临时文件名随机生成，避免并发写入共用同一个中间文件。
func SaveTo(path string, c *Config) error {
	c.Sanitize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	removeTemp := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		removeTemp()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		removeTemp()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		removeTemp()
		return err
	}
	if err := tmp.Close(); err != nil {
		removeTemp()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		removeTemp()
		return fmt.Errorf("替换配置文件：%w", err)
	}
	return nil
}
