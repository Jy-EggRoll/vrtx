package main

import (
	"os"
	"strings"

	"vrtx/internal/apppaths"
)

// ahkEnvVar 是传给 AutoHotkey 脚本的运行时目录变量。
type ahkEnvVar struct {
	key   string
	value string
}

// ahkEnvironment 生成传给 AutoHotkey 脚本的目录变量，脚本缺失时按其默认路径回退。
func ahkEnvironment(tempDir, logDir string) []ahkEnvVar {
	vars := []ahkEnvVar{{key: apppaths.TempDirEnv, value: tempDir}}
	if logDir != "" {
		vars = append(vars, ahkEnvVar{key: apppaths.LogDirEnv, value: logDir})
	}
	return vars
}

// mergeEnvironment 在继承环境的基础上覆盖同名变量，避免保留旧值。
func mergeEnvironment(base []string, overrides []ahkEnvVar) []string {
	merged := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		overridden := false
		for _, item := range overrides {
			if strings.EqualFold(key, item.key) {
				overridden = true
				break
			}
		}
		if !overridden {
			merged = append(merged, entry)
		}
	}
	for _, item := range overrides {
		if item.value == "" {
			continue
		}
		merged = append(merged, item.key+"="+item.value)
	}
	return merged
}

// applyEnvironment 把变量写入当前进程环境并返回恢复函数，使 ShellExecute 拉起的子进程继承。
func applyEnvironment(overrides []ahkEnvVar) (func(), error) {
	type saved struct {
		key   string
		value string
		set   bool
	}
	previous := make([]saved, 0, len(overrides))
	for _, item := range overrides {
		if item.value == "" {
			continue
		}
		value, existed := os.LookupEnv(item.key)
		previous = append(previous, saved{key: item.key, value: value, set: existed})
		if err := os.Setenv(item.key, item.value); err != nil {
			for _, old := range previous {
				if old.set {
					_ = os.Setenv(old.key, old.value)
				} else {
					_ = os.Unsetenv(old.key)
				}
			}
			return func() {}, err
		}
	}
	return func() {
		for _, old := range previous {
			if old.set {
				_ = os.Setenv(old.key, old.value)
			} else {
				_ = os.Unsetenv(old.key)
			}
		}
	}, nil
}
