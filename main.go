package main

// 桌面叠放 WinStacks —— 自动把桌面上的文档/表格/PPT/图片等收纳进分类文件夹，
// 并在桌面上以 macOS「叠放」的方式展示。常驻托盘、开机自启、极低内存占用。

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"unsafe"
)

const (
	appVersion        = "v1.6.0"
	WM_APP_CHANGED    = WM_APP + 1
	WM_TRAY           = WM_APP + 2
	WM_APP_SETTINGS   = WM_APP + 3
	WM_APP_THUMB      = WM_APP + 4
	WM_POWERBROADCAST = 0x0218

	timerOrganize  = 1
	timerRetry     = 2
	timerTrimMem   = 3
	hotkeyID       = 1
	hotkeySearchID = 2
	runKey         = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName        = "WinStacks"
)

var (
	hInstance               uintptr
	mainHwnd                uintptr
	dpi                     = 96
	scale                   = 1.0
	trayIcon                uintptr
	msgTaskbarCreated       uintptr
	testMode                bool
	firstRunPending         bool // 首次使用等待用户在设置页确认再整理，避免无预警搬走桌面文件
	activeHotkeyLabel       = "Alt + `"
	activeSearchHotkeyLabel = "Alt + Space"
	systemSleeping          bool // 电脑进入睡眠/合盖待机时置 true，暂停全部动画定时器
)

func main() {
	runtime.LockOSThread()
	debug.SetGCPercent(20)
	debug.SetMemoryLimit(32 << 20)
	defer recoverCrash("main")

	fDesktop := flag.String("desktop", "", "要整理的目录（测试用，默认是系统桌面）")
	fData := flag.String("data", "", "配置目录（测试用）")
	fElevateMove := flag.String("elevate-move", "", "内部参数：UAC 提权搬运公用桌面应用")
	fThumbWorker := flag.Bool("thumb-worker", false, "内部参数：短命缩略图提取进程")
	fTapAttach := flag.Bool("tap-attach", false, "内部参数：短命 Win11 任务栏透明附着进程")
	flag.Parse()
	if *fTapAttach {
		if flag.NArg() >= 2 {
			runTapAttachWorker(flag.Arg(0), flag.Arg(1))
		}
		return
	}
	if *fThumbWorker {
		runThumbWorker()
		return
	}
	if *fElevateMove != "" {
		runElevatedMoveWorker(*fElevateMove)
		return
	}
	testMode = *fDesktop != ""

	// 在创建任何窗口之前全局禁用 IME，彻底杜绝第三方输入法(如搜狗 30MB+)寄生注入本进程
	safeCall(pImmDisableIME, 0xFFFFFFFF)

	mutexName := "Local\\WinStacks.SingleInstance"
	if testMode {
		mutexName += ".Test"
	}
	_, _, err := pCreateMutexW.Call(0, 1, uintptr(unsafe.Pointer(u16(mutexName))))
	if e, ok := err.(syscall.Errno); ok && e == 183 { // ERROR_ALREADY_EXISTS
		messageBox("桌面叠放已经在运行了，可以在任务栏右下角的托盘里找到它。")
		return
	}

	safeCall(pSetProcessDpiAwarenessContext, ^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	if d, ok := safeCall(pGetDpiForSystem); ok && d > 0 {
		dpi = int(d)
		scale = float64(dpi) / 96
	}
	hInstance, _, _ = pGetModuleHandleW.Call(0)

	// 路径与配置
	if testMode {
		desktopDir, _ = filepath.Abs(*fDesktop)
	} else {
		desktopDir = knownFolder(folderIDDesktop)
		if desktopDir == "" {
			home, _ := os.UserHomeDir()
			desktopDir = filepath.Join(home, "Desktop")
		}
		publicDesktopDir = knownFolder(folderIDPublicDesktop)
	}
	if *fData != "" {
		dataDir, _ = filepath.Abs(*fData)
	} else {
		base, _ := os.UserConfigDir()
		dataDir = filepath.Join(base, "WinStacks")
	}
	cfgPath = filepath.Join(dataDir, "config.json")
	configOK := loadConfig()
	firstRun := !cfg.Initialized
	if firstRun && !testMode {
		firstRunPending = true
	} else if configOK && firstRun {
		cfg.Initialized = true
		saveConfig()
	}

	initFonts()
	loadThumbDiskCache()
	trayIcon = makeAppIcon(int(getSmIconSize()))

	mainCls := registerClass("WinStacksMain", 0, mainProc)
	mainHwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(mainCls)), uintptr(unsafe.Pointer(u16("WinStacks"))),
		0, 0, 0, 0, 0, 0, 0, hInstance, 0)
	msgTaskbarCreated, _, _ = pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	if cfg.AutoHide {
		panelCollapsed = true
	}
	createPanel()
	createPopup()
	createSearch()
	trayAdd()
	syncHotkey()
	applyTaskbarMode(false)

	if !testMode {
		if firstRun {
			setAutostart(true)
		} else if autostartEnabled() {
			setAutostart(true) // 程序挪了位置也能保持自启路径正确
		}
	}
	if !configOK {
		notify("配置文件格式有误", "已临时使用默认规则。可在托盘菜单「编辑分类规则」中修正。")
	} else if firstRunPending {
		// 首次使用不擅自搬动桌面文件：直接弹出可视化设置让用户看清规则并点「开始整理」
		showSettings()
	}

	startWatcher(desktopDir)
	if publicDesktopDir != "" && !strings.EqualFold(publicDesktopDir, desktopDir) {
		startWatcher(publicDesktopDir)
	}
	refreshAll()
	if !firstRunPending {
		pSetTimer.Call(mainHwnd, timerOrganize, 800, 0)
	}
	pSetTimer.Call(mainHwnd, timerTrimMem, 2500, 0)

	var m MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	hideVineBorder()
	cleanupTaskbar()
	pUnregisterHotKey.Call(mainHwnd, hotkeyID)
	pUnregisterHotKey.Call(mainHwnd, hotkeySearchID)
	pUnregisterHotKey.Call(mainHwnd, hotkeyShotID)
	trayDelete()
}

func syncHotkey() {
	if mainHwnd == 0 {
		return
	}
	pUnregisterHotKey.Call(mainHwnd, hotkeyID)
	pUnregisterHotKey.Call(mainHwnd, hotkeySearchID)
	if cfg.Hotkey {
		// 首选 Alt + `（左手单手最顺手且不冲突），若被占用自动回退 Win + Alt + D
		if r, _, _ := pRegisterHotKey.Call(mainHwnd, hotkeyID, MOD_ALT|MOD_NOREPEAT, VK_OEM_3); r != 0 {
			activeHotkeyLabel = "Alt + `"
		} else if r, _, _ := pRegisterHotKey.Call(mainHwnd, hotkeyID, MOD_WIN|MOD_ALT|MOD_NOREPEAT, 'D'); r != 0 {
			activeHotkeyLabel = "Win + Alt + D"
		}
	}
	if searchHotkeyEnabled() {
		// 全局秒搜首选 Alt + Space（Spotlight 手感），若被 PowerToys/uTools 占用自动回退 Win + Alt + S
		if r, _, _ := pRegisterHotKey.Call(mainHwnd, hotkeySearchID, MOD_ALT|MOD_NOREPEAT, VK_SPACE); r != 0 {
			activeSearchHotkeyLabel = "Alt + Space"
		} else if r, _, _ := pRegisterHotKey.Call(mainHwnd, hotkeySearchID, MOD_WIN|MOD_ALT|MOD_NOREPEAT, 'S'); r != 0 {
			activeSearchHotkeyLabel = "Win + Alt + S"
		}
	}
	syncShotHotkey()
}

func getSmIconSize() int32 {
	s, _, _ := pGetSystemMetrics.Call(SM_CXSMICON)
	if s == 0 {
		return 16
	}
	return int32(s)
}

func knownFolder(id GUID) string {
	var p uintptr
	hr, _, _ := pSHGetKnownFolderPath.Call(uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&p)))
	if hr != 0 || p == 0 {
		return ""
	}
	s := ptrToString(p)
	pCoTaskMemFree.Call(p)
	return s
}

// startWatcher 使用系统文件变更通知（不轮询，空闲时 0% CPU）。
func startWatcher(dir string) {
	go func() {
		defer recoverCrash("watcher")
		h, _, _ := pFindFirstChangeNotificationW.Call(uintptr(unsafe.Pointer(u16(dir))), 1, 0x1|0x2|0x8|0x10)
		if h == ^uintptr(0) || h == 0 {
			return
		}
		for {
			r, _, _ := pWaitForSingleObject.Call(h, 0xFFFFFFFF)
			if r != 0 {
				return
			}
			pPostMessageW.Call(mainHwnd, WM_APP_CHANGED, 0, 0)
			pFindNextChangeNotification.Call(h)
		}
	}()
}

func refreshAll() {
	refreshStacks()
	updatePanel()
	popupRefresh()
}

func runCycle(manual bool) {
	if cfg.AutoOrganize || manual {
		res := organize(manual)
		if len(res.Moved) > 0 {
			if cfg.Notify || manual {
				msg := res.summary()
				if res.NeedAuth > 0 {
					msg += "\n另有 " + itoa(res.NeedAuth) + " 个公用桌面应用需点「立即整理桌面」授权收纳。"
				} else if res.Pending > 0 {
					msg += "\n还有文件正在使用或刚放到桌面，稍后自动收纳。"
				}
				notify("桌面已整理", msg)
			}
		} else if manual {
			if res.NeedAuth > 0 {
				notify("桌面叠放", "有 "+itoa(res.NeedAuth)+" 个公用桌面应用未获得管理员授权，已保持在桌面。")
			} else if res.Pending > 0 {
				notify("桌面叠放", "有文件正在使用中（例如还开着 Word/Excel），关闭后会自动收纳。")
			} else {
				notify("桌面叠放", "桌面已经很整洁了 ✓")
			}
		}
		pKillTimer.Call(mainHwnd, timerRetry)
		if res.RetryMs > 0 && cfg.AutoOrganize {
			pSetTimer.Call(mainHwnd, timerRetry, uintptr(res.RetryMs), 0)
		}
	}
	refreshAll()
}

func mainProc(hwnd, msg, wp, lp uintptr) uintptr {
	defer recoverCrash("mainProc")
	switch uint32(msg) {
	case WM_APP_CHANGED:
		if !firstRunPending {
			pSetTimer.Call(hwnd, timerOrganize, 1500, 0) // 防抖：连续变化结束后再整理
		}
		return 0
	case WM_APP_SETTINGS:
		showSettings()
		return 0
	case WM_APP_THUMB:
		if !panelDragging {
			renderPanel()
		}
		if popupVisible {
			renderPopup()
		}
		if sideVisible {
			renderSide()
		}
		if searchVisible {
			renderSearch()
		}
		if wp == 1 && !popupVisible && !sideVisible && !searchVisible && !settingsVisible {
			pSetTimer.Call(hwnd, timerTrimMem, 1200, 0)
		}
		return 0
	case WM_HOTKEY:
		if wp == hotkeyID {
			toggleRaisePanel()
		} else if wp == hotkeySearchID {
			toggleSearch()
		} else if wp == hotkeyShotID {
			startScreenshot()
		}
		return 0
	case WM_TIMER:
		if wp == timerTaskbar {
			applyTaskbarAccentTick()
			return 0
		}
		pKillTimer.Call(hwnd, wp)
		switch wp {
		case timerOrganize, timerRetry:
			runCycle(false)
		case timerTrimMem:
			if !popupVisible && !sideVisible && !searchVisible && !settingsVisible {
				releaseTextSurf()
				trimMemory()
			}
		}
		return 0
	case WM_TRAY:
		switch uint32(lp & 0xFFFF) {
		case WM_LBUTTONUP:
			showSettings()
		case WM_RBUTTONUP:
			trayMenu()
		}
		return 0
	case WM_POWERBROADCAST:
		// 笔记本进入待机/睡眠时立即停止全部高频定时器，彻底放行系统深睡省电
		const (
			PBT_APMSUSPEND         = 0x0004
			PBT_APMRESUMESUSPEND   = 0x0007
			PBT_APMRESUMEAUTOMATIC = 0x0012
		)
		switch wp {
		case PBT_APMSUSPEND:
			systemSleeping = true
			stopPanelAnim()
			stopAutoHideWatch()
			hideVineBorder()
			pKillTimer.Call(hwnd, timerTaskbar)
		case PBT_APMRESUMESUSPEND, PBT_APMRESUMEAUTOMATIC:
			systemSleeping = false
			syncTodoTimer()
			applyTaskbarMode(false)
		}
		return 1
	case WM_SETTINGCHANGE, WM_DISPLAYCHANGE:
		if d, ok := safeCall(pGetDpiForSystem); ok && d > 0 && int(d) != dpi {
			dpi = int(d)
			scale = float64(dpi) / 96
			initFonts()
		}
		panelBackdrop = nil
		updatePanel()
		if taskbarMode() == "clear" || taskbarMode() == "blur" {
			applyTaskbarAccentTick()
		}
	case WM_DESTROY:
		hideVineBorder()
		cleanupTaskbar()
		pPostQuitMessage.Call(0)
		return 0
	default:
		if msg == msgTaskbarCreated && msgTaskbarCreated != 0 { // 资源管理器重启
			trayAdd()
			if panelHwnd == 0 {
				createPanel()
			} else if r, _, _ := pIsWindow.Call(panelHwnd); r == 0 {
				createPanel()
			}
			updatePanel()
			applyTaskbarMode(false)
		}
	}
	return defProc(hwnd, msg, wp, lp)
}

// ---------- 托盘 ----------

func trayData() NOTIFYICONDATAW {
	var d NOTIFYICONDATAW
	d.CbSize = uint32(unsafe.Sizeof(d))
	d.HWnd = mainHwnd
	d.UID = 1
	return d
}

func trayAdd() {
	d := trayData()
	d.UFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	d.UCallbackMessage = WM_TRAY
	d.HIcon = trayIcon
	tip := "桌面叠放 " + appVersion + " · 自动整理桌面"
	if testMode {
		tip = "桌面叠放 " + appVersion + "（测试模式）"
	}
	copyUTF16(d.SzTip[:], tip)
	pShellNotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(&d)))
}

func trayDelete() {
	d := trayData()
	pShellNotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(&d)))
}

func notify(title, text string) {
	d := trayData()
	d.UFlags = NIF_INFO
	d.DwInfoFlags = NIIF_INFO
	copyUTF16(d.SzInfoTitle[:], title)
	copyUTF16(d.SzInfo[:], text)
	pShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&d)))
}

func trayMenu() {
	hidePopup()
	auto := autostartEnabled()
	items := []menuItem{
		{ID: 34, Text: "屏幕截图（" + activeShotHotkeyLabel + "）"},
		{ID: 31, Text: "全局秒搜（" + activeSearchHotkeyLabel + "）"},
		{ID: 32, Text: "映射硬盘文件夹到叠放栏…"},
		{ID: 30, Text: "收纳设置…（应用/文件夹/横竖排）"},
		{ID: 1, Text: "立即整理桌面"},
		{},
		{ID: 2, Text: "自动收纳新文件", Checked: cfg.AutoOrganize},
		{ID: 3, Text: "显示桌面叠放栏", Checked: cfg.ShowPanel},
		{ID: 4, Text: "开机自动启动", Checked: auto, Disabled: testMode},
		{ID: 5, Text: "整理后显示通知", Checked: cfg.Notify},
		{},
		{ID: 24, Text: "排布：竖排（侧边栏）", Checked: !isHorizontal()},
		{ID: 25, Text: "排布：横排（Dock 样式）", Checked: isHorizontal()},
		{},
		{ID: 21, Text: "外观：苹果液态玻璃（清透无虚化）", Checked: cfg.Theme == "glass"},
		{ID: 22, Text: "外观：纯透明（无底框）", Checked: cfg.Theme == "clear"},
		{ID: 23, Text: "外观：深色通透玻璃", Checked: cfg.Theme == "frosted"},
		{},
		{ID: 40, Text: "原生任务栏：系统默认", Checked: taskbarMode() == "off"},
		{ID: 41, Text: "原生任务栏：全透明", Checked: taskbarMode() == "clear"},
		{ID: 42, Text: "原生任务栏：磨砂玻璃", Checked: taskbarMode() == "blur"},
		{ID: 43, Text: "原生任务栏：沉浸隐藏（滑底呼出）", Checked: taskbarMode() == "autohide"},
		{},
		{ID: 6, Text: "撤销上次整理", Disabled: len(loadHistory()) == 0},
	}
	if hasWinWallCompanion() {
		items = append(items, menuItem{ID: 45, Text: "动态壁纸（WinWall 联动）…"})
	}
	if len(cfg.Pinned) > 0 {
		items = append(items, menuItem{ID: 11, Text: "收纳桌面上保留的文件"})
	}
	items = append(items,
		menuItem{ID: 7, Text: "打开收纳文件夹"},
		menuItem{ID: 8, Text: "编辑分类规则…"},
		menuItem{ID: 9, Text: "重新加载规则"},
		menuItem{ID: 33, Text: "检查更新（当前 " + appVersion + "）"},
		menuItem{},
		menuItem{ID: 10, Text: "退出"},
	)
	switch trackMenu(mainHwnd, items) {
	case 34:
		startScreenshot()
	case 31:
		showSearch()
	case 32:
		if dir := pickFolderDialog(mainHwnd, "选择要映射到叠放栏的文件夹（不会搬动里面的文件）"); dir != "" {
			if addMappedDir(dir) {
				notify("已映射文件夹", "「"+baseName(dir)+"」已作为独立叠放加入 Dock，原文件位置不变。")
			}
		}
	case 33:
		checkForUpdatesAsync()
	case 30:
		showSettings()
	case 1:
		runCycle(true)
	case 2:
		cfg.AutoOrganize = !cfg.AutoOrganize
		saveConfig()
		if cfg.AutoOrganize {
			runCycle(false)
		}
	case 3:
		cfg.ShowPanel = !cfg.ShowPanel
		saveConfig()
		updatePanel()
	case 4:
		setAutostart(!auto)
	case 5:
		cfg.Notify = !cfg.Notify
		saveConfig()
	case 24:
		setLayout("vertical")
	case 25:
		setLayout("horizontal")
	case 21:
		setTheme("glass")
	case 22:
		setTheme("clear")
	case 23:
		setTheme("frosted")
	case 40:
		setTaskbarMode("off")
	case 41:
		setTaskbarMode("clear")
	case 42:
		setTaskbarMode("blur")
	case 43:
		setTaskbarMode("autohide")
	case 45:
		openWinWallCompanion()
	case 6:
		if n, ok := undoLast(); ok {
			notify("已撤销上次整理", itoa(n)+" 个文件已放回桌面，并会保持原位不再自动收纳。")
		}
		refreshAll()
	case 11:
		cfg.Pinned = nil
		saveConfig()
		runCycle(true)
	case 7:
		openArchive()
	case 8:
		saveConfig()
		shellOpen("notepad.exe", `"`+cfgPath+`"`)
	case 9:
		if loadConfig() {
			applyPanelTheme()
			applyPopupTheme()
			applySettingsTheme()
			syncHotkey()
			applyTaskbarMode(false)
			notify("桌面叠放", "规则已重新加载。")
		} else {
			notify("配置文件格式有误", "请检查 JSON 格式（逗号、引号）。已临时使用默认规则。")
		}
		runCycle(false)
	case 10:
		hidePopup()
		hideSettings()
		if settingsHwnd != 0 {
			pDestroyWindow.Call(settingsHwnd)
		}
		if panelHwnd != 0 {
			pDestroyWindow.Call(panelHwnd)
		}
		pDestroyWindow.Call(mainHwnd)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		return "-" + s
	}
	return s
}

// ---------- 开机自启（当前用户，无需管理员权限） ----------

func autostartEnabled() bool {
	var hk uintptr
	if r, _, _ := pRegOpenKeyExW.Call(HKEY_CURRENT_USR, uintptr(unsafe.Pointer(u16(runKey))), 0, KEY_QUERY_VALUE, uintptr(unsafe.Pointer(&hk))); r != 0 {
		return false
	}
	defer pRegCloseKey.Call(hk)
	var typ, size uint32
	r, _, _ := pRegQueryValueExW.Call(hk, uintptr(unsafe.Pointer(u16(runName))), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	return r == 0
}

func setAutostart(on bool) {
	var hk uintptr
	if r, _, _ := pRegOpenKeyExW.Call(HKEY_CURRENT_USR, uintptr(unsafe.Pointer(u16(runKey))), 0, KEY_SET_VALUE, uintptr(unsafe.Pointer(&hk))); r != 0 {
		return
	}
	defer pRegCloseKey.Call(hk)
	if on {
		exe, _ := os.Executable()
		v := syscall.StringToUTF16(`"` + exe + `"`)
		pRegSetValueExW.Call(hk, uintptr(unsafe.Pointer(u16(runName))), 0, REG_SZ, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2))
	} else {
		pRegDeleteValueW.Call(hk, uintptr(unsafe.Pointer(u16(runName))))
	}
}

// checkForUpdatesAsync 仅在用户主动点击「检查更新」时用系统 winhttp.dll 发一次轻量 HEAD 请求（自动走系统/公司代理，待机 100% 零联网）。
func checkForUpdatesAsync() {
	go func() {
		defer recoverCrash("checkForUpdates")
		loc := httpHeadLocation("github.com", "/hehao0020/WinStacks/releases/latest", "WinStacks/"+appVersion)
		idx := strings.LastIndex(loc, "/tag/")
		if idx < 0 {
			notify("检查更新失败", "暂时无法连接 GitHub，请检查网络后重试。")
			return
		}
		latest := strings.TrimSpace(loc[idx+5:])
		if latest == "" || strings.EqualFold(latest, appVersion) {
			notify("已是最新版本", "当前 WinStacks "+appVersion+" 已是最新版本 ✓")
			return
		}
		// 发现新版本：弹出系统确认框，点「是」直达 GitHub 下载页
		msg := "发现新版本 " + latest + "（当前版本 " + appVersion + "）\n\n是否打开 GitHub 下载最新版 WinStacks.exe？"
		r, _, _ := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(msg))), uintptr(unsafe.Pointer(u16("WinStacks 检查更新"))), 0x24) // MB_YESNO|MB_ICONQUESTION
		if r == 6 {                                                                                                              // IDYES
			shellOpen("https://github.com/hehao0020/WinStacks/releases/latest", "")
		}
	}()
}
