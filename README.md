# VRTX（涡流）

VRTX 是面向 Windows 的常驻快速启动与窗口跳转工具。连按两次 Ctrl，或按 `Ctrl+Alt+Win+V`，即可在一个搜索框里找到已打开的窗口、Chrome / Edge 标签页、软件快捷方式和浏览器书签。它常驻系统托盘，以较小的资源占用提供跨虚拟桌面的窗口切换、中文拼音搜索和权限降级启动。

演示视频：<https://my.feishu.cn/wiki/GP5nwfQhfiYTwpkIvuycWAdznuZ>

## 初衷

Everything 让文件检索变得几乎瞬时，但已经打开的窗口和浏览器收藏夹里的链接仍散落在各自的界面里；PowerToys Run、uTools 等启动器则往往需要整套框架或常驻服务，中文拼音与书签通常还要依赖额外插件或配置。

VRTX 最早想做的，是给 Everything 补上一批能被索引的“弹药”：把 Chrome / Edge 书签和软件入口提取成普通的 `.url`、`.lnk` 文件，集中放到 `%TEMP%\dev.eggroll.vrtx`。Everything 只需照常按文件名检索，就能找到书签和软件。后来，窗口跳转、浏览器标签页和中文拼音搜索陆续补齐，VRTX 自身形成了完整的启动与跳转流程，但“入口即文件”仍然是最基本的设计：生成的文件可以被任何文件工具读取，VRTX 不把入口锁在自己的私有索引里。

## 功能

- **统一搜索**：窗口、Chrome / Edge 标签页、开始菜单与 Windows Apps 快捷方式、Chrome / Edge 书签同时参与检索。
- **中文拼音**：支持首字母与全拼模糊匹配，输入 `zqpt` 或 `zhengqipt` 都能找到“蒸汽平台”。
- **WindowJump 浮层**：搜索框出现在鼠标所在显示器，按该屏缩放比例渲染；窗口切换会跟随到目标虚拟桌面。
- **权限降级**：VRTX 以管理员权限运行，普通软件通过桌面 Shell 以当前用户的普通令牌启动；只有管理员软件模式触发 UAC。
- **自动维护**：书签和快捷方式按监控间隔重建，停用某个类别时保留已有输出。
- **原生界面**：核心常驻 Windows 原生托盘；设置页、日志页与 Mica 背景由按需启动的 NSGo 界面进程提供，关闭界面即退出并释放图形资源。安装版的签名自动更新在设置界面进程内完成。

## 安装

### 安装版

在 PowerShell 中执行：

```powershell
irm https://github.com/Jy-EggRoll/vrtx/releases/latest/download/install.ps1 | iex
```

安装指定版本时，先设置 `$env:VRTX_VERSION = '<版本号>'`，再执行同一命令。也可以从 [GitHub Releases](https://github.com/Jy-EggRoll/vrtx/releases/latest) 下载 `vrtx-<版本>-windows-x64-setup.exe` 或 `vrtx-<版本>-windows-arm64-setup.exe`。安装版支持在设置页检查并安装经签名验证的更新。

### 便携版

从 [GitHub Releases](https://github.com/Jy-EggRoll/vrtx/releases/latest) 下载 `vrtx-windows-amd64.zip` 或 `vrtx-windows-arm64.zip`，解压到可写目录后运行 `VRTX.exe`。便携版不执行原地自更新，设置页发现新版本时会打开下载页。

## 运行模式

同一个可执行文件按参数分为三种角色；核心进程不初始化 nsgo 窗口与渲染资源。

| 参数 | 角色 |
| --- | --- |
| 无参数或 `--core` | 核心进程：配置、提取与监控、浏览器桥接注册、快速跳转浮层、Windows 原生托盘、本地控制接口 |
| `--settings [--page=settings\|logs] [--check-updates]` | 设置界面进程：连接核心读写配置与日志，关闭窗口即退出 |
| `--cleanup-bridge` | 卸载维护：注销浏览器原生消息宿主并删除开机自启动任务 |

核心进程常驻托盘，左键打开设置页，右键菜单可以打开设置、查看日志、检查更新、切换开机自启动、重启或退出。核心已运行时再次运行 `VRTX.exe` 会打开设置界面。设置界面通过回环 HTTP 接口（随机端口与随机令牌，发现文件为 `%TEMP%\dev.eggroll.vrtx\core.json`）读取配置、切换自启动、清理重建、重新注册或移除浏览器桥接，并在日志页可见时按增量拉取运行日志。关闭设置窗口只结束界面进程，核心继续在托盘运行；界面里的操作会立即交给核心保存并应用。

更新检查与安装由设置界面进程负责：打开设置界面时按 nsgo 的 24 小时间隔自动检查，关闭界面会中断进行中的检查或下载。关闭设置界面前若已有下载完成的更新，核心会随界面一起退出，由安装程序完成更新。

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

### 浏览器标签页

VRTX 启动时会自动注册 Native Messaging Host，清单文件位于 `%LOCALAPPDATA%\dev.eggroll.vrtx\native-hosts\com.vrtx.tabs.json`。需要标签页搜索时，在 Edge 的 `edge://extensions` 或 Chrome 的 `chrome://extensions` 开启开发者模式，加载 VRTX 目录中的 `browser-extension` 文件夹；设置页可以复制该目录路径。扩展文件更新后，需要在扩展管理页重新加载。

## 配置

设置页可以调整提取类别、监控开关与轮询间隔、日志级别、开机自启，并执行清理重建。配置文件位于 `%APPDATA%\dev.eggroll.vrtx\vrtx.json`，首次启动时自动生成；直接编辑该文件后需重启核心进程生效。

| 字段               | 说明                                                       |
| ------------------ | ---------------------------------------------------------- |
| `interval_seconds` | 监控轮询间隔，范围 1–3600 秒，默认 1                       |
| `watch`            | 监控总开关，默认开启                                       |
| `ahk`              | 启动时拉起 AutoHotkey 搜索浮层，默认开启                   |
| `log_level`        | `trace`、`debug`、`info`、`warn`、`error`，默认 `info`     |
| `extract.*`        | 书签、软件、系统位置、盘符、最近文件与 Office 最近文件的开关 |

运行日志位于 `%LOCALAPPDATA%\dev.eggroll.vrtx\Logs\vrtx.log`，桥接程序日志为同目录的 `bridge.log`（超过 1 MiB 时轮转为 `bridge.log.1`），AutoHotkey 异常日志为同目录的 `ahk.log`。提取生成的 `.url` 与 `.lnk` 文件位于 `%TEMP%\dev.eggroll.vrtx`。旧版的 `%LOCALAPPDATA%\VRTX` 与 `%TEMP%\VRTX` 目录不再使用，也不会自动迁移；升级时请先卸载旧版再安装新版。唯一的例外是旧版放在 exe 同级的 `vrtx.json`：新位置还没有配置时，核心首次启动会读取它并写入 `%APPDATA%\dev.eggroll.vrtx\vrtx.json`。

设置页保存时，如果核心写盘失败，设置仍在本次运行生效，状态栏会提示保存失败；核心未连接或连接中断时，设置只写入本地配置文件，连接核心后生效；核心收到请求后拒绝保存属于业务错误，界面只显示错误，不会改写本地文件。

## 构建

```bash
task verify
task package
```

需要 Go 1.27.5、Node.js、Python 3、`goversioninfo` 与 [Task](https://taskfile.dev/)；NSGo CLI 通过 `go.mod` 固定版本。运行环境为 Windows 10 及以上，快捷方式提取依赖 PowerShell。`task package` 会生成 x64 / ARM64 安装包、便携压缩包和浏览器扩展；正式发布需要在 CI 中提供 `NSGO_UPDATES_KEY`。

ARM64 包中的 AutoHotkey 与拼音组件仍为 x64 版本，依赖 Windows 的 x64 转译层运行。

## 许可证

GPLv3
