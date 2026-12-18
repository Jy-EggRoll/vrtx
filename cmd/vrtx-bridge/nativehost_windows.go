//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func currentLocalAppData() (string, error) {
	value := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if value == "" || !filepath.IsAbs(value) {
		return "", errors.New("LOCALAPPDATA 不是有效的绝对路径")
	}
	return filepath.Clean(value), nil
}

func currentExecutablePath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return "", err
	}
	return filepath.Clean(executable), nil
}

func registerNativeHost() error {
	executable, err := currentExecutablePath()
	if err != nil {
		return fmt.Errorf("定位桥接程序: %w", err)
	}
	localAppData, err := currentLocalAppData()
	if err != nil {
		return err
	}
	manifest := newNativeHostManifest(executable)
	data, err := marshalNativeHostManifest(manifest)
	if err != nil {
		return err
	}
	if _, err := validateNativeHostManifest(data, executable); err != nil {
		return err
	}

	manifestPath := nativeHostManifestPath(localAppData)
	if !filepath.IsAbs(manifestPath) {
		return errors.New("Native Messaging Host 清单路径不是绝对路径")
	}
	_, existedErr := os.Stat(manifestPath)
	manifestExisted := existedErr == nil
	if err := writeFileAtomic(manifestPath, data); err != nil {
		return fmt.Errorf("写入 Native Messaging Host 清单: %w", err)
	}

	for _, registryPath := range nativeHostRegistryPaths {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, registryPath, registry.WRITE)
		if err == nil {
			err = key.SetStringValue("", manifestPath)
			_ = key.Close()
		}
		if err != nil {
			if !manifestExisted {
				_ = unregisterNativeHost()
			}
			return fmt.Errorf("写入浏览器 Native Messaging Host 注册项 %s: %w", registryPath, err)
		}
	}
	return nil
}

func unregisterNativeHost() error {
	var cleanupErrors []error
	for _, registryPath := range nativeHostRegistryPaths {
		err := registry.DeleteKey(registry.CURRENT_USER, registryPath)
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("删除浏览器 Native Messaging Host 注册项 %s: %w", registryPath, err))
		}
	}
	localAppData, err := currentLocalAppData()
	if err != nil {
		return errors.Join(append(cleanupErrors, err)...)
	}
	manifestPath := nativeHostManifestPath(localAppData)
	if err := os.Remove(manifestPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("删除 Native Messaging Host 清单: %w", err))
	}
	_ = os.Remove(filepath.Dir(manifestPath))
	return errors.Join(cleanupErrors...)
}

func cleanupNativeHost() error {
	if err := unregisterNativeHost(); err != nil {
		return err
	}
	root, err := snapshotRoot()
	if err != nil {
		return err
	}
	if err := stopBridgeInstances(root); err != nil {
		return err
	}
	return os.RemoveAll(root)
}
