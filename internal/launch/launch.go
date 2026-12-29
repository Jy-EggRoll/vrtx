// Package launch 解析 VRTX 的进程角色与设置界面启动参数，核心与设置界面
// 共用同一套参数名。
package launch

import (
	"encoding/json"
	"slices"
	"strings"
)

// Mode 是进程角色。
type Mode int

const (
	ModeCore Mode = iota
	ModeSettings
	ModeMaintenance
)

// 设置界面的页面名与命令行参数。
const (
	PageSettings = "settings"
	PageLogs     = "logs"

	// CoreArg 是显式启动无界面核心的参数。
	CoreArg = "--core"

	maintenanceArg = "--cleanup-bridge"
	settingsArg    = "--settings"
	pagePrefix     = "--page="
	checkArg       = "--check-updates"
)

// Options 是设置界面进程要显示的页面，以及启动后是否立即检查更新。
type Options struct {
	Page         string `json:"page"`
	CheckUpdates bool   `json:"check"`
}

// Parse 按参数选择进程角色。默认进入设置界面；维护参数优先级最高，其次为
// 显式 --core，再次为显式 --settings。只识别精确的参数名，避免把
// --cleanup-bridge-all 之类当成维护参数。
func Parse(args []string) (Mode, Options) {
	if slices.Contains(args, maintenanceArg) {
		return ModeMaintenance, Options{}
	}
	if slices.Contains(args, CoreArg) {
		return ModeCore, Options{}
	}
	return ModeSettings, OptionsFromArgs(args)
}

// OptionsFromArgs 从启动参数提取页面与检查更新标记；未指定时显示设置页。
func OptionsFromArgs(args []string) Options {
	opts := Options{Page: PageSettings}
	for _, arg := range args {
		if arg == checkArg {
			opts.CheckUpdates = true
		}
		if page, ok := strings.CutPrefix(arg, pagePrefix); ok {
			if page == PageSettings || page == PageLogs {
				opts.Page = page
			}
		}
	}
	return opts
}

// Args 返回启动设置界面进程所需的命令行参数。
func (o Options) Args() []string {
	args := []string{settingsArg, pagePrefix + o.Page}
	if o.CheckUpdates {
		args = append(args, checkArg)
	}
	return args
}

// Encode 把选项编码成 nsgo LaunchData 的载荷，供单实例交接与首次启动使用。
func (o Options) Encode() []byte {
	data, _ := json.Marshal(o)
	return data
}

// Decode 解析 LaunchData 载荷；无效载荷回退到设置页。
func Decode(data []byte) Options {
	opts := Options{Page: PageSettings}
	if len(data) == 0 {
		return opts
	}
	var decoded Options
	if err := json.Unmarshal(data, &decoded); err != nil {
		return opts
	}
	if decoded.Page != PageSettings && decoded.Page != PageLogs {
		decoded.Page = PageSettings
	}
	return decoded
}
