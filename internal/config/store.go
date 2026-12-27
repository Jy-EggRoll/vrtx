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

// SaveTo 原子写配置文件（临时文件加改名）。
func SaveTo(path string, c *Config) error {
	c.Sanitize()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Exists 报告默认配置路径上的文件是否存在。
func Exists() bool {
	path, err := Path()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
