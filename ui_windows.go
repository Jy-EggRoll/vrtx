//go:build windows

package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

const (
	pageSettings = "settings"
	pageLogs     = "logs"
)

type appState struct {
	app           *core.Scope
	page          *core.Signal[string]
	logs          *core.Signal[[]logEntry]
	logActive     atomic.Bool
	status        *core.Signal[string]
	autoStart     *core.Signal[bool]
	config        *core.Signal[Config]
	cleanupOpen   *core.Signal[bool]
	extensionDir  string
	updateFinding *core.Signal[bool]
	updateNotice  *core.Signal[string]
}

func newAppState(app *core.Scope) *appState {
	entries := ring.snapshot()
	reverseLogEntries(entries)
	extensionDir, _ := resourceDirectory("browser-extension")
	return &appState{
		app:           app,
		page:          core.NewSignal(app, pageSettings),
		logs:          core.NewSignalFunc(app, entries, nil),
		status:        core.NewSignal(app, ""),
		autoStart:     core.NewSignal(app, detectAutoStart() == autostartOn),
		config:        core.NewSignal(app, *current()),
		cleanupOpen:   core.NewSignal(app, false),
		extensionDir:  extensionDir,
		updateFinding: core.NewSignal(app, false),
		updateNotice:  core.NewSignal(app, ""),
	}
}

func reverseLogEntries(entries []logEntry) {
	for left, right := 0, len(entries)-1; left < right; left, right = left+1, right-1 {
		entries[left], entries[right] = entries[right], entries[left]
	}
}

func (s *appState) startLogUpdates(ctx context.Context) {
	ch, unsubscribe := ring.subscribe()
	limit := ring.size
	go func() {
		defer unsubscribe()
		for {
			select {
			case <-ctx.Done():
				return
			case entry := <-ch:
				if !s.logActive.Load() {
					continue
				}
				s.app.Post(func() {
					if !s.logActive.Load() {
						return
					}
					currentEntries := s.logs.Get()
					next, changed := prependLogEntry(currentEntries, entry, limit)
					if changed {
						s.logs.Set(next)
					}
				})
			}
		}
	}()
}

// syncLogActivity 只在日志页实际可见时启用实时更新；重新显示时先从 Ring Buffer
// 同步快照，避免隐藏或停留在设置页期间产生的日志丢失。
func (s *appState) syncLogActivity(app *core.Scope) {
	active := s.page.Get() == pageLogs
	if active {
		if window := desktop.MainWindow(app); window != nil {
			active = window.Visible()
		} else {
			active = false
		}
	}
	if s.logActive.Swap(active) == active {
		return
	}
	if active {
		s.reloadLogs()
	}
}

func (s *appState) reloadLogs() {
	entries := ring.snapshot()
	reverseLogEntries(entries)
	s.logs.Set(entries)
}

// prependLogEntry 将新日志插入列表顶部；快照已包含或更旧的条目直接忽略。
func prependLogEntry(entries []logEntry, entry logEntry, limit int) ([]logEntry, bool) {
	if len(entries) > 0 && entry.Seq <= entries[0].Seq {
		return entries, false
	}
	next := make([]logEntry, 0, min(limit, len(entries)+1))
	next = append(next, entry)
	if remaining := limit - 1; remaining > 0 {
		next = append(next, entries[:min(len(entries), remaining)]...)
	}
	return next, true
}

func (s *appState) openPage(app *core.Scope, page string) {
	s.page.Set(page)
	if window := desktop.MainWindow(app); window != nil {
		window.Show()
		window.Focus()
	}
}

func (s *appState) toggleAutoStart(app *core.Scope) {
	next := !s.autoStart.Get()
	s.status.Set("正在更新开机自启动设置…")
	go func() {
		err := setAutoStart(next)
		app.Post(func() {
			if err != nil {
				logError("更新开机自启动失败：%v", err)
				s.status.Set("更新开机自启动失败，请查看日志")
				return
			}
			s.autoStart.Set(next)
			if next {
				s.status.Set("已开启开机自动启动")
				logInfo("已开启开机自动启动")
			} else {
				s.status.Set("已关闭开机自动启动")
				logInfo("已关闭开机自动启动")
			}
		})
	}()
}

func (s *appState) updateConfig(change func(*Config)) {
	next := s.config.Get()
	change(&next)
	s.config.Set(next)
}

func (s *appState) saveConfig() {
	next := s.config.Get()
	if err := updateConfig(&next); err != nil {
		s.config.Set(*current())
		logError("保存设置失败（本次运行仍已应用）：%v", err)
		s.status.Set("设置已在本次运行生效，但保存失败，请查看日志")
		return
	}
	s.config.Set(*current())
	s.status.Set("设置已保存并生效")
	logInfo("设置已保存并应用")
}

func (s *appState) removeBrowserBridge() {
	s.status.Set("正在移除浏览器桥接注册…")
	go func() {
		err := prepareBrowserBridgeRemoval()
		s.app.Post(func() {
			if err != nil {
				logError("移除浏览器桥接注册失败：%v", err)
				s.status.Set("移除浏览器桥接注册失败，请查看日志")
				return
			}
			logInfo("已移除浏览器桥接注册和临时标签页数据")
			s.status.Set("已移除浏览器桥接注册；请在 edge://extensions 或 chrome://extensions 中移除 VRTX Browser Tabs")
		})
	}()
}

func (s *appState) reconnectBrowserBridge() {
	s.status.Set("正在注册浏览器桥接…")
	go func() {
		err := registerBrowserBridge()
		s.app.Post(func() {
			if err != nil {
				logWarn("%v", err)
				s.status.Set("注册浏览器桥接失败，请查看日志")
				return
			}
			logInfo("已重新注册浏览器桥接")
			s.status.Set("已注册浏览器桥接；请在 Edge 的扩展页重新加载 VRTX Browser Tabs")
		})
	}()
}

func rootView(cx *core.Scope, app *core.Scope, state *appState) core.Node {
	return core.View{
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
						ContentFunc: state.status.Get,
						Style:       core.Style{FlexGrow: 1, FontSize: 12},
						StyleFunc:   ui.Colored(ui.ColorsOf(cx).Muted),
					},
					core.Text{
						ContentFunc: func() string { return "v" + Version },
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

func navButton(_ *core.Scope, state *appState, target, label string) core.Node {
	build := func(variant ui.ButtonVariant) core.Node {
		return ui.Button{
			Text:     label,
			Variant:  variant,
			OnPress:  func() { state.page.Set(target) },
			Disabled: nil,
		}
	}
	return core.Show{
		When: func() bool { return state.page.Get() == target },
		Then: func(*core.Scope) core.Node { return build(ui.ButtonTinted) },
		Else: func(*core.Scope) core.Node { return build(ui.ButtonGhost) },
	}
}

func settingsPage(cx *core.Scope, app *core.Scope, state *appState) core.Node {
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
							OnChange: func(on bool) { state.updateConfig(func(c *Config) { c.Watch = on }) },
							Label:    "监控模式",
						},
					},
					ui.FormRow{
						Title:  "轮询间隔",
						Detail: "单位为秒，范围 1 到 3600",
						Control: ui.NumberInput{
							Value: func() float64 { return float64(state.config.Get().IntervalSeconds) },
							OnChange: func(value float64) {
								state.updateConfig(func(c *Config) { c.IntervalSeconds = int(math.Round(value)) })
							},
							Min:   minIntervalSeconds,
							Max:   maxIntervalSeconds,
							Step:  1,
							Label: "轮询间隔",
							Style: core.Style{Width: core.Pt(112)},
						},
					},
					ui.FormRow{
						Title:  "快速跳转",
						Detail: "下次启动时加载 AutoHotkey 搜索浮层",
						Control: ui.Switch{
							Checked:  func() bool { return state.config.Get().AHK },
							OnChange: func(on bool) { state.updateConfig(func(c *Config) { c.AHK = on }) },
							Label:    "快速跳转",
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
								state.updateConfig(func(c *Config) { c.LogLevel = level })
							},
							Label: "日志级别",
							Style: core.Style{Width: core.Pt(126)},
						},
					},
					ui.FormRow{
						Title:  "开机自动启动",
						Detail: "以管理员权限静默运行，并允许电池供电时启动",
						Control: ui.Switch{
							Checked:  state.autoStart.Get,
							OnChange: func(bool) { state.toggleAutoStart(app) },
							Label:    "开机自动启动",
						},
					},
				},
			},
			updateSection(state),
			ui.FormSection{
				Title:  "提取内容",
				Footer: "设置保存后立即应用；停用类别时已有结果会保留到下次清理重建。",
				Children: []core.Node{
					configSwitchRow(state, "书签", "提取浏览器书签文件夹中的条目", func(c *Config) bool { return c.Extract.Bookmarks },
						func(c *Config, on bool) { c.Extract.Bookmarks = on }),
					configSwitchRow(state, "软件", "提取开始菜单中的应用程序快捷方式", func(c *Config) bool { return c.Extract.Software },
						func(c *Config, on bool) { c.Extract.Software = on }),
					configSwitchRow(state, "系统工具", "提取 Windows 系统工具", func(c *Config) bool { return c.Extract.System },
						func(c *Config, on bool) { c.Extract.System = on }),
					configSwitchRow(state, "磁盘", "提取本地磁盘入口", func(c *Config) bool { return c.Extract.Drives },
						func(c *Config, on bool) { c.Extract.Drives = on }),
					configSwitchRow(state, "最近使用", "提取最近使用的文件", func(c *Config) bool { return c.Extract.Recent },
						func(c *Config, on bool) { c.Extract.Recent = on }),
					configSwitchRow(state, "Office", "提取 Office 最近文档", func(c *Config) bool { return c.Extract.Office },
						func(c *Config, on bool) { c.Extract.Office = on }),
				},
			},
			ui.FormSection{
				Title: "操作",
				Children: []core.Node{
					ui.FormRow{
						Title:  "清理并重建",
						Detail: "按当前配置重新生成快速跳转所需的文件",
						OnPress: func() {
							state.status.Set("正在清理并重建…")
							go func() {
								cleanAndRebuild()
								app.Post(func() { state.status.Set("清理并重建完成") })
							}()
						},
					},
					ui.FormRow{
						Title:  "复制浏览器扩展目录",
						Detail: state.extensionDir,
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
						Title:  "重新注册浏览器桥接",
						Detail: "写入当前用户下 Edge 与 Chrome 的 Native Messaging Host 注册",
						OnPress: func() {
							state.reconnectBrowserBridge()
						},
					},
					ui.FormRow{
						Title:  "移除浏览器桥接注册",
						Detail: "删除当前用户下 Edge 与 Chrome 的 Native Messaging Host 注册、清单和临时标签页数据",
						OnPress: func() {
							state.cleanupOpen.Set(true)
						},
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
						OnPress: func() {
							state.config.Set(*defaultConfig())
							state.status.Set("已填入默认值，点击保存后生效")
						},
					},
					ui.Button{
						Text:    "保存并应用",
						Variant: ui.ButtonPrimary,
						Flex:    1,
						OnPress: state.saveConfig,
					},
				},
			},
			core.Text{
				Content:   "配置保存在 NSGo 分配的用户配置目录。配置文件中的手工修改需要重启后生效。",
				Style:     core.Style{FontSize: 11.5},
				StyleFunc: ui.Colored(colors.Muted),
			},
		},
	}
}

func configSwitchRow(
	state *appState,
	title string,
	detail string,
	get func(*Config) bool,
	set func(*Config, bool),
) ui.FormRow {
	return ui.FormRow{
		Title:  title,
		Detail: detail,
		Control: ui.Switch{
			Checked:  func() bool { cfg := state.config.Get(); return get(&cfg) },
			OnChange: func(on bool) { state.updateConfig(func(c *Config) { set(c, on) }) },
			Label:    title,
		},
	}
}

func formatLogEntries(entries []logEntry) string {
	lines := make([]string, 0, len(entries))
	for _, entry := range entries {
		lines = append(lines, fmt.Sprintf("%s  %s  %s",
			strings.ToUpper(string(entry.Level)), entry.Time.Format("2006-01-02 15:04:05"), entry.Msg))
	}
	return strings.Join(lines, "\r\n")
}

func logsPage(cx *core.Scope, app *core.Scope, state *appState) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), Gap: 10},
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
						OnPress: func() {
							if logFilePath == "" {
								state.status.Set("本次运行未能写入日志文件")
								return
							}
							if err := openLocalPath(filepath.Dir(logFilePath)); err != nil {
								logError("打开日志目录失败：%v", err)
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
						entry := func() logEntry {
							entries := state.logs.Get()
							index := row.Index()
							if index < 0 || index >= len(entries) {
								return logEntry{}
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

func logLevelColor(cx *core.Scope, level logLevel) core.Color {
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
