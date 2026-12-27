package ui

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"

	"vrtx/internal/appinfo"
	"vrtx/internal/logbuf"
)

func updateSection(state *state) ui.FormSection {
	return ui.FormSection{
		Title:  "更新",
		Footer: "NSGo 安装版会验证更新清单和安装包签名；便携版不执行原地更新。",
		Children: []core.Node{
			ui.FormRow{
				Title:      "当前版本",
				DetailFunc: func() string { return updateCapabilityDetail(state) },
				Value:      func() string { return "v" + appinfo.ResolvedVersion() },
			},
			core.Show{
				When: func() bool { return state.updateShowingAvailable() },
				Then: func(*core.Scope) core.Node {
					return ui.FormRow{
						TitleFunc:  state.updateAvailableTitle,
						DetailFunc: state.updateAvailableDetail,
						Control:    updateActions(state),
					}
				},
			},
			core.Show{
				When: func() bool {
					phase := updater.Status(state.app).Phase
					return phase == updater.PhaseDownloading || phase == updater.PhaseInstalling
				},
				Then: func(*core.Scope) core.Node {
					return ui.FormRow{
						TitleFunc: state.updateProgressText,
						Below: ui.Progress{
							Value: func() float32 {
								return float32(updater.Status(state.app).Fraction() * 100)
							},
							Indeterminate: func() bool {
								status := updater.Status(state.app)
								return status.Phase == updater.PhaseInstalling ||
									(status.Phase == updater.PhaseDownloading && status.Total <= 0)
							},
							Label: "更新进度",
							Style: core.Style{Width: core.Pct(100), Margin: core.Edges{Top: 4}},
						},
					}
				},
			},
			ui.FormRow{
				Title:      "检查更新",
				DetailFunc: state.updateStatusText,
				Control: ui.Button{
					Text:     "检查更新",
					Variant:  ui.ButtonSecondary,
					Busy:     state.updateFinding.Get,
					Disabled: state.updateCheckDisabled,
					OnPress:  state.checkForUpdates,
					TestID:   "check-for-updates",
				},
			},
			ui.FormRow{
				Title:  "自动检查更新",
				Detail: "启动和恢复前台时按设定间隔检查，发现新版本后通知",
				Control: ui.Switch{
					Checked: func() bool { return updater.Status(state.app).AutomaticChecks },
					OnChange: func(on bool) {
						updater.SetAutomaticChecks(state.app, on)
						if on {
							state.updateNotice.Set("")
							state.logCore(logbuf.Level("info"), "已开启自动检查更新")
						} else {
							state.logCore(logbuf.Level("info"), "已关闭自动检查更新")
						}
					},
					Disabled: func() bool { return !updateChecksSupported(updater.CapabilityOf(state.app)) },
					Label:    "自动检查更新",
				},
			},
			ui.FormRow{
				Title:  "自动下载并在退出时安装",
				Detail: "仅适用于可原地更新的 NSGo 安装版",
				Control: ui.Switch{
					Checked: func() bool { return updater.Status(state.app).AutomaticDownloads },
					OnChange: func(on bool) {
						updater.SetAutomaticDownloads(state.app, on)
						if on {
							state.logCore(logbuf.Level("info"), "已开启自动下载并在退出时安装更新")
						} else {
							state.logCore(logbuf.Level("info"), "已关闭自动下载更新")
						}
					},
					Disabled: func() bool {
						return updater.CapabilityOf(state.app).Managed != updater.ManagedSelf
					},
					Label: "自动下载并在退出时安装",
				},
			},
		},
	}
}

func updateChecksSupported(capability updater.Capability) bool {
	return capability.Managed == updater.ManagedSelf || capability.Managed == updater.ManagedPage
}

func updateCapabilityDetail(state *state) string {
	capability := updater.CapabilityOf(state.app)
	switch capability.Managed {
	case updater.ManagedSelf:
		return "NSGo 安装版，可验证并安装签名更新"
	case updater.ManagedPage:
		if capability.Origin.Kind == updater.OriginPortable {
			return "便携版不执行原地更新，发现新版本后打开下载页"
		}
		return "当前副本无法原地更新，发现新版本后打开下载页"
	case updater.ManagedDevelopment:
		return "开发构建不会自动更新"
	case updater.ManagedChannel:
		return "当前版本由分发渠道更新"
	case updater.ManagedStore:
		if capability.Store != "" {
			return "当前版本由 " + capability.Store + " 更新"
		}
		return "当前版本由系统商店更新"
	default:
		return "当前副本没有可用的更新来源"
	}
}

func (s *state) updateCheckDisabled() bool {
	if !updateChecksSupported(updater.CapabilityOf(s.app)) || s.updateFinding.Get() {
		return true
	}
	return updateOperationActive(s)
}

func updateOperationActive(s *state) bool {
	phase := updater.Status(s.app).Phase
	return phase == updater.PhaseDownloading || phase == updater.PhaseInstalling
}

func (s *state) updateShowingAvailable() bool {
	status := updater.Status(s.app)
	if status.Phase == updater.PhaseDownloading || status.Phase == updater.PhaseInstalling {
		return false
	}
	return status.Available.Version != "" || status.Phase == updater.PhaseReady
}

func (s *state) updateAvailableTitle() string {
	status := updater.Status(s.app)
	if status.Available.Version != "" {
		return "发现新版本 v" + status.Available.Version
	}
	if status.Phase == updater.PhaseReady {
		return "更新已下载"
	}
	return ""
}

func (s *state) updateAvailableDetail() string {
	status := updater.Status(s.app)
	if status.Phase == updater.PhaseReady {
		return "可立即安装并重启，或在退出 VRTX 后由安装程序完成更新"
	}
	if !status.Available.Published.IsZero() {
		return "发布于 " + status.Available.Published.Local().Format("2006-01-02")
	}
	return "已发现可用更新"
}

func (s *state) updateStatusText() string {
	status := updater.Status(s.app)
	if s.updateFinding.Get() {
		return "正在检查更新…"
	}
	switch status.Phase {
	case updater.PhaseDownloading, updater.PhaseInstalling:
		return s.updateProgressText()
	case updater.PhaseReady:
		return "更新已下载，可以安装并重启"
	}
	if notice := s.updateNotice.Get(); notice != "" {
		return notice
	}
	if status.Available.Version != "" {
		return "发现新版本 v" + status.Available.Version
	}
	if status.LastCheck.IsZero() {
		return "尚未检查更新"
	}
	return "上次检查：" + status.LastCheck.Local().Format("2006-01-02 15:04") + "，当前已是最新版本"
}

func (s *state) updateProgressText() string {
	status := updater.Status(s.app)
	switch status.Phase {
	case updater.PhaseDownloading:
		if status.Total > 0 {
			return fmt.Sprintf("正在下载更新 %.0f%%（%s / %s）",
				status.Fraction()*100, formatUpdateBytes(status.Loaded), formatUpdateBytes(status.Total))
		}
		return "正在下载更新…"
	case updater.PhaseInstalling:
		return "正在准备安装更新…"
	case updater.PhaseReady:
		return "更新已下载，可以安装"
	default:
		return "当前没有正在进行的更新"
	}
}

func formatUpdateBytes(value int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
	)
	switch {
	case value >= mib:
		return fmt.Sprintf("%.1f MiB", float64(value)/mib)
	case value >= kib:
		return fmt.Sprintf("%.0f KiB", float64(value)/kib)
	default:
		return fmt.Sprintf("%d B", value)
	}
}

func updateActions(state *state) core.Node {
	releasePage := func() core.Node {
		return core.Show{
			When: func() bool { return updater.Status(state.app).Available.Page != "" },
			Then: func(*core.Scope) core.Node {
				return ui.Button{
					Text:    "发布说明",
					Variant: ui.ButtonGhost,
					OnPress: state.openUpdateReleasePage,
				}
			},
		}
	}
	primary := core.Show{
		When: func() bool { return updater.Status(state.app).Phase == updater.PhaseReady },
		Then: func(*core.Scope) core.Node {
			return ui.Button{
				Text:    "安装并重启",
				Variant: ui.ButtonPrimary,
				OnPress: state.installUpdate,
				TestID:  "install-update",
			}
		},
		Else: func(*core.Scope) core.Node {
			return core.Show{
				When: func() bool {
					return updater.CapabilityOf(state.app).Managed == updater.ManagedSelf
				},
				Then: func(*core.Scope) core.Node {
					return ui.Button{
						Text:     "下载更新",
						Variant:  ui.ButtonPrimary,
						Busy:     state.updateFinding.Get,
						Disabled: func() bool { return updateOperationActive(state) },
						OnPress:  state.downloadAvailableUpdate,
						TestID:   "download-update",
					}
				},
				Else: func(*core.Scope) core.Node {
					return ui.Button{
						Text:    "打开下载页",
						Variant: ui.ButtonPrimary,
						OnPress: state.openUpdateReleasePage,
						TestID:  "open-update-page",
					}
				},
			}
		},
	}
	return core.View{
		Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
		Children: []core.Node{releasePage(), primary},
	}
}

func (s *state) checkForUpdates() {
	if s.updateFinding.Get() || !updateChecksSupported(updater.CapabilityOf(s.app)) {
		return
	}
	s.findUpdate(func(found updater.Update) {
		if found.Found() && found.Size > 0 && updater.Status(s.app).AutomaticDownloads {
			s.startUpdateDownload(found)
		}
	})
}

func (s *state) downloadAvailableUpdate() {
	if s.updateFinding.Get() || updateOperationActive(s) {
		return
	}
	s.findUpdate(func(found updater.Update) {
		if !found.Found() {
			return
		}
		if found.Size <= 0 {
			s.openUpdatePage(found)
			return
		}
		s.startUpdateDownload(found)
	})
}

func (s *state) findUpdate(done func(updater.Update)) {
	s.updateNotice.Set("")
	s.updateFinding.Set(true)
	updater.Find(s.app, false, func(found updater.Update) {
		s.updateFinding.Set(false)
		if found.Err != nil {
			s.logCore(logbuf.Level("warn"), "检查更新失败：%v", found.Err)
			s.updateNotice.Set("检查更新失败，请查看日志")
			return
		}
		if done != nil {
			done(found)
		}
	})
}

func (s *state) startUpdateDownload(found updater.Update) {
	s.updateNotice.Set("")
	updater.Download(s.app, found, func(err error) {
		if err != nil {
			s.logCore(logbuf.Level("warn"), "下载更新失败：%v", err)
			s.updateNotice.Set("下载更新失败，请查看日志")
			return
		}
		s.installPending.Store(true)
		updater.InstallOnQuit(s.app)
	})
}

func (s *state) installUpdate() {
	if updater.Status(s.app).Phase != updater.PhaseReady {
		s.updateNotice.Set("更新尚未下载完成")
		return
	}
	s.updateNotice.Set("")
	s.installPending.Store(true)
	updater.Install(s.app, func(err error) {
		if err != nil {
			s.logCore(logbuf.Level("warn"), "安装更新失败：%v", err)
			s.updateNotice.Set("安装更新失败，请查看日志")
		}
	})
}

func (s *state) openUpdateReleasePage() {
	page := updater.Status(s.app).Available.Page
	if page == "" {
		s.updateNotice.Set("当前更新没有提供发布页面")
		return
	}
	s.app.OpenURL(page, func(ok bool) {
		if !ok {
			s.updateNotice.Set("无法打开更新下载页面")
		}
	})
}

func (s *state) openUpdatePage(found updater.Update) {
	page := found.Page
	if page == "" {
		page = updater.Status(s.app).Available.Page
	}
	if page == "" {
		s.updateNotice.Set("当前副本无法自动更新，但更新没有提供下载页面")
		return
	}
	s.app.OpenURL(page, func(ok bool) {
		if !ok {
			s.updateNotice.Set("无法打开更新下载页面")
		}
	})
}
