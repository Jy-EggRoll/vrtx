package config

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"vrtx/internal/apppaths"
)

func isolateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(apppaths.ConfigDirEnv, dir)
	return dir
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	isolateDir(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.IntervalSeconds != 1 || !cfg.Watch || !cfg.AHK || cfg.LogLevel != "info" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.Extract.Recent || cfg.Extract.Office || !cfg.Extract.Bookmarks {
		t.Fatalf("unexpected extract defaults: %+v", cfg.Extract)
	}
}

func TestLoadMergesPartialFileAndSanitizes(t *testing.T) {
	dir := isolateDir(t)
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(`{"interval_seconds": 0, "watch": false}`), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.IntervalSeconds != MinIntervalSeconds {
		t.Fatalf("interval = %d, want %d", cfg.IntervalSeconds, MinIntervalSeconds)
	}
	if cfg.Watch {
		t.Fatal("watch override was not applied")
	}
	if !cfg.Extract.Bookmarks || cfg.LogLevel != "info" {
		t.Fatalf("missing fields did not keep defaults: %+v", cfg)
	}
}

func TestLoadCorruptFileReportsErrorAndKeepsDefaults(t *testing.T) {
	dir := isolateDir(t)
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{"), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load()
	if err == nil {
		t.Fatal("corrupt config loaded without error")
	}
	if cfg.IntervalSeconds != 1 || !cfg.Watch {
		t.Fatalf("corrupt config did not fall back to defaults: %+v", cfg)
	}
}

func TestSanitizeNormalizesLogLevel(t *testing.T) {
	cfg := Default()
	cfg.LogLevel = " INFO "
	cfg.Sanitize()
	if cfg.LogLevel != "info" {
		t.Fatalf("log level = %q, want info", cfg.LogLevel)
	}
	cfg.LogLevel = "bogus"
	cfg.Sanitize()
	if cfg.LogLevel != "info" {
		t.Fatalf("invalid log level = %q, want info", cfg.LogLevel)
	}
}

func TestSaveRoundTripAndClamp(t *testing.T) {
	isolateDir(t)
	cfg := Default()
	cfg.IntervalSeconds = 99999
	cfg.Watch = false
	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.IntervalSeconds != MaxIntervalSeconds || loaded.Watch {
		t.Fatalf("loaded = %+v", loaded)
	}
	path, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("saved config not found: %v", err)
	}
}

func TestSaveToLeavesNoTemporaryFile(t *testing.T) {
	dir := isolateDir(t)
	path := filepath.Join(dir, FileName)
	if err := SaveTo(path, Default()); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("leftover temporary file: %s", entry.Name())
		}
	}
}

func TestSaveToConcurrentWritesStayValid(t *testing.T) {
	dir := isolateDir(t)
	path := filepath.Join(dir, FileName)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(interval int) {
			defer wg.Done()
			cfg := Default()
			cfg.IntervalSeconds = interval%MaxIntervalSeconds + 1
			if err := SaveTo(path, cfg); err != nil {
				t.Errorf("SaveTo(%d): %v", interval, err)
			}
		}(i)
	}
	wg.Wait()
	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if loaded.IntervalSeconds < MinIntervalSeconds || loaded.IntervalSeconds > MaxIntervalSeconds {
		t.Fatalf("concurrent save produced invalid config: %+v", loaded)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("leftover temporary file: %s", entry.Name())
		}
	}
}

func TestSaveToFailureKeepsExistingConfigAndCleansUp(t *testing.T) {
	dir := isolateDir(t)
	path := filepath.Join(dir, FileName)
	if err := SaveTo(path, Default()); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	// 目标父路径被一个普通文件占用，MkdirAll 必然失败。
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	next := Default()
	next.Watch = false
	if err := SaveTo(filepath.Join(blocked, FileName), next); err == nil {
		t.Fatal("SaveTo unexpectedly succeeded under a file parent")
	}
	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if !loaded.Watch {
		t.Fatal("failed save changed the existing config")
	}
}
