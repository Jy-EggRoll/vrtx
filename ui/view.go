package ui

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"vrtx/internal/appinfo"
	"vrtx/internal/apppaths"
	"vrtx/internal/config"
	"vrtx/internal/logbuf"
)

func rootView(cx *core.Scope, app *core.Scope, state *state) core.Node {
	return core.View{
		TestID: "vrtx-root",
		Style: core.Style{
			Direction: core.Column,
			FlexGrow:  1,
			MinHeight: core.Pt(0),
			Padding:   core.Edges{Top: 14, Right: 22, Bottom: 0, Left: 22},
			Gap:       12,
		},
		StyleFunc: func() core.Style {
			if desktop.ShowsMaterial(cx) {
				return core.Style{Background: core.Transparent}
			}
			return core.Style{Background: ui.ColorsOf(cx).Background()}
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, Gap: 2},
						Children: []core.Node{
							core.Text{Content: "VRTX", Style: core.Style{FontSize: 22, FontWeight: ui.Bold}},
							core.Text{Content: "快速跳转 · 浏览器标签页 · 本地搜索", Style: core.Style{FontSize: 12}},
						},
					},
					navButton(cx, state, pageSettings, "设置"),
					navButton(cx, state, pageLogs, "日志"),
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, MinHeight: core.Pt(22)},
				Children: []core.Node{
					core.Text{
						TestID:      "status",
						ContentFunc: state.status.Get,
						Style:       core.Style{FlexGrow: 1, FontSize: 12},
						StyleFunc:   ui.Colored(ui.ColorsOf(cx).Muted),
					},
					core.Text{
						TestID:      "version",
						ContentFunc: func() string { return "v" + appinfo.ResolvedVersion() },
						Style:       core.Style{FontSize: 11},
						StyleFunc:   ui.Colored(ui.ColorsOf(cx).Faint),
					},
				},
			},
			core.Show{
				When: func() bool { return state.page.Get() == pageLogs },
				Then: func(cx *core.Scope) core.Node { return logsPage(cx, app, state) },
				Else: func(cx *core.Scope) core.Node { return settingsPage(cx, app, state) },
			},
			ui.AlertDialog{
				Open: state.cleanupOpen.Get,
				OnOpenChange: func(open bool, _ base.Reason) {
					state.cleanupOpen.Set(open)
				},
				Title:       "移除浏览器桥接注册？",
				Description: "将删除当前用户下的 Edge 与 Chrome Native Messaging Host 注册、清单和临时标签页数据，并停止正在运行的桥接进程。VRTX 下次启动会重新注册；如需彻底移除，请在 edge://extensions 或 chrome://extensions 中同时移除 VRTX Browser Tabs。",
				Actions: []ui.AlertAction{
					{Text: "取消", Role: core.AlertCancel},
					{
						Text:    "移除注册",
						Variant: ui.ButtonDanger,
						Role:    core.AlertDestructive,
						OnPress: state.removeBrowserBridge,
						TestID:  "remove-browser-bridge",
					},
				},
				TestID: "remove-browser-bridge-dialog",
			},
		},
	}
}

func navButton(_ *core.Scope, state *state, target, label string) core.Node {
	build := func(variant ui.ButtonVariant) core.Node {
		return ui.Button{
			Text:     label,
			Variant:  variant,
			OnPress:  func() { state.page.Set(target) },
			Disabled: nil,
			TestID:   "nav-" + target,
		}
	}
	return core.Show{
		When: func() bool { return state.page.Get() == target },
		Then: func(*core.Scope) core.Node { return build(ui.ButtonTinted) },
		Else: func(*core.Scope) core.Node { return build(ui.ButtonGhost) },
	}
}

func settingsPage(cx *core.Scope, app *core.Scope, state *state) core.Node {
	colors := ui.ColorsOf(cx)
	return ui.ScrollView{
		Style:        core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		ContentStyle: core.Style{Padding: core.Edges{Top: 2, Right: 4, Bottom: 24, Left: 4}, Gap: 18},
		Children: []core.Node{
			ui.FormSection{
				Title: "运行",
				Children: []core.Node{
					ui.FormRow{
						Title:  "监控模式",
						Detail: "持续检查书签和快捷方式来源的变化",
						Control: ui.Switch{
							Checked:  func() bool { return state.config.Get().Watch },
							OnChange: func(on bool) { state.editConfig(func(c *config.Config) { c.Watch = on }) },
							Label:    "监控模式",
							TestID:   "watch-switch",
						},
					},
					ui.FormRow{
						Title:  "轮询间隔",
						Detail: "单位为秒，范围 1 到 3600",
						Control: ui.NumberInput{
							Value: func() float64 { return float64(state.config.Get().IntervalSeconds) },
							OnChange: func(value float64) {
								state.editConfig(func(c *config.Config) {
									c.IntervalSeconds = int(math.Round(value))
								})
							},
							Min:    config.MinIntervalSeconds,
							Max:    config.MaxIntervalSeconds,
							Step:   1,
							Label:  "轮询间隔",
							TestID: "interval-input",
							Style:  core.Style{Width: core.Pt(112)},
						},
					},
					ui.FormRow{
						Title:  "快速跳转",
						Detail: "下次启动时加载 AutoHotkey 搜索浮层",
						Control: ui.Switch{
							Checked:  func() bool { return state.config.Get().AHK },
							OnChange: func(on bool) { state.editConfig(func(c *config.Config) { c.AHK = on }) },
							Label:    "快速跳转",
							TestID:   "ahk-switch",
						},
					},
					ui.FormRow{
						Title: "日志级别",
						Control: ui.Select[string]{
							Options: []ui.Option[string]{
								{Value: string(levelTrace), Label: "Trace"},
								{Value: string(levelDebug), Label: "Debug"},
								{Value: string(levelInfo), Label: "Info"},
								{Value: string(levelWarn), Label: "Warn"},
								{Value: string(levelError), Label: "Error"},
							},
							Value: func() string { return state.config.Get().LogLevel },
							OnChange: func(level string) {
								state.editConfig(func(c *config.Config) { c.LogLevel = level })
							},
							Label:  "日志级别",
							TestID: "log-level-select",
							Style:  core.Style{Width: core.Pt(126)},
						},
					},
					ui.FormRow{
						Title:  "开机自动启动",
						Detail: "以管理员权限静默运行，并允许电池供电时启动",
						Control: ui.Switch{
							Checked:  state.autoStart.Get,
							OnChange: func(bool) { state.toggleAutoStart() },
							Label:    "开机自动启动",
							TestID:   "autostart-switch",
						},
					},
				},
			},
			updateSection(state),
			ui.FormSection{
				Title:  "提取内容",
				Footer: "设置保存后立即应用；停用类别时已有结果会保留到下次清理重建。",
				Children: []core.Node{
					configSwitchRow(state, "书签", "extract-bookmarks", "提取浏览器书签文件夹中的条目", func(c *config.Config) bool { return c.Extract.Bookmarks },
						func(c *config.Config, on bool) { c.Extract.Bookmarks = on }),
					configSwitchRow(state, "软件", "extract-software", "提取开始菜单中的应用程序快捷方式", func(c *config.Config) bool { return c.Extract.Software },
						func(c *config.Config, on bool) { c.Extract.Software = on }),
					configSwitchRow(state, "系统工具", "extract-system", "提取 Windows 系统工具", func(c *config.Config) bool { return c.Extract.System },
						func(c *config.Config, on bool) { c.Extract.System = on }),
					configSwitchRow(state, "磁盘", "extract-drives", "提取本地磁盘入口", func(c *config.Config) bool { return c.Extract.Drives },
						func(c *config.Config, on bool) { c.Extract.Drives = on }),
					configSwitchRow(state, "最近使用", "extract-recent", "提取最近使用的文件", func(c *config.Config) bool { return c.Extract.Recent },
						func(c *config.Config, on bool) { c.Extract.Recent = on }),
					configSwitchRow(state, "Office", "extract-office", "提取 Office 最近文档", func(c *config.Config) bool { return c.Extract.Office },
						func(c *config.Config, on bool) { c.Extract.Office = on }),
				},
			},
			ui.FormSection{
				Title: "操作",
				Children: []core.Node{
					ui.FormRow{
						Title:   "清理并重建",
						Detail:  "按当前配置重新生成快速跳转所需的文件",
						OnPress: state.rebuild,
						TestID:  "rebuild-row",
					},
					ui.FormRow{
						Title:  "复制浏览器扩展目录",
						Detail: state.extensionDir,
						TestID: "copy-extension-row",
						OnPress: func() {
							if state.extensionDir == "" {
								state.status.Set("未找到随应用分发的浏览器扩展目录")
								return
							}
							state.app.SetClipboard(state.extensionDir)
							state.status.Set("已复制浏览器扩展目录")
						},
					},
					ui.FormRow{
						Title:   "重新注册浏览器桥接",
						Detail:  "写入当前用户下 Edge 与 Chrome 的 Native Messaging Host 注册",
						OnPress: state.reconnectBrowserBridge,
						TestID:  "register-bridge-row",
					},
					ui.FormRow{
						Title:  "移除浏览器桥接注册",
						Detail: "删除当前用户下 Edge 与 Chrome 的 Native Messaging Host 注册、清单和临时标签页数据",
						OnPress: func() {
							state.cleanupOpen.Set(true)
						},
						TestID: "remove-bridge-row",
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, Gap: 10},
				Children: []core.Node{
					ui.Button{
						Text:    "恢复默认值",
						Variant: ui.ButtonSecondary,
						Flex:    1,
						TestID:  "restore-defaults",
						OnPress: func() {
							state.config.Set(*config.Default())
							state.status.Set("已填入默认值，点击保存后生效")
						},
					},
					ui.Button{
						Text:    "保存并应用",
						Variant: ui.ButtonPrimary,
						Flex:    1,
						TestID:  "save-config",
						OnPress: state.saveConfig,
					},
				},
			},
			core.Text{
				Content:   "配置保存在用户配置目录。配置文件中的手工修改需要重启后生效。",
				Style:     core.Style{FontSize: 11.5},
				StyleFunc: ui.Colored(colors.Muted),
			},
		},
	}
}

func configSwitchRow(
	state *state,
	title string,
	testID string,
	detail string,
	get func(*config.Config) bool,
	set func(*config.Config, bool),
) ui.FormRow {
	return ui.FormRow{
		Title:  title,
		Detail: detail,
		Control: ui.Switch{
			Checked:  func() bool { cfg := state.config.Get(); return get(&cfg) },
			OnChange: func(on bool) { state.editConfig(func(c *config.Config) { set(c, on) }) },
			Label:    title,
			TestID:   testID,
		},
	}
}

func logsPage(cx *core.Scope, app *core.Scope, state *state) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "logs-page",
		Style:  core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), Gap: 10},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
				Children: []core.Node{
					core.Text{
						Content:   "实时运行日志",
						Style:     core.Style{FlexGrow: 1, FontSize: 15, FontWeight: ui.Semibold},
						StyleFunc: ui.Colored(colors.Text),
					},
					ui.Button{
						Text:    "复制日志",
						Variant: ui.ButtonSecondary,
						TestID:  "copy-logs",
						Disabled: func() bool {
							return len(state.logs.Get()) == 0
						},
						OnPress: func() {
							entries := state.logs.Get()
							if len(entries) == 0 {
								state.status.Set("当前没有可复制的日志")
								return
							}
							app.SetClipboard(formatLogEntries(entries))
							state.status.Set("已复制当前日志")
						},
					},
					ui.Button{
						Text:    "打开日志目录",
						Variant: ui.ButtonSecondary,
						TestID:  "open-logs-dir",
						OnPress: func() {
							dir, err := apppaths.LogDir()
							if err != nil || dir == "" {
								state.status.Set("本次运行未能写入日志文件")
								return
							}
							if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
								state.status.Set("本次运行未能写入日志文件")
								return
							}
							if err := openLocalPath(dir); err != nil {
								state.logCore(logbuf.Level("error"), "打开日志目录失败：%v", err)
								state.status.Set("打开日志目录失败")
							}
						},
					},
				},
			},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0),
					CornerRadius: ui.RadiusCard, Overflow: core.Hidden},
				StyleFunc: func() core.Style {
					return core.Style{Background: ui.Alpha(ui.ColorsOf(cx).Text(), 0.045)}
				},
				Children: []core.Node{ui.List{
					Count:         func() int { return len(state.logs.Get()) },
					Key:           func(index int) any { return state.logs.Get()[index].Seq },
					EstimatedSize: 58,
					Gap:           2,
					Label:         "VRTX 实时日志",
					Empty: core.Text{
						Content:   "当前还没有日志",
						Style:     core.Style{FontSize: 13},
						StyleFunc: ui.Colored(colors.Muted),
					},
					RowLabel: func(index int) string {
						entries := state.logs.Get()
						if index < 0 || index >= len(entries) {
							return ""
						}
						return strings.ToUpper(string(entries[index].Level)) + " " + entries[index].Msg
					},
					Row: func(cx *core.Scope, row core.ListRow) core.Node {
						entry := func() logbuf.Entry {
							entries := state.logs.Get()
							index := row.Index()
							if index < 0 || index >= len(entries) {
								return logbuf.Entry{}
							}
							return entries[index]
						}
						return ui.ListRow{
							Leading: core.View{
								Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4},
								StyleFunc: func() core.Style {
									return core.Style{Background: logLevelColor(cx, entry().Level)}
								},
							},
							TitleFunc: func() string {
								item := entry()
								return fmt.Sprintf("%s  %s", strings.ToUpper(string(item.Level)), item.Time.Format("15:04:05"))
							},
							SubtitleFunc: func() string { return entry().Msg },
							Style:        core.Style{MinHeight: core.Pt(52)},
						}
					},
				}},
			},
			core.Text{
				ContentFunc: func() string {
					return "显示最近 " + strconv.Itoa(len(state.logs.Get())) + " 条，完整历史保存在日志目录。"
				},
				Style:     core.Style{FontSize: 11.5},
				StyleFunc: ui.Colored(colors.Muted),
			},
		},
	}
}

func logLevelColor(cx *core.Scope, level logbuf.Level) core.Color {
	colors := ui.ColorsOf(cx)
	switch level {
	case levelWarn:
		return colors.Warn()
	case levelError, levelFatal:
		return colors.Danger()
	case levelInfo:
		return colors.Info()
	default:
		return colors.Muted()
	}
}
