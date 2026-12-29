package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(entries []string) map[string]string {
	values := make(map[string]string, len(entries))
	for _, entry := range entries {
		key, value, _ := strings.Cut(entry, "=")
		values[key] = value
	}
	return values
}

func TestAHKEnvironmentPassesRuntimeDirectories(t *testing.T) {
	root := t.TempDir()
	tempDir := filepath.Join(root, "Temp", "dev.eggroll.vrtx")
	logDir := filepath.Join(root, "Local", "dev.eggroll.vrtx", "Logs")

	merged := mergeEnvironment([]string{
		"PATH=C:\\Windows",
		"VRTX_TEMP_DIR=C:\\old\\VRTX",
		"vrtx_log_dir=C:\\old\\VRTX",
	}, ahkEnvironment(tempDir, logDir))
	values := envMap(merged)

	if values["PATH"] != `C:\Windows` {
		t.Fatalf("继承环境缺失：%v", values)
	}
	if values["VRTX_TEMP_DIR"] != tempDir {
		t.Fatalf("VRTX_TEMP_DIR = %q, want %q", values["VRTX_TEMP_DIR"], tempDir)
	}
	if values["VRTX_LOG_DIR"] != logDir {
		t.Fatalf("VRTX_LOG_DIR = %q, want %q", values["VRTX_LOG_DIR"], logDir)
	}
	count := 0
	for _, entry := range merged {
		if strings.HasPrefix(strings.ToLower(entry), "vrtx_temp_dir=") || strings.HasPrefix(strings.ToLower(entry), "vrtx_log_dir=") {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("运行时目录变量应各出现一次：%v", merged)
	}
}

func TestApplyEnvironmentRestoresPreviousValues(t *testing.T) {
	t.Setenv("VRTX_TEMP_DIR", "old-temp")
	t.Setenv("VRTX_LOG_DIR", "old-log")

	restore, err := applyEnvironment(ahkEnvironment("new-temp", "new-log"))
	if err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("VRTX_TEMP_DIR"); got != "new-temp" {
		t.Fatalf("VRTX_TEMP_DIR = %q", got)
	}
	if got := os.Getenv("VRTX_LOG_DIR"); got != "new-log" {
		t.Fatalf("VRTX_LOG_DIR = %q", got)
	}
	restore()
	if got := os.Getenv("VRTX_TEMP_DIR"); got != "old-temp" {
		t.Fatalf("未恢复 VRTX_TEMP_DIR：%q", got)
	}
	if got := os.Getenv("VRTX_LOG_DIR"); got != "old-log" {
		t.Fatalf("未恢复 VRTX_LOG_DIR：%q", got)
	}
}
