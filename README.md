# VRTX（涡流）

VRTX 是面向 Windows 的常驻快速启动与窗口跳转工具。连按两次 Ctrl，或按 `Ctrl+Alt+Win+V`，即可在一个搜索框里找到已打开的窗口、Chrome / Edge 标签页、软件快捷方式和浏览器书签。它常驻系统托盘，支持跨虚拟桌面切换、中文拼音搜索和权限降级启动。

演示视频：<https://my.feishu.cn/wiki/GP5nwfQhfiYTwpkIvuycWAdznuZ>

## 功能

- **统一搜索**：窗口、Chrome / Edge 标签页、软件快捷方式与浏览器书签同时参与检索。
- **中文拼音**：支持首字母与全拼模糊匹配，输入 `zqpt` 或 `zhengqipt` 都能找到“蒸汽平台”。
- **WindowJump 浮层**：搜索框出现在鼠标所在显示器，窗口切换会跟随到目标虚拟桌面。
- **权限降级**：VRTX 以管理员权限运行，普通软件通过桌面 Shell 以当前用户的普通令牌启动，只有管理员软件模式触发 UAC。
- **自动维护**：书签与快捷方式按监控间隔重建。

## 安装

在 PowerShell 中执行：

```powershell
irm https://github.com/Jy-EggRoll/vrtx/releases/latest/download/install.ps1 | iex
```

安装指定版本时，先设置 `$env:VRTX_VERSION = '<版本号>'`，再执行同一命令。也可以从 [GitHub Releases](https://github.com/Jy-EggRoll/vrtx/releases/latest) 下载 `vrtx-<版本>-windows-x64-setup.exe` 或 `vrtx-<版本>-windows-arm64-setup.exe`。安装版支持在设置页检查并安装经签名验证的更新。

便携版从 [GitHub Releases](https://github.com/Jy-EggRoll/vrtx/releases/latest) 下载 `vrtx-windows-amd64.zip` 或 `vrtx-windows-arm64.zip`，解压到可写目录后运行 `VRTX.exe`，默认打开设置界面并启动后台核心，关闭设置窗口不影响核心；开启开机自启后，登录时直接启动后台核心。便携版不自动更新，设置页发现新版本时会打开下载页。ARM64 包中的 AutoHotkey 与拼音组件仍是 x64 版本，依赖 Windows 的 x64 转译层运行。

## 使用

在 250ms 内连按两次 Ctrl，或按 `Ctrl+Alt+Win+V`，唤出搜索框。

| 输入                  | 搜索范围                                                     |
| --------------------- | ------------------------------------------------------------ |
| 无前缀                | 窗口与标签页；两者均无结果时改为搜索软件与书签               |
| `s ` / 后缀 ` s`      | 软件快捷方式                                                 |
| `b ` / 后缀 ` b`      | 浏览器书签                                                   |
| `t ` / 后缀 ` t`      | 仅浏览器标签页                                               |
| `as ` / 后缀 ` as`    | 管理员软件                                                   |

按 `Enter` 激活选中项，按 `Delete` 关闭选中的窗口或标签页，按 `Up`、`Down` 移动选择，按 `Escape` 退出并恢复之前的活动窗口。

需要标签页搜索时，在 Edge 的 `edge://extensions` 或 Chrome 的 `chrome://extensions` 开启开发者模式，加载 VRTX 目录中的 `browser-extension` 文件夹；设置页可以复制该目录路径。扩展文件更新后需要在扩展管理页重新加载。

## 配置

设置页可以调整提取类别、监控开关与轮询间隔、日志级别、开机自启，并执行清理重建。配置文件位于 `%APPDATA%\dev.eggroll.vrtx\vrtx.json`，首次启动时自动生成；直接编辑该文件后需重启核心进程生效。

| 字段               | 说明                                                       |
| ------------------ | ---------------------------------------------------------- |
| `interval_seconds` | 监控轮询间隔，范围 1–3600 秒，默认 1                       |
| `watch`            | 监控总开关，默认开启                                       |
| `ahk`              | 启动时拉起 AutoHotkey 搜索浮层，默认开启                   |
| `log_level`        | `trace`、`debug`、`info`、`warn`、`error`，默认 `info`     |
| `extract.*`        | 书签、软件、系统位置、盘符、最近文件与 Office 最近文件的开关 |

## 许可证

GPLv3
