package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeHostManifestRoundTripEscapesWindowsPath(t *testing.T) {
	executable := `C:\Program Files\VRTX\vrtx-bridge.exe`
	data, err := marshalNativeHostManifest(newNativeHostManifest(executable))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `C:\\Program Files\\VRTX\\vrtx-bridge.exe`) {
		t.Fatalf("清单未正确转义 Windows 路径: %s", data)
	}
	manifest, err := validateNativeHostManifest(data, executable)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Name != nativeHostName || manifest.Type != "stdio" ||
		len(manifest.AllowedOrigins) != 1 || manifest.AllowedOrigins[0] != nativeHostAllowedOrigin {
		t.Fatalf("清单字段错误: %#v", manifest)
	}
}

func TestValidateNativeHostManifestRejectsWrongExecutableAndOrigin(t *testing.T) {
	data, err := marshalNativeHostManifest(newNativeHostManifest(`C:\VRTX\vrtx-bridge.exe`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateNativeHostManifest(data, `C:\Other\vrtx-bridge.exe`); err == nil {
		t.Fatal("应拒绝不同路径的可执行文件")
	}
	relative, err := marshalNativeHostManifest(newNativeHostManifest(`vrtx-bridge.exe`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateNativeHostManifest(relative, `vrtx-bridge.exe`); err == nil {
		t.Fatal("应拒绝相对路径")
	}

	manifest := newNativeHostManifest(`C:\VRTX\vrtx-bridge.exe`)
	manifest.AllowedOrigins = []string{"chrome-extension://wrong/"}
	bad, err := marshalNativeHostManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateNativeHostManifest(bad, manifest.Path); err == nil {
		t.Fatal("应拒绝错误扩展来源")
	}
}

func TestNativeHostManifestPathUsesAppID(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Local")
	path := nativeHostManifestPath(root)
	want := filepath.Join(root, "dev.eggroll.vrtx", "native-hosts", "com.vrtx.tabs.json")
	if path != want {
		t.Fatalf("清单路径错误: %q", path)
	}
}

func TestNativeHostRegistersSupportedBrowsers(t *testing.T) {
	want := []string{
		`Software\Microsoft\Edge\NativeMessagingHosts\com.vrtx.tabs`,
		`Software\Google\Chrome\NativeMessagingHosts\com.vrtx.tabs`,
	}
	if strings.Join(nativeHostRegistryPaths, "\n") != strings.Join(want, "\n") {
		t.Fatalf("浏览器注册路径 = %v，期望 %v", nativeHostRegistryPaths, want)
	}
}
