package main

import (
	"encoding/json"
	"errors"
	"strings"

	"vrtx/internal/apppaths"
)

const (
	nativeHostName          = "com.vrtx.tabs"
	nativeHostAllowedOrigin = "chrome-extension://jglipgbkeebjnhbngdckjffmfmcpaggd/"
)

var nativeHostRegistryPaths = []string{
	`Software\Microsoft\Edge\NativeMessagingHosts\` + nativeHostName,
	`Software\Google\Chrome\NativeMessagingHosts\` + nativeHostName,
}

type nativeHostManifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

func nativeHostManifestPath(localAppData string) string {
	return apppaths.NativeHostManifestPath(localAppData, nativeHostName+".json")
}

func newNativeHostManifest(executablePath string) nativeHostManifest {
	return nativeHostManifest{
		Name:           nativeHostName,
		Description:    "VRTX 浏览器标签页桥接程序",
		Path:           executablePath,
		Type:           "stdio",
		AllowedOrigins: []string{nativeHostAllowedOrigin},
	}
}

func marshalNativeHostManifest(manifest nativeHostManifest) ([]byte, error) {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func validateNativeHostManifest(data []byte, expectedExecutable string) (nativeHostManifest, error) {
	var manifest nativeHostManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if manifest.Name != nativeHostName {
		return manifest, errors.New("Native Messaging Host 名称无效")
	}
	if manifest.Type != "stdio" {
		return manifest, errors.New("Native Messaging Host 类型无效")
	}
	if !isAbsoluteWindowsPath(manifest.Path) || strings.ContainsRune(manifest.Path, 0) {
		return manifest, errors.New("Native Messaging Host 路径无效")
	}
	if manifest.Path != expectedExecutable {
		return manifest, errors.New("Native Messaging Host 路径与当前程序不一致")
	}
	if len(manifest.AllowedOrigins) != 1 || manifest.AllowedOrigins[0] != nativeHostAllowedOrigin {
		return manifest, errors.New("Native Messaging Host 扩展来源无效")
	}
	return manifest, nil
}

func isAbsoluteWindowsPath(value string) bool {
	if len(value) >= 3 {
		letter := value[0]
		if ((letter >= 'A' && letter <= 'Z') || (letter >= 'a' && letter <= 'z')) &&
			value[1] == ':' && (value[2] == '\\' || value[2] == '/') {
			return true
		}
	}
	return strings.HasPrefix(value, `\\`)
}
