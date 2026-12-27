package config

import (
	"os"
	"path/filepath"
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
	if !Exists() {
		t.Fatal("saved config not found")
	}
}
