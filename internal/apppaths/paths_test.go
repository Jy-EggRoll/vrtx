package apppaths

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAppIDMatchesConfiguredID(t *testing.T) {
	if AppID != "dev.eggroll.vrtx" {
		t.Fatalf("AppID = %q", AppID)
	}
}

func isolateUserDirs(t *testing.T) (configBase, cacheBase string) {
	t.Helper()
	root := t.TempDir()
	configBase = filepath.Join(root, "Roaming")
	cacheBase = filepath.Join(root, "Local")
	t.Setenv("XDG_CONFIG_HOME", configBase)
	t.Setenv("APPDATA", configBase)
	t.Setenv("XDG_CACHE_HOME", cacheBase)
	t.Setenv("LOCALAPPDATA", cacheBase)
	t.Setenv(ConfigDirEnv, "")
	return configBase, cacheBase
}

func TestConfigDirUsesAppID(t *testing.T) {
	configBase, _ := isolateUserDirs(t)
	dir, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(configBase, "dev.eggroll.vrtx")
	if dir != want {
		t.Fatalf("ConfigDir = %q, want %q", dir, want)
	}
	if hasPathComponent(dir, "VRTX") {
		t.Fatalf("配置目录不应包含独立的 VRTX 目录：%q", dir)
	}

	override := filepath.Join(t.TempDir(), "custom")
	t.Setenv(ConfigDirEnv, override)
	dir, err = ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != override {
		t.Fatalf("ConfigDir 覆盖未生效：%q", dir)
	}
}

func TestDataLogAndNativeHostPathsUseAppID(t *testing.T) {
	_, cacheBase := isolateUserDirs(t)
	dataDir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(cacheBase, "dev.eggroll.vrtx"); dataDir != want {
		t.Fatalf("DataDir = %q, want %q", dataDir, want)
	}

	logDir, err := LogDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dataDir, "Logs"); logDir != want {
		t.Fatalf("LogDir = %q, want %q", logDir, want)
	}
	logFile, err := LogFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(logDir, "vrtx.log"); logFile != want {
		t.Fatalf("LogFilePath = %q, want %q", logFile, want)
	}
	ahkLog, err := AhkLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(logDir, "ahk.log"); ahkLog != want {
		t.Fatalf("AhkLogPath = %q, want %q", ahkLog, want)
	}

	manifest := NativeHostManifestPath(cacheBase, "com.vrtx.tabs.json")
	if want := filepath.Join(cacheBase, "dev.eggroll.vrtx", "native-hosts", "com.vrtx.tabs.json"); manifest != want {
		t.Fatalf("NativeHostManifestPath = %q, want %q", manifest, want)
	}
	for _, path := range []string{dataDir, logDir, logFile, ahkLog, manifest} {
		if hasPathComponent(path, "VRTX") {
			t.Fatalf("路径不应包含独立的 VRTX 目录：%q", path)
		}
	}
}

func TestOutputDirUsesAppID(t *testing.T) {
	tempRoot := t.TempDir()
	t.Setenv("TMPDIR", tempRoot)
	t.Setenv("TMP", tempRoot)
	t.Setenv("TEMP", tempRoot)
	dir := OutputDir()
	want := filepath.Join(tempRoot, "dev.eggroll.vrtx")
	if dir != want {
		t.Fatalf("OutputDir = %q, want %q", dir, want)
	}
	if hasPathComponent(dir, "VRTX") {
		t.Fatalf("临时目录不应包含独立的 VRTX 目录：%q", dir)
	}
	if got := TempDirIn(tempRoot); got != want {
		t.Fatalf("TempDirIn = %q, want %q", got, want)
	}
}

// hasPathComponent 检查路径中是否存在独立目录名，而不是只作为更长名称的一部分。
func hasPathComponent(path, name string) bool {
	clean := filepath.Clean(path)
	if volume := filepath.VolumeName(clean); volume != "" {
		clean = strings.TrimPrefix(clean, volume)
	}
	for _, part := range strings.FieldsFunc(clean, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == name {
			return true
		}
	}
	return false
}
