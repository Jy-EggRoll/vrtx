# VRTX（涡流）

## 演示视频

<https://my.feishu.cn/wiki/GP5nwfQhfiYTwpkIvuycWAdznuZ>

## 介绍

现有的窗口跳转/快速启动工具普遍存在以下问题：

- **只能启动而不能跳转**：只能启动软件，无法在已打开的窗口间搜索、切换（事实上，当用户开启了几十个窗口时，这才是最有用的功能）
- **依附于其他工具**：PowerToys Run 需要安装整个 PowerToys 框架，uTools 需要常驻后台服务
- **内存占用高**：许多启动器动辄数百 MB
- **中文拼音支持差**：无法用 `zhongduan` 搜索"终端"，也无法用首字母 `zd` 模糊匹配
- **只能搜索特定软件**：仅索引开始菜单或固定目录，无法覆盖浏览器书签——而书签是现代系统中最重要的入口之一
- **不跟随系统主题色**：视觉割裂，且不够多彩

VRTX 是一个 Windows 常驻工具，以**极低资源占用**提供全局快速跳转能力：

- **Ctrl 双击**或 **Ctrl+Alt+Win+V** 唤出搜索框，即时搜索窗口、软件、书签
- 支持**中文拼音首字母**搜索
- **书签即文件**：浏览器书签直接提取为 `.url` 文件，数百个书签与软件统一检索
- 深浅色模式与系统强调色**自动适配**
- **权限降级启动**：VRTX 以管理员权限运行，但启动普通软件时自动恢复为用户令牌，避免权限扩散（很多启动器做不到这一点，比如以管理员权限启动 Everything，那么由其启动的所有软件都会被提权）

底层由 Go 业务代码负责资源提取、文件监控和 Chrome 桥接，NSGo 管理应用生命周期、托盘、原生设置与日志窗口，AutoHotkey 负责即时搜索浮层。

**核心特性**

- **WindowJump 快速跳转**：Ctrl 双击或 Ctrl+Alt+Win+V 唤出搜索框，支持窗口切换、软件启动、书签直达和 Chrome 标签页跳转，浮层跟随鼠标所在显示器并按该屏缩放渲染
- **中文拼音搜索**：拼音首字母 / 全拼模糊匹配，无需切换输入法
- **浏览器书签**：Chrome / Edge 书签递归提取为 `.url` 文件，数百个书签与软件统一检索
- **Windows 快捷方式**：开始菜单、Windows Apps、最近文件、系统位置、全部盘符
- **权限降级启动**：管理员进程中以普通令牌启动软件，杜绝权限扩散
- **NSGo 原生界面**：设置页和日志页由 NSGo 原生控件绘制，Windows 11 22H2 及以上使用系统 Mica 背景，不支持时自动回退为普通背景
- **系统托盘常驻**：单击打开设置，右键直达日志、更新检查、重启与退出
- **开机自启开关**：托盘菜单一键切换；会按当前路径重写失效的启动项，并取消任务计划程序默认的 72 小时执行时限
- **AutoHotkey 集成**：可选随主程序自动拉起 WindowJump 脚本（UAC 授权，主程序退出后自动跟随结束）；解释器以 `vrtxahk.exe` 之名随包分发，来源一目了然
- **Chrome 标签页与图标**：无界面 Manifest V3 扩展通过 Native Messaging 把标签页和 favicon 提供给 VRTX
- **NSGo 自动更新**：原生设置页可检查更新、查看下载进度并安装重启，NSGo 安装版会验证更新清单与安装包签名；多文件便携版只打开下载页，不原地替换文件

## 安装

### NSGo 安装版

在 PowerShell 中执行以下命令，脚本会识别 x64 或 ARM64，下载安装包与 `.sha256` 校验文件，验证 SHA-256 后静默安装：

```powershell
irm https://github.com/Jy-EggRoll/vrtx/releases/latest/download/install.ps1 | iex
```

安装指定版本时，将 `<版本号>` 替换为目标版本，再运行同一个脚本：

```powershell
$env:VRTX_VERSION = '<版本号>'
irm https://github.com/Jy-EggRoll/vrtx/releases/latest/download/install.ps1 | iex
```

也可以从 [GitHub Releases](https://github.com/Jy-EggRoll/vrtx/releases/latest) 手动下载对应的 `vrtx-<版本>-windows-x64-setup.exe` 或 `vrtx-<版本>-windows-arm64-setup.exe` 并运行。NSGo 安装版可在原生设置页中检查和安装签名更新。

### 便携版

从 [GitHub Releases](https://github.com/Jy-EggRoll/vrtx/releases/latest) 下载 `vrtx-windows-amd64.zip` 或 `vrtx-windows-arm64.zip`，解压到可写目录后启动 `VRTX.exe`。便携版不执行原地自更新；设置页发现新版本时会打开下载页。

## 快速开始

1. 运行 NSGo 安装包或解压便携包并启动 `VRTX.exe`，托盘区出现图标
2. 右键托盘图标 →「打开设置」，按需勾选提取类别
3. 右键托盘图标 →「查看日志」查看实时日志；输出目录中的快捷方式即刻可用
4. 如需标签页搜索，在设置页复制随应用分发的 Chrome 扩展目录，并在 Chrome 开发者模式中加载已解压扩展

**使用 WindowJump 快速跳转**（推荐）：

1. 连按两次 Ctrl 键（250ms 内）唤出搜索框，也可以按 Ctrl+Alt+Win+V
2. 输入关键词即时搜索：窗口、Chrome 标签页、软件、书签
3. 使用 `s `、`b `、`t `、`as ` 前缀单独搜索对应类别；也可以使用 ` s`、` b`、` t`、` as` 后缀
4. Enter 激活，Delete 关闭窗口或浏览器标签页，Escape 退出

## 为什么选择 VRTX

| 特性       | VRTX            | PowerToys Run  | uTools       | Everything                              | Listary       |
| ---------- | --------------- | -------------- | ------------ | --------------------------------------- | ------------- |
| 内存占用   | 几十 MB 量级    | 几百 MB 量级   | 几百 MB 量级 | 几十 MB 量级                            | 几百 MB 量级  |
| 书签搜索   | ✓ 文件级        | ✗              | 插件         | ✗                                       | ✗             |
| 中文拼音   | ✓ 首字母+全拼   | ✗              | 部分         | 1.5 已支持，但是首字母/全拼只能选择其一 | ✓ 首字母+全拼 |
| 权限降级   | ✓               | ✗              | ✗            | ✗                                       | ✗             |
| 主题自适应 | ✓ 深浅色+强调色 | ✓              | ✓            | ✗                                       | 需专业版      |
| 依赖框架   | 独立 Go+NSGo    | PowerToys 全套 | uTools 服务  | 独立                                    | C# 架构       |
| 窗口跳转   | ✓ 跨虚拟桌面    | ✓              | ✓            | ✗                                       | ✗             |

## WindowJump 快速跳转

WindowJump 是 VRTX 内置的快速跳转工具，通过 Ctrl 双击或 Ctrl+Alt+Win+V 全局热键唤出，提供窗口切换、软件启动、书签直达三种能力。

### 触发方式

**Ctrl 双击**：250ms 内连续按两次 Ctrl 键，弹出搜索框。

**Ctrl+Alt+Win+V**：同时按下 Ctrl、Alt、Win 三个修饰键与 V，效果与 Ctrl 双击相同，搜索框已打开时重新刷新列表并把光标放回输入框。

### 搜索模式

在搜索框中输入前缀切换模式：

| 前缀       | 模式       | 说明                                               |
| ---------- | ---------- | -------------------------------------------------- |
| （无前缀） | 窗口搜索   | 搜索当前所有已打开窗口；无结果时自动降级为软件搜索 |
| （无前缀） | 标签页     | 默认与窗口同时显示，使用 `t ` 或 ` t` 可单独搜索 |
| `s `       | 软件       | 搜索 VRTX 提取的开始菜单 / Windows Apps 快捷方式   |
| `b `       | 书签       | 搜索 VRTX 提取的浏览器书签                         |
| `t `       | 标签页     | 搜索 Chrome 当前标签页，输入后端为空时使用 ` t`     |
| `as `      | 管理员软件 | 以管理员权限（UAC）启动软件快捷方式                |

### 快捷键

| 按键          | 功能                                |
| ------------- | ----------------------------------- |
| `Enter`       | 激活选中窗口 / 启动快捷方式         |
| `Delete`      | 关闭选中的窗口或浏览器标签页        |
| `Up` / `Down` | 在结果列表中上下移动                |
| `Escape`      | 退出 WindowJump，恢复之前的活动窗口 |

### 中文拼音搜索

通过 IbPinyin DLL 实现，支持两种拼音匹配方式：

- **首字母匹配**：输入 `zqpt` 匹配"蒸汽平台"
- **全拼匹配**：输入 `zhengqipt` 同样匹配"蒸汽平台"

默认开启部分拼音匹配。

### 跨虚拟桌面

WindowJump 识别窗口所在的虚拟桌面编号，切换窗口时自动跳转到目标桌面，无需手动切换。

### 多显示器

搜索框出现在**鼠标指针所在的显示器**上，居中于该屏的工作区，不会压到任务栏。窗口、字号与列表图标都按该屏的缩放比例等比缩放，因此在 150% 或 200% 的屏幕上同样清晰，不会被系统拉伸变糊。

显示器的排列、分辨率或缩放比例发生变化后，下次唤出会按新的布局重新计算，无需重启。

### 权限降级机制

VRTX 以管理员权限运行（通过 UAC 启动 `vrtxahk.exe`），但启动普通软件时不会继承管理员权限。

原理：`UserRun` 函数通过 `Shell.Application` COM 接口与桌面 shell 通信，由桌面 shell 以当前用户的普通令牌执行 `ShellExecute`。这样启动的进程不会继承管理员权限，避免了"管理员进程拉起的子进程也是管理员"的权限扩散问题。

- 普通软件（`s ` 前缀）：始终以普通权限启动
- 管理员软件（`as ` 前缀）：通过 `runas` 动词触发 UAC 提权

### 主题适配

从 Windows 注册表读取深色/浅色模式（`AppsUseLightTheme`）和系统强调色（`DWM\AccentColor`），搜索框背景色、字体色、列表背景色均基于强调色混合生成，跟随系统主题实时切换。

## 与 Everything 搭配使用效果也很好

VRTX 的设计初衷就是做 Everything 的**弹药库**，但是随着不断完善，其自身加入了窗口跳转和启动器的功能，形成了闭环，降低了对 Everything 的依赖。

- VRTX 把书签、软件等一切入口**物化为普通文件**（`.url` / `.lnk`），集中在一个目录树里
- [Everything](https://www.voidtools.com/) 以 NTFS 原生速度索引文件名，输入即出结果
- 二者结合后：**按下 Everything 热键 → 敲几个字母 → 回车**，就能到达任何一个书签、任何一款软件——全程不碰浏览器收藏栏、不翻开始菜单

## 功能详解

### 浏览器书签

自动从 **Chrome** 和 **Edge** 的书签 JSON 中递归提取所有书签，按收藏夹层级命名，生成可直接双击打开的 `.url` 文件。

命名格式：`书签名-收藏夹路径-域名.url`

### Windows 快捷方式

| 来源         | 路径 / 方式                                           |
| ------------ | ----------------------------------------------------- |
| 开始菜单     | `%APPDATA%\Microsoft\Windows\Start Menu\Programs`     |
| 公共开始菜单 | `%ProgramData%\Microsoft\Windows\Start Menu\Programs` |
| Windows Apps | COM 枚举 `shell:AppsFolder`                           |
| 最近文件     | `%APPDATA%\Microsoft\Windows\Recent`                  |
| Office 最近  | `%APPDATA%\Microsoft\Office\Recent`                   |
| 系统位置     | 回收站 / 此电脑 / 用户目录 / 开机启动                 |
| 磁盘根目录   | 全部可用盘符（`C.lnk`、`D.lnk`…U 盘即插即识别）       |

### 文件监控

监控模式下按可配置间隔轮询各数据源：书签文件 mtime、快捷方式来源目录、可用盘符集合。检测到变更时精确报告触发源并自动重建对应输出。

## NSGo 原生界面

### 日志

- 显示最近 1000 条日志，新日志排在顶部并实时刷新
- 显示级别、时间、消息与级别颜色
- 可以直接打开日志目录以查看轮转后的完整文件

### 设置

托盘右键「打开设置」进入。修改保存后**立即生效**，无需重启：

- 各提取类别开关（停用的类别保留已生成输出）
- 监控开关与轮询间隔
- 日志级别（`trace` / `debug` / `info` / `warn` / `error`，默认 `info`）
- 开机自动启动开关
- 「立即清理并重建」按钮
- 复制随包分发的 Chrome 扩展目录

### 配置文件 `vrtx.json`

位于 `%APPDATA%\dev.jyeggroll.vrtx\vrtx.json`，首次启动自动生成。旧版 exe 同目录中的配置会在首次启动时自动迁移；直接编辑此文件需重启程序后生效。

```json
{
  "interval_seconds": 1,
  "watch": true,
  "ahk": true,
  "log_level": "info",
  "extract": {
    "bookmarks": true,
    "software": true,
    "system": true,
    "drives": true,
    "recent": false,
    "office": false
  }
}
```

| 字段               | 说明                             |
| ------------------ | -------------------------------- |
| `interval_seconds` | 监控轮询间隔（1–3600 秒）        |
| `watch`            | 监控模式总开关                   |
| `ahk`              | AutoHotkey 集成开关（默认开启）  |
| `log_level`        | 日志输出阈值（默认 `info`）      |
| `extract.*`        | 各提取类别开关                   |

### 日志文件

程序把日志写在 `%LOCALAPPDATA%\VRTX\vrtx.log`，AutoHotkey 脚本的异常写在同目录的 `ahk.log`。单份文件超过 1 MiB 自动轮转为 `.1`，只保留一代。

调高日志级别，写入文件的日志会随之减少：级别越低越详细，`trace` 会逐个文件记录。原生日志页同样只显示不低于当前级别的日志。

启动与退出各留一条标记，它们属于 `info` 级，因此把级别调到 `warn` 以上时，标记会和其他 `info` 日志一起消失——这是分级日志的应有行为。排查“程序为什么消失”时要保持 `info` 或更低。**如果日志里只有启动、没有对应的退出，说明进程是被外部终止或崩溃掉的**，而不是自己走完了退出流程。

## 输出结构

```
%TEMP%\VRTX\
├── Bookmarks\                  # 浏览器书签 (.url)
│   ├── GitHub-开发-github.com.url
│   └── ...
└── Shortcuts\                  # Windows 快捷方式 (.lnk)
    ├── WindowsApps\            # 开始菜单 + Windows Apps 快捷方式
    ├── Recent\                 # 最近文件
    ├── Office\                 # Office 最近
    ├── System\                 # 系统位置
    └── Drives\                 # 磁盘驱动器
        ├── C.lnk
        └── ...
```

## 安全模型

输出目录固定为 `%TEMP%\VRTX`，不可自定义。程序只在启动与退出时清空该目录并重建内容，不会触及用户数据——它操作的始终是自己专有的临时子目录。

## 构建

```bash
task verify
task package
```

- 需要 Go 1.27.5、Node.js、Python 3、`goversioninfo` 与 [Task](https://taskfile.dev/)；NSGo CLI 通过 `go.mod` 中的 `tool` 固定为 v0.7.0，无需另行安装
- NSGo 负责应用元数据、安装器和命令程序：`dist/releases/` 中是双架构安装包、签名更新清单与安装脚本，`dist/vrtx-windows-amd64.zip` 和 `dist/vrtx-windows-arm64.zip` 是不带自动更新的便携包
- 仓库中的 `resources/ahk/`、`resources/browser-extension/` 由 NSGo 复制到安装目录根部；`cmd/vrtx-bridge` 作为命令程序随安装版和便携包构建
- 正式发布必须在 CI 中提供 `NSGO_UPDATES_KEY`；其对应公钥已写入 `nsgo.yaml`。缺少私钥时不会生成可发布的自动更新安装包
- **ARM64 说明**：ARM64 构建并非全组件原生适配——AutoHotkey 解释器与拼音库等仍为 x64 版本，依赖 Windows 的 x64 转译层运行，可能存在不稳定或未知的问题；请酌情慎重使用，ARM64 设备建议直接使用压缩包（便携）版本
- 运行依赖：Windows 10+，PowerShell（Windows Apps / 系统位置 / 盘符快捷方式经由 PowerShell 生成）
- 无用户命令行参数：程序为纯 GUI；内部仅接受安装器卸载前调用的 `--cleanup-bridge`

## 许可证

GPLv3
