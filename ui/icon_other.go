//go:build !windows

package ui

import "github.com/nsgo-dev/nsgo/core"

// applyMainWindowIcon 在非 Windows 平台无操作。
func applyMainWindowIcon(*core.Scope) {}
