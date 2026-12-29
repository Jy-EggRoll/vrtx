package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vrtx/internal/apppaths"
)

func TestSetupBridgeLogWritesToLogDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("LOCALAPPDATA", root)
	oldOutput := log.Writer()
	oldFlags := log.Flags()
	t.Cleanup(func() {
		log.SetOutput(oldOutput)
		log.SetFlags(oldFlags)
	})

	setupBridgeLog()
	log.Print("桥接日志测试")

	path, err := bridgeLogPath()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, apppaths.AppID, "Logs", apppaths.BridgeLogFileName)
	if path != want {
		t.Fatalf("bridge log path = %q, want %q", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "桥接日志测试") {
		t.Fatalf("bridge log = %q", data)
	}
}
