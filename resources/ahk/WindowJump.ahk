#Requires AutoHotkey v2.0
#SingleInstance Force
#WinActivateForce
#NoTrayIcon

; 父进程退出后自动结束脚本
if A_Args.Length >= 1 {
    vrtxParentPid := Integer(A_Args[1])
    VrtxCheckParent := (*) => (ProcessExist(vrtxParentPid) ? 0 : ExitApp())
    SetTimer VrtxCheckParent, 1000
}

#Include ./LoggerLib/Logger.ahk
#Include ./VDLib/VD.ahk
#Include ./WindowStyleLib/WindowStyle.ahk
#Include ./PinYinLib/IbPinyin.ahk

WindowJumpPinyinPartialMatch := true
WindowJumpShortcutLabel := "[软件]"
WindowJumpBookmarkLabel := "[书签]"
WindowJumpBrowserTabLabel := "[标签页]"
VRTX_BASE := A_Temp "\VRTX"
WindowJumpPrevActiveHwnd := 0

; 图标缓存放在文件级而不是函数 static：EditBox 的 Change 回调是一个闭包，它需要把缓存引用交给搜索函数，而“闭包对外层函数的 static 取引用”这一组合官方文档没有正面描述（Functions.htm 只说嵌套函数可以引用外层的局部与 static 变量），提升为全局后各处按名引用，不再依赖解释器对这一组合的处理方式。
iconCache := Map()
shortcutCache := Map()
tabIconCache := Map()

; AHK 侧的异常日志与 Go 侧的 vrtx.log 放在同一目录，便于对照时间线；用独立文件名是因为两个进程各自持有句柄，写同一个文件会互相干扰。目录从环境变量读取：AHK 只有 A_AppData，它指向 Roaming，没有对应的 LOCALAPPDATA 内建变量，而 Go 侧的 os.UserCacheDir() 使用的正是后者。环境变量缺失时回退到临时目录，避免把日志写到当前盘根目录。
VRTX_LOG_DIR := EnvGet("LOCALAPPDATA")
if (VRTX_LOG_DIR = "")
    VRTX_LOG_DIR := A_Temp
VRTX_LOG_DIR .= "\VRTX"
WindowJumpLogFile := VRTX_LOG_DIR "\ahk.log"
BrowserTabsDir := VRTX_BASE "\browser-tabs"
if !DirExist(VRTX_LOG_DIR)
    DirCreate(VRTX_LOG_DIR)

ScoreCfg := {
    Exact: 1000,
    ExactStart: 200,
    Pinyin: 800,
    PinyinStart: 200,
    TargetLenFactor: 100,
    CatWeight: Map("Shortcuts", 500, "Tabs", 350, "Bookmarks", 0),
}

; 与 Go 侧的启动、退出标记配对，缺少其中一条就说明进程是被外部终止的
LogInfo("WindowJump.ahk 已启动", WindowJumpLogFile)

UpdateTheme()
InitShortcuts()

InitShortcuts() {
    static initialized := false
    if initialized
        return
    initialized := true
    global VRTX_BASE
    if !DirExist(VRTX_BASE) {
        DirCreate(VRTX_BASE)
    }
}

GetAllShortcutFiles(dir) {
    files := []
    if !DirExist(dir)
        return files
    loop files, dir "\*.lnk", "F"
        files.Push(A_LoopFileFullPath)
    loop files, dir "\*.url", "F"
        files.Push(A_LoopFileFullPath)
    loop files, dir "\*", "D" {
        subFiles := GetAllShortcutFiles(A_LoopFileFullPath)
        for _, f in subFiles
            files.Push(f)
    }
    return files
}

SearchWindows(query) {
    results := []
    searchLower := StrLower(query)
    bak_DetectHiddenWindows := A_DetectHiddenWindows
    A_DetectHiddenWindows := true
    for hwnd in WinGetList() {
        try {
            if (!IsValidWindow(hwnd))
                continue
            desktopNum := VD.getDesktopNumOfWindow("ahk_id " . hwnd)
            if (desktopNum < 1)
                continue
            process := WinGetProcessName(hwnd)
            title := WinGetTitle(hwnd)
            desktopName := VD.getNameFromDesktopNum(desktopNum)
            fullText := StrLower("[" . process . "] " . title . " " . desktopName)
            if (query == "") {
                score := 1
            } else {
                score := FuzzyScore(searchLower, fullText)
            }
            if (score > 0) {
                desktopInfo := " [" . desktopName . "]"
                results.Push({
                    score: score,
                    text: desktopInfo . " [" . process . "] " . title,
                    hwnd: hwnd,
                    isShortcut: false,
                    isAdmin: false,
                    kind: "window",
                    iconProcess: process
                })
            }
        }
    }
    A_DetectHiddenWindows := bak_DetectHiddenWindows
    return results
}

; 按指定类别搜索 VRTX 条目。adminOnly 为 false（默认）时只返回普通软件，为 true 时只返回管理员软件
SearchVRTXCategory(query, category, label, adminOnly := false) {
    global VRTX_BASE
    results := []
    searchLower := StrLower(query)
    targetDir := VRTX_BASE "\" category
    if !DirExist(targetDir)
        return results
    allFiles := GetAllShortcutFiles(targetDir)
    for _, fullPath in allFiles {
        SplitPath(fullPath, &fileName)
        name := StrReplace(fileName, ".lnk", "")
        name := StrReplace(name, ".url", "")
        if (query == "") {
            score := 1
        } else {
            fullText := StrLower(name)
            score := FuzzyScore(searchLower, fullText)
        }
        if (score > 0) {
            catWeight := ScoreCfg.CatWeight
            score += catWeight[category]
            if (adminOnly) {
                results.Push({
                    score: score,
                    text: "[管理员]" . label . " " . name,
                    hwnd: fullPath,
                    isShortcut: true,
                    isAdmin: true,
                    kind: "shortcut",
                    iconProcess: ""
                })
            } else {
                results.Push({
                    score: score,
                    text: label . " " . name,
                    hwnd: fullPath,
                    isShortcut: true,
                    isAdmin: false,
                    kind: "shortcut",
                    iconProcess: ""
                })
            }
        }
    }
    return results
}

SearchBrowserTabs(query) {
    global BrowserTabsDir, WindowJumpBrowserTabLabel
    results := []
    if !DirExist(BrowserTabsDir)
        return results
    searchLower := StrLower(query)
    loop files, BrowserTabsDir "\tabs.tsv", "FR"
    {
        file := 0
        content := ""
        try {
            file := FileOpen(A_LoopFileFullPath, "r", "UTF-8")
            if (file)
                content := file.Read()
        } catch Error as e {
            LogError(e, WindowJumpLogFile)
        } finally {
            if (file)
                file.Close()
        }
        for line in StrSplit(content, "`n", "`r") {
            if (Trim(line) = "")
                continue
            fields := StrSplit(line, "`t")
            if (fields.Length < 6)
                continue
            instanceId := fields[1]
            tabId := fields[2]
            iconPath := fields[4]
            title := fields[5]
            url := fields[6]
            fullText := StrLower(title . " " . url)
            score := (query = "") ? 1 : FuzzyScore(searchLower, fullText)
            if (score > 0) {
                if (query != "")
                    score += ScoreCfg.CatWeight["Tabs"]
                host := url
                if RegExMatch(url, "i)^https?://([^/]+)", &match)
                    host := match[1]
                results.Push({
                    score: score,
                    text: WindowJumpBrowserTabLabel . " " . title . " — " . host,
                    hwnd: "",
                    isShortcut: false,
                    isAdmin: false,
                    iconProcess: "",
                    kind: "tab",
                    instanceId: instanceId,
                    tabId: tabId,
                    iconPath: iconPath
                })
            }
        }
    }
    return results
}

; 浮层跟随鼠标所在显示器，并按该屏的缩放比例渲染。AutoHotkey v2.0 对这两点都没有现成做法：Gui.Show("Center") 取得的是主显示器的工作区，固定写在源码里；解释器的清单是 System DPI Aware，窗口移动到别的缩放比例上会被 Windows 按位图拉伸，文字就会模糊。随包分发的 vrtxahk.exe 无法修改，所以位置、尺寸、字体与图标都只能自行计算。
;
; 下面这个函数把当前线程临时提升到 per-monitor（-3），消除位图拉伸与坐标换算，返回先前的上下文供还原。不采用 -4 是因为它会连带缩放非客户区，而 v2.0 的 Gui 不响应 WM_DPICHANGED；浮层无边框、每次调出都重新定位，用 -3 已经足够。
SetPerMonitorContext() {
    static unavailable := false
    if (unavailable)
        return 0
    try {
        return DllCall("SetThreadDpiAwarenessContext", "ptr", -3, "ptr")
    } catch {
        ; Windows 10 1607 之前没有这个导出：回退到原样，浮层仍跟随显示器，只是文字会模糊
        unavailable := true
        return 0
    }
}

RestoreDpiContext(prev) {
    if (prev)
        DllCall("SetThreadDpiAwarenessContext", "ptr", prev, "ptr")
}

; 调用前必须已经在 per-monitor 上下文里，返回的坐标才是该屏的物理像素（见 WindowJump）。
GetOverlayLayout() {
    ; 96 DPI 下的设计尺寸，实际尺寸按目标屏的缩放比例换算
    static DESIGN_W := 600
    static DESIGN_H := 450
    static DESIGN_FONT := 12
    static DESIGN_RADIUS := 20
    ; 图标是字号像素高的多少倍，稍大于 1 才不会显得比文字小
    static ICON_FONT_RATIO := 1.15

    ; MouseGetPos 默认返回的是相对活动窗口的坐标，这里需要屏幕坐标
    CoordMode "Mouse", "Screen"
    MouseGetPos &mx, &my

    ; 鼠标位于显示器之间的空隙时回退到主屏
    monitor := 0
    Loop MonitorGetCount() {
        MonitorGet A_Index, &left, &top, &right, &bottom
        if (mx >= left && mx < right && my >= top && my < bottom) {
            monitor := A_Index
            break
        }
    }
    if (monitor = 0)
        monitor := MonitorGetPrimary()

    ; 工作区已排除任务栏，比主屏的 SPI_GETWORKAREA 更贴合目标屏
    MonitorGetWorkArea monitor, &workLeft, &workTop, &workRight, &workBottom

    dpi := ProbeMonitorDpi(workLeft, workTop)
    ; 缩放既要跟随显示器 DPI，也要受屏幕尺寸约束：竖屏或小屏搭配高缩放时，只按 DPI 放大可能让浮层超出屏幕边缘。取三者最小值即可兼顾。
    scale := Min(dpi / 96, (workRight - workLeft) / DESIGN_W, (workBottom - workTop) / DESIGN_H)
    width := Round(DESIGN_W * scale)
    height := Round(DESIGN_H * scale)
    overlayX := workLeft + (workRight - workLeft - width) // 2
    overlayY := workTop + (workBottom - workTop - height) // 2

    ; 日志只用于排查，写入失败不应中断调出；LoggerLib 内部不捕获异常，所以这里显式 try
    try LogInfo("浮层定位 显示器" . monitor . " DPI" . dpi . " 缩放" . scale . " 位置" . overlayX . "," . overlayY, WindowJumpLogFile)

    ; 12pt 在 96 DPI 下是 16 像素高，按 scale 缩放后反推点数（见 GetFontPixelsPerPoint）
    fontSize := Round(DESIGN_FONT * 96 * scale / GetFontPixelsPerPoint())
    ; 图标按字号像素高的固定倍数计算，不必反复推算行高
    iconSize := Round(DESIGN_FONT * 96 / 72 * scale * ICON_FONT_RATIO)

    return {
        dpi: dpi,
        scale: scale,
        width: width,
        height: height,
        x: overlayX,
        y: overlayY,
        font: fontSize,
        iconSize: iconSize,
        radius: Round(DESIGN_RADIUS * scale)
    }
}

; 显示浮层，并按真实客户区设置圆角区域。AHK v2 不处理 WM_DPICHANGED，窗口跨屏后尺寸可能与本轮布局不同，而区域外不绘制、会露出背后的窗口，只按计划值设置就会缺少一块。
ShowOverlay(guiObj, layout) {
    guiObj.Show("x" . layout.x . " y" . layout.y . " w" . layout.width . " h" . layout.height)
    guiObj.GetClientPos(, , &cw, &ch)
    WinSetRegion("0-0 w" . cw . " h" . ch . " r" . layout.radius . "-" . layout.radius, guiObj.Hwnd)
}

; 现成的获取方式都不牢靠：GetDpiForMonitor 随调用进程的 DPI 感知变化，本进程是 System DPI Aware，在副屏上只能取得主屏的值；GetDpiForWindow 对别人的窗口会返回它创建时的 DPI，同样可能过期。所以在目标屏上放置一个自己的窗口，再读取它的 DPI。
ProbeMonitorDpi(workLeft, workTop) {
    probe := 0
    try {
        probe := Gui("-Caption +ToolWindow -DPIScale")
        probe.Show("x" . workLeft . " y" . workTop . " w1 h1 NoActivate")
        dpi := DllCall("GetDpiForWindow", "ptr", probe.Hwnd, "uint")
        if (dpi >= 96)
            return dpi
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    } finally {
        ; 探针只用来读取一次 DPI，任何路径下都不该留在屏幕上
        if (probe)
            probe.Destroy()
    }
    return A_ScreenDPI
}

; SetFont 把点数换算成像素高度时，取得的是屏幕设备上下文返回的 LOGPIXELSY，这个值与浮层所在显示器的 DPI 未必相等，也不受 Gui 的 DPIScale 开关影响。所以按同样的方式量一次，再反推能让字体落在目标像素高度上的点数。
GetFontPixelsPerPoint() {
    hdc := DllCall("GetDC", "ptr", 0, "ptr")
    pixelsPerPoint := DllCall("GetDeviceCaps", "ptr", hdc, "int", 90)   ; 90 = LOGPIXELSY
    DllCall("ReleaseDC", "ptr", 0, "ptr", hdc)
    return pixelsPerPoint > 0 ? pixelsPerPoint : 96
}

; IL_Create 只能选系统的小图标或大图标两种规格（它在源码里把"任意尺寸"留给了未来的参数），所以直接用 ImageList_Create：IL_Add 与 SetImageList 接受的都是 HIMAGELIST 句柄，自建的同样可用；而且 IL_Add 会先读取列表的实际尺寸再按该尺寸加载图标，所以放大之后依然是清晰的。
CreateIconList(iconSize) {
    static ILC_MASK := 0x1
    static ILC_COLOR32 := 0x20
    return DllCall("ImageList_Create", "int", iconSize, "int", iconSize, "uint", ILC_MASK | ILC_COLOR32, "int", 10, "int", 5, "ptr")
}

WindowJump(pinyinPartialMatch := "") {
    global WindowJumpPinyinPartialMatch
    if (pinyinPartialMatch !== "") {
        WindowJumpPinyinPartialMatch := pinyinPartialMatch
    }
    UpdateTheme()
    InitShortcuts()

    static MyGui := 0
    static hIL := 0
    static lastTheme := ""
    static lastAccent := ""
    static lastScale := 0
    static focusCheck := 0

    global WindowJumpPrevActiveHwnd
    try {
        prevHwnd := WinExist("A")
        if (prevHwnd && (!MyGui || prevHwnd != MyGui.Hwnd)) {
            WindowJumpPrevActiveHwnd := prevHwnd
        }
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    }

    ; 浮层的坐标、尺寸与字体都按目标屏计算，全程必须在 per-monitor 上下文里完成；finally 把线程还原，避免这套上下文泄漏到后续热键线程、改变其它调用的坐标语义。
    prevCtx := SetPerMonitorContext()
    try {
        layout := GetOverlayLayout()
        global IsDarkMode, AccentColor, iconCache, shortcutCache, tabIconCache
        px := (v) => Round(v * layout.scale)
        currentTheme := IsDarkMode ? "dark" : "light"
        currentAccent := AccentColor

        if (MyGui) {
            themeChanged := (lastTheme != "" && lastTheme != currentTheme)
            accentChanged := (lastAccent != "" && lastAccent != currentAccent)
            ; 缩放比例改变后必须重建：控件尺寸与字体在创建时就已固化，事后修改 DPIScale 或重设字体都不会重排既有控件（官方文档明确说明这一点）。
            scaleChanged := (lastScale != layout.scale)

            if (themeChanged || accentChanged || scaleChanged) {
                MyGui.Destroy()
                MyGui := 0
                hIL := 0
                iconCache := Map()
                shortcutCache := Map()
                tabIconCache := Map()
            }
        }
        lastTheme := currentTheme
        lastAccent := currentAccent
        ; 在重建判断之后更新，否则重建完仍保留旧值，下次调出会再重建一次
        lastScale := layout.scale

        if (MyGui) {
            try {
                reusePrev := WinExist("A")
                if (reusePrev && reusePrev != MyGui.Hwnd) {
                    WindowJumpPrevActiveHwnd := reusePrev
                }
            } catch Error as e {
                LogError(e, WindowJumpLogFile)
            }
            MyGui["SearchInput"].Value := ""
            MyGui["SearchInput"].Focus()
            RefreshAllWindows(MyGui["ResultList"], hIL, iconCache)
            ; 复用的旧窗口可能仍是上一块屏上的大小，区域也要一并校正
            ShowOverlay(MyGui, layout)
            return
        }

        MyGui := Gui("-Caption +AlwaysOnTop +Owner +LastFound -DPIScale", "QuickSwitcher")
        MyGui.BackColor := BgColor
        MyGui.SetFont("s" . layout.font . " c" . FontColor, "微软雅黑")

        MyGui.Add("Text", "x" . px(25) . " y" . px(15) . " h" . px(30) . " c" . AccentColor, "快速跳转 | Del 关闭 | s 软件 | b 书签 | t 标签页 | as 管理员")

        EditBox := MyGui.Add("Edit", "x" . px(20) . " y" . px(45) . " w" . px(560) . " h" . px(22) . " vSearchInput -E0x200 Background" . ListViewBg)

        hIL := CreateIconList(layout.iconSize)

        ResultList := MyGui.Add("ListView", "x" . px(20) . " y" . px(95) . " w" . px(560) . " r14 -Multi -Hdr -E0x200 vResultList +LV0x140 Background" .
            ListViewBg . " c" . FontColor, ["Display", "HWND", "IsShortcut", "IsAdmin", "Kind", "InstanceId", "TabId"])

        ; 显式指定 small：图标尺寸大于系统小图标时，不指定类型会被当成大图标列表，而 report 视图只接受 small，图标就无法显示
        ResultList.SetImageList(hIL, 1)
        ResultList.ModifyCol(1, px(540))
        ResultList.ModifyCol(2, 0)
        ResultList.ModifyCol(3, 0)
        ResultList.ModifyCol(4, 0)
        ResultList.ModifyCol(5, 0)
        ResultList.ModifyCol(6, 0)
        ResultList.ModifyCol(7, 0)

        RefreshAllWindows(ResultList, hIL, iconCache)

        EditBox.OnEvent("Change", (obj, *) => ScheduleSearch(obj, MyGui["ResultList"], hIL))
        ResultList.OnEvent("DoubleClick", (obj, row) => ActivateWin(obj, row))

        HotIfWinActive("ahk_id " . MyGui.Hwnd)
        Hotkey("Escape", (*) => CancelSwitcher(MyGui), "On")
        Hotkey("Down", (*) => MoveLVSelection(MyGui["ResultList"], "Down"), "On")
        Hotkey("Up", (*) => MoveLVSelection(MyGui["ResultList"], "Up"), "On")
        Hotkey("Enter", (*) => HandleEnter(MyGui), "On")
        Hotkey("Delete", (*) => CloseSelectedWindow(MyGui["ResultList"]), "On")

        ; 定时器要先停止旧的再设置新的：直接 SetTimer 一个新回调对象，AHK 会把它当成另一个定时器，旧的那个仍在运行，于是一次重建就会多出一个。
        if (focusCheck)
            SetTimer(focusCheck, 0)
        focusCheck := () => CheckWinFocus(MyGui)
        SetTimer(focusCheck, 100)

        ShowOverlay(MyGui, layout)
    } finally {
        RestoreDpiContext(prevCtx)
    }
}

CloseSelectedWindow(LV) {
    row := LV.GetNext(0, "Focused")
    if (row == 0) {
        row := LV.GetNext(0)
    }
    if (row == 0 && LV.GetCount() > 0) {
        row := 1
    }
    if (row > 0) {
        hwnd := LV.GetText(row, 2)
        isShortcut := LV.GetText(row, 3) = "1"
        isTab := LV.GetText(row, 5) = "tab"
        if (isTab) {
            instanceId := LV.GetText(row, 6)
            tabId := LV.GetText(row, 7)
            CloseBrowserTab(instanceId, tabId)
            LV.Delete(row)
            if (LV.GetCount() > 0) {
                nextRow := (row > LV.GetCount()) ? LV.GetCount() : row
                LV.Modify(nextRow, "Select Focus Vis")
            }
            return
        }
        if (hwnd && !isShortcut) {
            ; 临时开启 DetectHiddenWindows，保证可以跨虚拟桌面关闭软件窗口
            bakDetectHidden := A_DetectHiddenWindows
            DetectHiddenWindows(true)
            PostMessage(0x10, 0, 0, , "ahk_id " . hwnd)
            DetectHiddenWindows(bakDetectHidden)
            LV.Delete(row)
            if (LV.GetCount() > 0) {
                nextRow := (row > LV.GetCount()) ? LV.GetCount() : row
                LV.Modify(nextRow, "Select Focus Vis")
            }
        }
    }
}

ScheduleSearch(EditObj, LV, hIL) {
    static timer := 0
    if (timer) {
        SetTimer(timer, 0)
    }
    timer := SetTimer(() => UpdateSearch(EditObj, LV, hIL), -20)
}

UpdateSearch(EditObj, LV, hIL) {
    global WindowJumpShortcutLabel, WindowJumpBookmarkLabel
    rawInput := EditObj.Value
    LV.Delete()

    vrtxAvailable := DirExist(VRTX_BASE)

    mode := "window"
    searchQuery := rawInput

    if (vrtxAvailable) {
        prefixMap := Map("as ", "admin", "b ", "bookmark", "s ", "shortcut", "t ", "tab")
        for prefix, m in prefixMap {
            if (SubStr(rawInput, 1, StrLen(prefix)) = prefix) {
                mode := m
                searchQuery := Trim(SubStr(rawInput, StrLen(prefix) + 1))
                break
            }
        }
        ; 后缀模式：支持 "feishu b"、"steam s" 等写法
        if (mode = "window") {
            suffixMap := Map(" as", "admin", " b", "bookmark", " s", "shortcut", " t", "tab")
            for suffix, m in suffixMap {
                if (SubStr(rawInput, -StrLen(suffix)) = suffix) {
                    mode := m
                    searchQuery := Trim(SubStr(rawInput, 1, StrLen(rawInput) - StrLen(suffix)))
                    break
                }
            }
        }
    }

    results := []
    if (mode = "window") {
        windowResults := SearchWindows(searchQuery)
        for _, r in windowResults
            results.Push(r)
        tabResults := SearchBrowserTabs(searchQuery)
        for _, r in tabResults
            results.Push(r)
        ; 窗口和标签页都无结果时，自动进入启动器模式搜索软件与书签（不含管理员软件）
        if (windowResults.Length = 0 && tabResults.Length = 0 && vrtxAvailable) {
            softwareResults := SearchVRTXCategory(searchQuery, "Shortcuts", WindowJumpShortcutLabel, false)
            bookmarkResults := SearchVRTXCategory(searchQuery, "Bookmarks", WindowJumpBookmarkLabel, false)
            for _, r in softwareResults
                results.Push(r)
            for _, r in bookmarkResults
                results.Push(r)
        }
    } else if (mode = "bookmark") {
        results := SearchVRTXCategory(searchQuery, "Bookmarks", WindowJumpBookmarkLabel, false)
    } else if (mode = "shortcut") {
        results := SearchVRTXCategory(searchQuery, "Shortcuts", WindowJumpShortcutLabel, false)
    } else if (mode = "admin") {
        results := SearchVRTXCategory(searchQuery, "Shortcuts", WindowJumpShortcutLabel, true)
    } else if (mode = "tab") {
        results := SearchBrowserTabs(searchQuery)
    }

    if (results.Length > 0) {
        loop results.Length {
            i := A_Index
            while (i > 1 && results[i - 1].score < results[i].score) {
                temp := results[i]
                results[i] := results[i - 1]
                results[i - 1] := temp
                i--
            }
        }
        maxShow := Min(results.Length, 30)
        loop maxShow {
            res := results[A_Index]
            iconIdx := 1
            if (res.isShortcut) {
                if (shortcutCache.Has(res.hwnd)) {
                    iconIdx := shortcutCache[res.hwnd]
                } else {
                    iconIdx := GetFileIconIndex(res.hwnd, hIL)
                    shortcutCache[res.hwnd] := iconIdx
                }
            } else if (res.kind = "tab") {
                iconIdx := GetBrowserTabIconIndex(res, hIL)
            } else {
                if (res.iconProcess != "") {
                    iconIdx := GetIconIndexByProcess(res.iconProcess, hIL, iconCache)
                }
            }
            if (res.kind = "tab") {
                LV.Add("Icon" . iconIdx, res.text, "", "0", "0", "tab", res.instanceId, res.tabId)
            } else {
                LV.Add("Icon" . iconIdx, res.text, res.hwnd, res.isShortcut ? "1" : "0",
                    res.isAdmin ? "1" : "0")
            }
        }
    }

    if (LV.GetCount() > 0) {
        LV.Modify(1, "Select Focus")
    }
}

CancelSwitcher(guiObj) {
    global WindowJumpPrevActiveHwnd
    guiObj.Hide()
    try {
        if (WindowJumpPrevActiveHwnd && WinExist("ahk_id " . WindowJumpPrevActiveHwnd)
        && WindowJumpPrevActiveHwnd != guiObj.Hwnd) {
            DllCall("AllowSetForegroundWindow", "int", -1)
            Sleep 50
            WinActivate("ahk_id " . WindowJumpPrevActiveHwnd)
            if (!WinActive("ahk_id " . WindowJumpPrevActiveHwnd)) {
                Sleep 50
                WinActivate("ahk_id " . WindowJumpPrevActiveHwnd)
            }
        }
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    }
}

CheckWinFocus(guiObj) {
    ; 浮层重建期间 MyGui 会短暂为 0，而定时器还在按 100ms 触发
    if (!guiObj)
        return
    if !WinExist("ahk_id " . guiObj.Hwnd) {
        return
    }
    if !WinActive("ahk_id " . guiObj.Hwnd) {
        guiObj.Hide()
    }
}

RefreshAllWindows(LV, hIL, iconCache) {
    LV.Delete()
    windowCount := 0
    bak_DetectHiddenWindows := A_DetectHiddenWindows
    A_DetectHiddenWindows := true
    for hwnd in WinGetList() {
        try {
            if (IsValidWindow(hwnd)) {
                desktopNum := VD.getDesktopNumOfWindow("ahk_id " . hwnd)
                if (desktopNum < 1) {
                    continue
                }
                desktopInfo := " [" . VD.getNameFromDesktopNum(desktopNum) . "]"
                title := WinGetTitle(hwnd)
                process := WinGetProcessName(hwnd)
                iconIdx := GetIconIndexByProcess(process, hIL, iconCache)
                LV.Add("Icon" . iconIdx, desktopInfo . " [" . process . "] " . title, hwnd)
                windowCount++
            }
        }
    }
    A_DetectHiddenWindows := bak_DetectHiddenWindows
    if (LV.GetCount() > 0) {
        LV.Modify(1, "Select Focus")
    }
}

GetIconIndexByProcess(process, hIL, iconCache) {
    if (iconCache.Has(process)) {
        return iconCache[process]
    }
    hwnd := WinExist("ahk_exe " . process)
    if (!hwnd) {
        return 1
    }
    iconIdx := GetUwpIconIndex(hwnd, hIL)
    iconCache[process] := iconIdx
    return iconIdx
}

GetBrowserTabIconIndex(res, hIL) {
    global tabIconCache, iconCache
    if (res.iconPath && FileExist(res.iconPath)) {
        if (tabIconCache.Has(res.iconPath))
            return tabIconCache[res.iconPath]
        try {
            iconIdx := IL_Add(hIL, res.iconPath)
            if (iconIdx > 0) {
                tabIconCache[res.iconPath] := iconIdx
                return iconIdx
            }
        } catch Error as e {
            LogError(e, WindowJumpLogFile)
        }
    }
    return GetIconIndexByProcess("chrome.exe", hIL, iconCache)
}

GetUwpIconIndex(hwnd, hIL) {
    try {
        exePath := WinGetProcessPath(hwnd)
        if exePath {
            if (StrEndsWith(exePath, "ApplicationFrameHost.exe")) {
                return GetUwpIconFromWindow(hwnd, hIL)
            }
            return GetExeIconIndex(exePath, hIL)
        }
    }
    return 1
}

GetFileIconIndex(filePath, hIL) {
    try {
        if (StrEndsWith(filePath, ".lnk")) {
            FileGetShortcut filePath, &targetPath, &workDir, &args, &desc, &iconFile, &iconNum
            if (iconFile) {
                iconPath := iconFile
                if (iconNum > 0) {
                    iconIdx := IL_Add(hIL, iconPath, iconNum)
                } else {
                    iconIdx := IL_Add(hIL, iconPath)
                }
                if iconIdx > 0
                    return iconIdx
            }
            if (targetPath) {
                filePath := targetPath
            }
        }
    }
    return GetExeIconIndex(filePath, hIL)
}

GetExeIconIndex(filePath, hIL) {
    try {
        fisize := A_PtrSize + 688
        fileinfo := Buffer(fisize)
        if DllCall("shell32\SHGetFileInfoW", "WStr", filePath, "UInt", 0, "Ptr", fileinfo, "UInt", fisize, "UInt",
            0x100) {
            hIcon := NumGet(fileinfo, 0, "Ptr")
            if hIcon {
                ; SHGetFileInfo 返回的图标要由调用方释放，否则每获取一个图标就会泄漏一个
                idx := IL_Add(hIL, "HICON:" . hIcon)
                DllCall("DestroyIcon", "ptr", hIcon)
                if idx > 0
                    return idx
            }
        }
    }
    ; IL_Add 失败会返回 0，而 ListView 的 Icon 选项不接受 0，用它填充会直接抛错
    idx := IL_Add(hIL, filePath)
    return idx ? idx : 1
}

GetUwpIconFromWindow(hwnd, hIL) {
    hIcon := SendMessage(0x7F, 0, 0, hwnd, "ahk_id " . hwnd)
    if !hIcon {
        hIcon := SendMessage(0x7F, 1, 0, hwnd, "ahk_id " . hwnd)
    }
    if !hIcon {
        hIcon := DllCall(A_PtrSize == 8 ? "GetClassLongPtr" : "GetClassLong", "Ptr", hwnd, "Int", -34, "UPtr")
    }
    if hIcon {
        iconIdx := IL_Add(hIL, "HICON:" . hIcon)
        if iconIdx > 0
            return iconIdx
    }
    return 1
}

StrEndsWith(str, suffix) {
    return SubStr(str, -StrLen(suffix) + 1) = suffix
}

FuzzyScore(query, target) {
    if !(query := Trim(query)) {
        return 0
    }
    target := StrReplace(target, ".exe", "")
    totalScore := 0
    matchedTokens := 0
    tokens := StrSplit(query, " ")
    for _, token in tokens {
        if (token == "") {
            continue
        }
        tokenScore := 0
        pinyinFlags := IbPinyin_AsciiFirstLetter | IbPinyin_Ascii
        if (WindowJumpPinyinPartialMatch) {
            pinyinFlags |= IbPinyin_PatternPartial
        }
        if InStr(target, token) {
            tokenScore := ScoreCfg.Exact
            if InStr(target, token, true, 1, 1) {
                tokenScore += ScoreCfg.ExactStart
            }
        } else if IbPinyin_FindMatch(token, target, &start, &end, pinyinFlags) {
            tokenScore := ScoreCfg.Pinyin
            if (start == 1) {
                tokenScore += ScoreCfg.PinyinStart
            }
        }
        if (tokenScore > 0) {
            totalScore += tokenScore
            matchedTokens++
        }
    }
    if (matchedTokens < tokens.Length) {
        return 0
    }
    ; target 越短加分越高（精确匹配 > 模糊匹配）。分母至少取 1：扫描 VRTX 目录时可能遇到空名条目，除以零会直接抛错
    totalScore += Round(StrLen(query) / Max(StrLen(target), 1) * ScoreCfg.TargetLenFactor)
    return totalScore
}

MoveLVSelection(LV, Direction) {
    if (LV.GetCount() == 0) {
        return
    }
    row := LV.GetNext(0, "Focused")
    if (row == 0) {
        row := LV.GetNext(0)
    }
    if (Direction == "Down") {
        nextRow := (row == 0) ? 1 : Min(row + 1, LV.GetCount())
    } else {
        nextRow := (row == 0) ? LV.GetCount() : Max(row - 1, 1)
    }
    LV.Modify(0, "-Select -Focus")
    LV.Modify(nextRow, "Select Focus Vis")
}

HandleEnter(GuiObj) {
    LV := GuiObj["ResultList"]
    row := LV.GetNext(0, "Focused")
    if (row == 0) {
        row := LV.GetNext(0)
    }
    if (row == 0 && LV.GetCount() > 0) {
        row := 1
    }
    if (row > 0) {
        ActivateWin(LV, row)
    }
}

ActivateWin(LV, RowNumber) {
    try {
        kind := LV.GetText(RowNumber, 5)
        if (kind = "tab") {
            instanceId := LV.GetText(RowNumber, 6)
            tabId := LV.GetText(RowNumber, 7)
            LV.Gui.Hide()
            Sleep 50
            ActivateBrowserTab(instanceId, tabId)
            return
        }
        hwnd := LV.GetText(RowNumber, 2)
        isShortcut := LV.GetText(RowNumber, 3) = "1"
        isAdmin := LV.GetText(RowNumber, 4) = "1"
        if (hwnd) {
            if (isShortcut) {
                if (isAdmin) {
                    LV.Gui.Hide()
                    Sleep 50
                    AdminRun(hwnd)
                } else {
                    LV.Gui.Hide()
                    Sleep 50
                    UserRun(hwnd)
                }
            } else {
                global lastActiveWindowClass
                lastActiveWindowClass := "AutoHotkeyGUI"
                targetDesktopNum := VD.getDesktopNumOfWindow("ahk_id " . hwnd)
                currentDesktopNum := VD.getCurrentDesktopNum()
                if (targetDesktopNum > 0 && targetDesktopNum != currentDesktopNum) {
                    LV.Gui.Hide()
                    Sleep 50
                    VD.goToDesktopOfWindow("ahk_id " . hwnd)
                } else {
                    LV.Gui.Hide()
                    Sleep 50
                    WinActivate("ahk_id " . hwnd)
                }
            }
        }
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    }
}

ActivateBrowserTab(instanceId, tabId) {
    try {
        DllCall("user32\AllowSetForegroundWindow", "int", -1)
        SendBrowserTabCommand("activate", instanceId, tabId)
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    }
}

CloseBrowserTab(instanceId, tabId) {
    SendBrowserTabCommand("close", instanceId, tabId)
}

SendBrowserTabCommand(command, instanceId, tabId) {
    bridgePath := A_ScriptDir "\..\vrtx-bridge.exe"
    if !FileExist(bridgePath) {
        LogInfo("无法操作浏览器标签页：缺少 vrtx-bridge.exe", WindowJumpLogFile)
        return
    }
    try {
        Run('"' . bridgePath . '" ' . command . ' ' . instanceId . " " . tabId, , "Hide")
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    }
}

AdminRun(Target) {
    try {
        DllCall("Shell32\ShellExecuteW", "Ptr", 0, "Str", "runas", "Str", Target, "Ptr", 0, "Ptr", 0, "Int", 1)
    } catch as e {
        ; LogError 期望的是 Error 对象，直接传入字符串会让它在读取 .Message 等属性时再次抛错。把上下文写入 Extra，仍然按错误对象记录
        e.Extra := "RunAsAdmin 失败"
        LogError(e, WindowJumpLogFile)
    }
}

UserRun(Target, Args := "", WorkingDir := "") {
    try {
        shellApp := ComObject("Shell.Application")
        shellWindows := shellApp.Windows
        desktop := shellWindows.FindWindowSW(0, 0, 8, 0, 1)
        if (desktop) {
            DllCall("AllowSetForegroundWindow", "int", -1)
            desktop.Document.Application.ShellExecute(Target, Args, WorkingDir, "open", 1)
        }
    } catch Error as e {
        LogError(e, WindowJumpLogFile)
    }
}

UpdateTheme() {
    global BgColor, FontColor, AccentColor, ListViewBg, IsDarkMode
    try {
        IsDarkMode := RegRead("HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize",
            "AppsUseLightTheme") == 0
    } catch {
        IsDarkMode := false
    }
    try {
        rawColor := RegRead("HKEY_CURRENT_USER\Software\Microsoft\Windows\DWM", "AccentColor")
        r := rawColor & 0xFF
        g := (rawColor >> 8) & 0xFF
        b := (rawColor >> 16) & 0xFF
        accentNum := (r << 16) | (g << 8) | b
        AccentColor := Format("{:06X}", accentNum)
    } catch {
        accentNum := 0x0078D7
        AccentColor := "0078D7"
    }
    if (IsDarkMode) {
        BgColor := MixColor(accentNum, 0x111111, 0.90)
        FontColor := "c6c6c6"
        ListViewBg := MixColor(accentNum, 0x111111, 0.80)
    } else {
        BgColor := MixColor(accentNum, 0xFFFFFF, 0.90)
        FontColor := "333333"
        ListViewBg := MixColor(accentNum, 0xFFFFFF, 0.80)
    }
}

MixColor(Color1, Color2, Weight) {
    r1 := (Color1 >> 16) & 0xFF
    g1 := (Color1 >> 8) & 0xFF
    b1 := Color1 & 0xFF
    r2 := (Color2 >> 16) & 0xFF
    g2 := (Color2 >> 8) & 0xFF
    b2 := Color2 & 0xFF
    r := Round(r1 + (r2 - r1) * Weight)
    g := Round(g1 + (g2 - g1) * Weight)
    b := Round(b1 + (b2 - b1) * Weight)
    return Format("{:02X}{:02X}{:02X}", r, g, b)
}

; 全局特殊热键绑定：Ctrl 双击触发
ctrlIsPressed := false
lastCtrlPressTime := 0

~Ctrl:: {
    global ctrlIsPressed, lastCtrlPressTime
    if (ctrlIsPressed)
        return
    ctrlIsPressed := true
    if (lastCtrlPressTime
        && A_TickCount - lastCtrlPressTime <= 250
        && InStr(A_PriorKey, "Control")) {
        WindowJump()
        lastCtrlPressTime := 0
    } else {
        lastCtrlPressTime := A_TickCount
    }
}

~Ctrl Up:: {
    global ctrlIsPressed
    ctrlIsPressed := false
}

; Ctrl+Alt+Win+V 唤起：与 Ctrl 双击共用同一个入口，浮层已显示时重新刷新并聚焦
#^!v:: {
    global lastCtrlPressTime
    ; 组合键里含 Ctrl，~Ctrl 已把它记录为一次单击；若不清除，松开后 250ms 内再按一次 Ctrl 会被判定为双击而重复唤起。已知残留行为：250ms 内先单独按下过 Ctrl 再按组合键时，~Ctrl 会先唤起一次，这里再唤起，表现为额外刷新一次，WindowJump 不做开关处理，结果仍然正确
    lastCtrlPressTime := 0
    WindowJump()
}
