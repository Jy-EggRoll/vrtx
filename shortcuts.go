//go:build windows

package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"vrtx/internal/apppaths"
	"vrtx/internal/fileutil"
	"vrtx/internal/launch"
)

// powershell 封装 PowerShell 调用，固定 -NoProfile -NonInteractive -ExecutionPolicy Bypass 参数
// 以避免用户配置文件干扰、交互弹框和执行策略限制
func powershell(script string) *exec.Cmd {
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-Command", script)
	launch.HideWindow(cmd)
	return cmd
}

// runPowershell 执行一段 PowerShell 脚本（可附带额外环境变量），失败时记录警告。
// 统一了各快捷方式提取函数里重复的 CombinedOutput + logWarn 样板。
func runPowershell(script string, env ...string) {
	cmd := powershell(script)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		logWarn("PowerShell 执行失败: %v\n%s", err, out)
	}
}

// powershellOut 执行脚本并返回标准输出，供需要读取结果的场景使用
func powershellOut(script string, env ...string) (string, error) {
	cmd := powershell(script)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// extractShortcuts 按开关执行已启用的提取任务：
//
//	software → 先 StartMenu → 后 WindowsApps（去重）
//	recent   → Recent/    office → Office/
//	system   → System/    drives → Drives/
//
// 开始菜单先执行，Windows Apps 后执行（检查是否已存在），其他任务可并行
func extractShortcuts(outputDir string, software, system, drives, recent, office bool) {
	shortcutDir := filepath.Join(outputDir, apppaths.ShortcutsDirName)
	os.MkdirAll(shortcutDir, 0755)

	// 先执行开始菜单提取（基础的）
	if software {
		extractStartMenuShortcuts(shortcutDir)
	}

	// 再执行其他提取任务（可并行）
	var tasks []func()
	if recent {
		tasks = append(tasks, func() { extractRecentShortcuts(shortcutDir) })
	}
	if office {
		tasks = append(tasks, func() { extractOfficeShortcuts(shortcutDir) })
	}
	if system {
		tasks = append(tasks, func() { extractSystemShortcuts(shortcutDir) })
	}
	if drives {
		tasks = append(tasks, func() { extractDriveShortcuts(shortcutDir) })
	}
	runConcurrent(tasks...)

	// 最后执行 Windows Apps 提取（检查是否已存在）
	if software {
		extractWindowsAppsShortcuts(shortcutDir)
	}
}

// startMenuDirs 返回开始菜单 Programs 目录（用户态 + 机器态），多处复用
func startMenuDirs() []string {
	homeDir, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(homeDir, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs"),
	}
	if programData := os.Getenv("ProgramData"); programData != "" {
		dirs = append(dirs, filepath.Join(programData, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	return dirs
}

func extractStartMenuShortcuts(shortcutDir string) {
	targetDir := filepath.Join(shortcutDir, "WindowsApps")
	os.MkdirAll(targetDir, 0755)

	total := 0
	for _, dir := range startMenuDirs() {
		total += copyLnkFiles(dir, targetDir)
	}
	logDebug("开始菜单：写入 %d 个快捷方式", total)
}

// listLnkNames 列出目录下现有 .lnk 文件名集合，用于 PowerShell 执行前后对比统计新建数量
func listLnkNames(dir string) map[string]struct{} {
	names := make(map[string]struct{})
	entries, err := os.ReadDir(dir)
	if err != nil {
		return names
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".lnk") {
			names[e.Name()] = struct{}{}
		}
	}
	return names
}

// reportNewLnks 对比执行前后的 .lnk 集合，以 debug 级报告新建数量，
// 并在数量不多时以 trace 级列出明细。返回新建数量，供调用方聚合统计。
func reportNewLnks(label string, before, after map[string]struct{}) int {
	var created []string
	for name := range after {
		if _, ok := before[name]; !ok {
			created = append(created, name)
		}
	}
	sort.Strings(created)
	logDebug("%s：新建 %d 个快捷方式", label, len(created))
	if len(created) > 0 && len(created) <= 20 {
		names := make([]string, len(created))
		for i, name := range created {
			names[i] = strings.TrimSuffix(name, ".lnk")
		}
		logTrace("新建明细：%s", strings.Join(names, "、"))
	}
	return len(created)
}

// extractWindowsAppsShortcuts 通过 COM 枚举 shell:AppsFolder 虚拟文件夹，
// 使用 PowerShell 创建 .lnk 快捷方式。
// 之所以不走文件系统，是因为 Windows Apps 不在常规磁盘路径中，
// 只能通过 Shell.Application COM 接口枚举。
// 去重检查：如果目录中已存在同名 .lnk 文件则跳过（借鉴 MyKeymap 的算法）。
func extractWindowsAppsShortcuts(shortcutDir string) {
	targetDir := filepath.Join(shortcutDir, "WindowsApps")
	os.MkdirAll(targetDir, 0755)

	before := listLnkNames(targetDir)
	script := `
$dir = [Environment]::GetEnvironmentVariable("VRTX_APPS_DIR")
$shell = New-Object -ComObject Shell.Application
$folder = $shell.NameSpace("shell:AppsFolder")
$wshell = New-Object -ComObject WScript.Shell
foreach ($item in $folder.Items()) {
    $name = $item.Name
    $name = [regex]::Replace($name, '[<>:"/\|?*]', '_')
    $path = Join-Path $dir "$name.lnk"
    if (!(Test-Path $path)) {
        try {
            $s = $wshell.CreateShortcut($path)
            $s.TargetPath = "shell:appsfolder\" + $item.Path
            $s.Save()
        } catch { }
    }
}
`
	runPowershell(script, "VRTX_APPS_DIR="+targetDir)
	reportNewLnks("Windows Apps", before, listLnkNames(targetDir))
}

// extractRecentShortcuts 复制 Windows 最近文件夹中的 .lnk 快捷方式。
func extractRecentShortcuts(shortcutDir string) {
	homeDir, _ := os.UserHomeDir()
	targetDir := filepath.Join(shortcutDir, "Recent")
	os.MkdirAll(targetDir, 0755)

	n := copyLnkFiles(filepath.Join(homeDir, "AppData", "Roaming", "Microsoft", "Windows", "Recent"), targetDir)
	logDebug("最近文件：写入 %d 个快捷方式", n)
}

// extractOfficeShortcuts 复制 Office 最近文件夹中的 .lnk 快捷方式。
func extractOfficeShortcuts(shortcutDir string) {
	homeDir, _ := os.UserHomeDir()
	targetDir := filepath.Join(shortcutDir, "Office")
	os.MkdirAll(targetDir, 0755)

	n := copyLnkFiles(filepath.Join(homeDir, "AppData", "Roaming", "Microsoft", "Office", "Recent"), targetDir)
	logDebug("Office 最近：写入 %d 个快捷方式", n)
}

func extractSystemShortcuts(shortcutDir string) {
	targetDir := filepath.Join(shortcutDir, "System")
	os.MkdirAll(targetDir, 0755)

	before := listLnkNames(targetDir)
	script := `
$dir = [Environment]::GetEnvironmentVariable("VRTX_SYS_DIR")
$wshell = New-Object -ComObject WScript.Shell

$items = @(
    @{Name="回收站"; Path="shell:RecycleBinFolder"},
    @{Name="此电脑"; Path="shell:MyComputerFolder"},
    @{Name="用户目录"; Path="shell:UsersFilesFolder"},
    @{Name="开机启动"; Path="shell:Startup"}
)

foreach ($item in $items) {
    $path = Join-Path $dir ($item.Name + ".lnk")
    if (!(Test-Path $path)) {
        try {
            $s = $wshell.CreateShortcut($path)
            $s.TargetPath = "explorer.exe"
            $s.Arguments = $item.Path
            $s.Save()
        } catch { }
    }
}
`
	runPowershell(script, "VRTX_SYS_DIR="+targetDir)
	reportNewLnks("系统位置", before, listLnkNames(targetDir))
}

// extractDriveShortcuts 为每个可用盘符创建 .lnk 快捷方式。
//
// 盘符在这里有两个来源，分工不同、判定结果也可能不一致：本函数开头只用
// getAvailableDrives()（os.Stat 探测）判断“系统上是否至少存在一个盘符”，
// 真正的枚举与卷标读取交给下面的 PowerShell Get-PSDrive。
// 两者对“无介质的读卡器、空光驱”这类设备判断不同，因此监控侧记录的盘符基线
// （同样取自 getAvailableDrives）未必与实际生成的快捷方式一一对应。
// 若要统一，应让 Go 侧把盘符列表作为参数传给脚本，脚本不再自行枚举。
func extractDriveShortcuts(shortcutDir string) {
	targetDir := filepath.Join(shortcutDir, "Drives")
	os.MkdirAll(targetDir, 0755)

	drives := getAvailableDrives()
	if len(drives) == 0 {
		return
	}

	before := listLnkNames(targetDir)
	script := `
$dir = [Environment]::GetEnvironmentVariable("VRTX_DRIVES_DIR")
$wshell = New-Object -ComObject WScript.Shell

# 获取所有文件系统驱动器（包含本地卷和网络驱动器）
$drives = Get-PSDrive -PSProvider FileSystem | Where-Object { $_.Root -match '^[A-Z]:\\$' }

foreach ($drive in $drives) {
    $letter = $drive.Name
    $name = $drive.Name
    $label = ""

    # 尝试获取卷标
    if ($drive.DisplayRoot) {
        # 网络驱动器：尝试从 Description 获取标签（UNC路径）
        if ($drive.Description) { $label = $drive.Description }
    } else {
        # 本地卷：使用 Get-Volume 获取标签
        $vol = Get-Volume -DriveLetter $drive.Name -ErrorAction SilentlyContinue
        if ($vol) { $label = $vol.FileSystemLabel }
    }

    # 构建文件名：有卷标则 "C (Label).lnk"，否则 "C.lnk"
    $name = $drive.Name
    if ($label) { $name = "$($drive.Name) ($label)" }

    $path = Join-Path $dir ($name + ".lnk")
    if (!(Test-Path $path)) {
        try {
            $s = $wshell.CreateShortcut($path)
            $s.TargetPath = $drive.Root
            $s.Save()
        } catch { }
    }
}
`
	runPowershell(script,
		"VRTX_DRIVES_DIR="+targetDir,
	)
	reportNewLnks("磁盘驱动器", before, listLnkNames(targetDir))
}

// getAvailableDrives 检测当前系统可用的盘符。
// 从 C 开始（跳过 A/B，这对传统软驱盘符在现代系统上几乎不会出现），
// 通过 os.Stat 检查根目录是否存在来判断。
func getAvailableDrives() []string {
	var drives []string
	for _, letter := range "CDEFGHIJKLMNOPQRSTUVWXYZ" {
		path := string(letter) + ":\\"
		if _, err := os.Stat(path); err == nil {
			drives = append(drives, string(letter))
		}
	}
	return drives
}

// copyLnkFiles 递归遍历 srcDir，将 .lnk 文件扁平复制到 dstDir（不保留子目录结构）。
// 用 fileutil.UniquePath 处理同名冲突。返回成功复制的文件数。
func copyLnkFiles(srcDir, dstDir string) int {
	copied := 0
	filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".lnk") {
			return nil
		}

		dst, err := fileutil.UniquePath(filepath.Join(dstDir, d.Name()))
		if err != nil {
			logWarn("检查快捷方式目标失败: %v", err)
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if err := os.WriteFile(dst, data, 0644); err != nil {
			logWarn("复制快捷方式失败: %v", err)
			return nil
		}
		copied++
		logTrace("复制 %s", d.Name())
		return nil
	})
	return copied
}

// getShortcutSrcDirs 返回需要监控变更的快捷方式源目录。
// 按开关拼接：software → 开始菜单两处 Programs；recent → Windows Recent；office → Office Recent。
// system 和 drives 无文件系统源，不在此列表（drives 依赖盘符变化检测）。
func getShortcutSrcDirs(software, recent, office bool) []string {
	var dirs []string
	if software {
		dirs = append(dirs, startMenuDirs()...)
	}
	homeDir, _ := os.UserHomeDir()
	if recent {
		dirs = append(dirs, filepath.Join(homeDir, "AppData", "Roaming", "Microsoft", "Windows", "Recent"))
	}
	if office {
		dirs = append(dirs, filepath.Join(homeDir, "AppData", "Roaming", "Microsoft", "Office", "Recent"))
	}
	return dirs
}
