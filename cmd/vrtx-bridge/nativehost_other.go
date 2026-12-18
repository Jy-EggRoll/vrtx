//go:build !windows

package main

import "errors"

func registerNativeHost() error {
	return errors.New("Native Messaging Host 注册仅支持 Windows")
}

func unregisterNativeHost() error {
	return errors.New("Native Messaging Host 注销仅支持 Windows")
}

func cleanupNativeHost() error {
	return errors.New("Native Messaging Host 清理仅支持 Windows")
}
