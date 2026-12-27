// Package appinfo 提供核心进程与设置界面共用的版本信息。
package appinfo

import "github.com/nsgo-dev/nsgo/core"

// Version 与 BuildTime 由发布构建通过链接参数注入；本地开发构建保留默认值。
var (
	Version   = "dev"
	BuildTime = "unknown"
)

// ResolvedVersion 返回可显示的版本号：nsgo build 注入的版本优先。
func ResolvedVersion() string {
	if v := core.App().Version; v != "" {
		return v
	}
	return Version
}
