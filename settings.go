package main

// 毛玻璃风格「收纳设置」窗口：自由勾选应用/文件夹/文件类型，
// 双无级滑块（玻璃浓度 0~100% + 毛玻璃模糊度 0~100%）实时预览，亮白背景下自动增强文字可读性。

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unsafe"
)

type hitZone struct {
	id   string
	rect RECT
}

var (
	settingsHwnd      uintptr
	settingsCls       *uint16
	settingsSurf      GlassSurface
	settingsBackdrop  *BackdropSample // 打开前抓一帧 1/4 降采样背景，关窗即释放
	settingsVisible   bool
	settingsHover     string
	settingsTracking  bool
	settingsZones     []hitZone
	opacitySliderR    RECT
	blurSliderR       RECT
	growthSliderR     RECT
	activeSlider      string // "" / "opacity" / "blur" / "growth"
	lastSliderTick    time.Time
	settingsScroll    int32 // 中间设置区域的垂直滚动偏移（自适应 13/14/15.6 寸小屏笔记本）
	settingsMaxScroll int32
	settingsWorkArea  RECT // 当前打开设置窗所在显示器的真实工作区
)

var (
	colBlueOn      = argb(235, 52, 148, 255)
	colBlueOnHover = argb(248, 76, 164, 255)
	colCardIdle    = argb(30, 255, 255, 255)
	colCardChecked = argb(52, 255, 255, 255)
	colCardHover   = argb(64, 255, 255, 255)
	colTrackOff    = argb(62, 255, 255, 255)
)

func createSettings() {
	if settingsCls == nil {
		settingsCls = registerClass("WinStacksSettings", 0, settingsProc)
	}
	settingsHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED,
		uintptr(unsafe.Pointer(settingsCls)), uintptr(unsafe.Pointer(u16("收纳设置 - 桌面叠放"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInstance, 0)
	applySettingsTheme()
}

func applySettingsTheme() {
	if settingsHwnd == 0 {
		return
	}
	applyBackdrop(settingsHwnd, accentDisabled, 0, false)
	if settingsVisible {
		renderSettings()
	}
}

func settingsContentSize() (int32, int32) {
	w := sc(512)
	nTypes := len(cfg.Categories) + 1
	rows := (nTypes + 1) / 2
	extra := int32(0)
	if firstRunPending {
		extra = sc(44)
	}
	h := sc(50) + extra + sc(92) + sc(22) + int32(rows)*sc(44) + sc(6) + sc(650) + sc(54)
	return w, h
}

func settingsSize() (int32, int32) {
	w, h := settingsContentSize()
	wa := settingsWorkArea
	if wa.Right <= wa.Left || wa.Bottom <= wa.Top {
		wa = workAreaAt(cursorPos().X, cursorPos().Y)
	}
	maxW := wa.Right - wa.Left - sc(24)
	maxH := wa.Bottom - wa.Top - sc(24)
	if maxW > sc(360) && w > maxW {
		w = maxW
	}
	if maxH > sc(280) && h > maxH {
		h = maxH
	}
	return w, h
}

func clampSettingsScroll() {
	if settingsScroll < 0 {
		settingsScroll = 0
	}
	if settingsScroll > settingsMaxScroll {
		settingsScroll = settingsMaxScroll
	}
}

func showSettings() {
	hidePopup()
	if settingsHwnd == 0 {
		createSettings()
	}
	// 根据鼠标当前所在的显示器自适应工作区（完美兼容 15.6 寸笔记本与双屏外接 27 寸显示器）
	cur := cursorPos()
	settingsWorkArea = workAreaAt(cur.X, cur.Y)
	w, h := settingsSize()
	wa := settingsWorkArea
	x := wa.Left + (wa.Right-wa.Left-w)/2
	y := wa.Top + (wa.Bottom-wa.Top-h)/2
	if x < wa.Left+sc(8) {
		x = wa.Left + sc(8)
	}
	if y < wa.Top+sc(8) {
		y = wa.Top + sc(8)
	}

	if settingsVisible {
		pShowWindow.Call(settingsHwnd, SW_HIDE)
	}
	settingsScroll = 0
	// 显示前抓取背后画面，自动模糊并针对纯白窗口增强文字护眼对比度
	settingsBackdrop = captureBackdrop(x, y, w, h)
	pSetWindowPos.Call(settingsHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(w), uintptr(h), SWP_NOACTIVATE)
	settingsVisible = true
	settingsHover = ""
	activeSlider = ""
	renderSettings()
	pShowWindow.Call(settingsHwnd, SW_SHOWNORMAL)
	forceForeground(settingsHwnd)
}

func hideSettings() {
	if !settingsVisible {
		return
	}
	activeSlider = ""
	settingsVisible = false
	pShowWindow.Call(settingsHwnd, SW_HIDE)
	settingsSurf.release()
	settingsBackdrop = nil
	saveConfig()
	refreshAll()
	releaseTextSurf()
	trimMemory()
}

func settingsHit(x, y int32) string {
	for i := len(settingsZones) - 1; i >= 0; i-- {
		r := settingsZones[i].rect
		if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
			return settingsZones[i].id
		}
	}
	return ""
}

func updateSliderValue(kind string, x int32, force bool) {
	if !force && time.Since(lastSliderTick) < 16*time.Millisecond {
		return
	}
	lastSliderTick = time.Now()
	r := opacitySliderR
	if kind == "blur" {
		r = blurSliderR
	} else if kind == "growth" {
		r = growthSliderR
	}
	w := r.Right - r.Left
	if w <= 0 {
		return
	}
	v := int((x - r.Left) * 100 / w)
	if v < 0 {
		v = 0
	} else if v > 100 {
		v = 100
	}
	if kind == "blur" {
		setGlassBlur(v)
	} else if kind == "growth" {
		setTodoGrowthSpeed(v)
	} else {
		setGlassOpacity(v)
	}
}

func settingsProc(hwnd, msg, wp, lp uintptr) uintptr {
	defer recoverCrash("settingsProc")
	switch uint32(msg) {
	case WM_PAINT:
		var ps PAINTSTRUCT
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			handleSettingsClick("close")
		}
		return 0
	case WM_MOUSEWHEEL:
		if settingsMaxScroll > 0 {
			delta := int16(wp >> 16)
			step := sc(48)
			if delta > 0 {
				settingsScroll -= step
			} else if delta < 0 {
				settingsScroll += step
			}
			clampSettingsScroll()
			renderSettings()
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if activeSlider != "" {
			updateSliderValue(activeSlider, x, false)
			return 0
		}
		if !settingsTracking {
			tme := TRACKMOUSEEVENT{DwFlags: TME_LEAVE, HwndTrack: hwnd}
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			settingsTracking = true
		}
		if h := settingsHit(x, y); h != settingsHover {
			settingsHover = h
			renderSettings()
		}
		return 0
	case WM_MOUSELEAVE:
		settingsTracking = false
		if activeSlider == "" && settingsHover != "" {
			settingsHover = ""
			renderSettings()
		}
		return 0
	case WM_LBUTTONDOWN:
		x, y := lparamXY(lp)
		hit := settingsHit(x, y)
		if hit == "slider:opacity" {
			activeSlider = "opacity"
			pSetCapture.Call(hwnd)
			updateSliderValue("opacity", x, true)
			return 0
		}
		if hit == "slider:blur" {
			activeSlider = "blur"
			pSetCapture.Call(hwnd)
			updateSliderValue("blur", x, true)
			return 0
		}
		if hit == "slider:growth" {
			activeSlider = "growth"
			pSetCapture.Call(hwnd)
			updateSliderValue("growth", x, true)
			return 0
		}
		if y < sc(48) && hit == "" {
			// 原生 DWM 丝滑拖动，松手后不做 SW_HIDE/SW_SHOWNORMAL，彻底消除闪屏
			pSendMessageW.Call(hwnd, WM_NCLBUTTONDOWN, HTCAPTION, 0)
			return 0
		}
		return 0
	case WM_LBUTTONUP:
		if activeSlider != "" {
			kind := activeSlider
			x, _ := lparamXY(lp)
			updateSliderValue(kind, x, true)
			activeSlider = ""
			pReleaseCapture.Call()
			if kind == "growth" {
				// 松开「成长」滑块后重新从起始点播放生长效果，方便直观感受当前速度
				resetActiveTodoGrowth()
				syncTodoTimer()
			}
			saveConfig()
			return 0
		}
		x, y := lparamXY(lp)
		if id := settingsHit(x, y); id != "" && !strings.HasPrefix(id, "slider:") {
			handleSettingsClick(id)
		}
		return 0
	case WM_CAPTURECHANGED:
		if activeSlider != "" {
			activeSlider = ""
			saveConfig()
		}
		return 0
	case WM_DESTROY:
		settingsSurf.release()
		settingsBackdrop = nil
	}
	return defProc(hwnd, msg, wp, lp)
}

func handleSettingsClick(id string) {
	switch {
	case id == "close":
		if firstRunPending {
			// 新用户未点「开始整理」直接关闭设置：尊重用户选择，暂不自动搬动桌面文件
			firstRunPending = false
			cfg.Initialized = true
			cfg.AutoOrganize = false
			saveConfig()
			hideSettings()
			notify("桌面叠放已就绪", "尚未整理你的桌面。随时可在右下角托盘点「收纳设置…」或「立即整理桌面」开启。")
			return
		}
		hideSettings()
	case id == "toggle:apps":
		cfg.OrganizeApps = !cfg.OrganizeApps
		saveConfig()
		renderSettings()
	case id == "toggle:folders":
		cfg.OrganizeFolders = !cfg.OrganizeFolders
		saveConfig()
		renderSettings()
	case id == "toggle:other":
		cfg.OrganizeOther = !cfg.OrganizeOther
		saveConfig()
		renderSettings()
	case id == "toggle:autohide":
		setAutoHide(!cfg.AutoHide)
		renderSettings()
	case id == "toggle:hotkey":
		cfg.Hotkey = !cfg.Hotkey
		saveConfig()
		syncHotkey()
		renderSettings()
	case id == "toggle:search":
		cfg.SearchHotkey = boolPtr(!searchHotkeyEnabled())
		saveConfig()
		syncHotkey()
		renderSettings()
	case id == "btn:mapdir":
		if dir := pickFolderDialog(settingsHwnd, "选择要映射到叠放栏的文件夹（不会搬动里面的文件）"); dir != "" {
			if addMappedDir(dir) {
				notify("已映射文件夹", "「"+baseName(dir)+"」已作为独立叠放加入 Dock，原文件位置不变。")
			}
			renderSettings()
		}
	case strings.HasPrefix(id, "cat:"):
		name := strings.TrimPrefix(id, "cat:")
		for i := range cfg.Categories {
			if cfg.Categories[i].Name == name {
				cfg.Categories[i].setEnabled(!cfg.Categories[i].isEnabled())
				break
			}
		}
		saveConfig()
		renderSettings()
	case strings.HasPrefix(id, "theme:"):
		setTheme(strings.TrimPrefix(id, "theme:"))
		renderSettings()
	case strings.HasPrefix(id, "layout:"):
		setLayout(strings.TrimPrefix(id, "layout:"))
		renderSettings()
	case strings.HasPrefix(id, "label:"):
		setLabelMode(strings.TrimPrefix(id, "label:"))
		renderSettings()
	case strings.HasPrefix(id, "click:"):
		m := strings.TrimPrefix(id, "click:")
		if m == "single" || m == "double" {
			cfg.ClickMode = m
			saveConfig()
			renderSettings()
		}
	case strings.HasPrefix(id, "taskbar:"):
		setTaskbarMode(strings.TrimPrefix(id, "taskbar:"))
	case strings.HasPrefix(id, "todos:"):
		setTodoStyle(strings.TrimPrefix(id, "todos:"))
	case strings.HasPrefix(id, "todop:"):
		setTodoPosition(strings.TrimPrefix(id, "todop:"))
	case strings.HasPrefix(id, "anim:"):
		setAnimSpeed(strings.TrimPrefix(id, "anim:"))
	case strings.HasPrefix(id, "todoh:"):
		setTodoBounceHeight(strings.TrimPrefix(id, "todoh:"))
		updatePanel()
	case id == "toggle:todoesc":
		setTodoEscalate(!todoGlobalEscalate())
	case strings.HasPrefix(id, "delay:"):
		switch strings.TrimPrefix(id, "delay:") {
		case "2":
			cfg.DelaySeconds = 2
		case "5":
			cfg.DelaySeconds = 5
		case "30":
			cfg.DelaySeconds = 30
		case "300":
			cfg.DelaySeconds = 300
		}
		saveConfig()
		renderSettings()
	case id == "btn:json":
		saveConfig()
		shellOpen("notepad.exe", `"`+cfgPath+`"`)
	case id == "btn:release":
		n := releaseDisabledStacks()
		refreshAll()
		renderSettings()
		if n > 0 {
			notify("已放回桌面", fmt.Sprintf("已将 %d 个未启用分类的项目放回桌面。", n))
		} else {
			notify("桌面叠放", "当前没有需要放回桌面的未启用项。")
		}
	case id == "btn:apply":
		wasFirst := firstRunPending
		if wasFirst {
			firstRunPending = false
			cfg.Initialized = true
			cfg.AutoOrganize = true
		}
		saveConfig()
		hideSettings()
		runCycle(true)
		if wasFirst && hasPanelItems() {
			notify("桌面已整理完成", "文件全部安全保存在桌面「"+cfg.ArchiveFolder+"」中，底部叠放栏可随时展开，托盘支持一键撤销还原。")
		}
	case id == "btn:update":
		checkForUpdatesAsync()
	}
}

func extsSummary(exts []string) string {
	parts := make([]string, 0, 3)
	for _, e := range exts {
		s := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(e), "."))
		if s != "" {
			parts = append(parts, s)
			if len(parts) == 3 {
				break
			}
		}
	}
	return strings.Join(parts, " · ")
}

func renderSettings() {
	if settingsHwnd == 0 {
		return
	}
	w, h := settingsSize()
	_, contentH := settingsContentSize()
	headerH := sc(48)
	footerH := sc(52)
	bodyViewH := h - headerH - footerH
	bodyContentH := contentH - headerH - footerH
	settingsMaxScroll = max(int32(0), bodyContentH-bodyViewH)
	clampSettingsScroll()

	isDark := cfg.Theme == "frosted"
	// 设置窗保底柔和浓度与用户自调模糊度，在任何亮白/杂乱窗口上方字迹都清清楚楚
	effBlur := cfg.GlassBlur
	if effBlur == 0 && settingsBackdrop != nil && settingsBackdrop.avgLum > 140 {
		effBlur = 18 // 仅在纯白窗口上方轻柔去噪保护字迹清晰
	}
	cv := settingsSurf.prepare(w, h, float64(sc(22)), min(cfg.GlassOpacity+22, 100), effBlur, isDark, false, settingsBackdrop)
	if cv == nil {
		return
	}

	zones := make([]hitZone, 0, 40)
	addFixedZone := func(id string, l, t, r, b int32) {
		zones = append(zones, hitZone{id: id, rect: RECT{l, t, r, b}})
	}
	// 中间可滚动区域点击热区自动裁剪到 [headerH, h-footerH]，防止隐蔽区误点
	addZone := func(id string, l, t, r, b int32) {
		if b <= headerH || t >= h-footerH {
			return
		}
		if t < headerH {
			t = headerH
		}
		if b > h-footerH {
			b = h - footerH
		}
		zones = append(zones, hitZone{id: id, rect: RECT{l, t, r, b}})
	}

	pad := sc(20)
	// 先裁剪中间可滚动内容区，确保顶栏「×」关闭按钮与底栏「应用并整理」永远固定可见！
	cv.setClip(0, headerH, w, h-footerH)
	y := sc(55) - settingsScroll
	if firstRunPending {
		// 首次使用防惊吓安全提示条：明确说明不会乱动文件、文件去向与一键撤销能力
		bx0, by0, bx1, by1 := pad, y, w-pad, y+sc(36)
		cv.fillRound(float64(bx0), float64(by0), float64(bx1), float64(by1), float64(sc(10)), argb(72, 46, 134, 245))
		cv.strokeRound(float64(bx0)+0.5, float64(by0)+0.5, float64(bx1)-0.5, float64(by1)-0.5, float64(sc(10)), 1.0, argb(140, 148, 206, 255))
		tip := "首次使用：选好分类后点右下角「开始整理」· 文件存于桌面「" + cfg.ArchiveFolder + "」，随时可撤销"
		cv.drawText(tip, bx0+sc(10), by0, bx1-sc(10), by1, fontSmall, colTextWhite, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		y += sc(44)
	}

	// ---------- 2. 应用与文件夹 ----------
	cv.drawText("应用与文件夹（可选）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(22)

	gap := sc(12)
	cardW := (w - pad*2 - gap) / 2
	cardH := sc(54)
	drawToggleCard(cv, addZone, "toggle:apps", pad, y, cardW, cardH, "应用与快捷方式", "含公用桌面全部软件图标", cfg.OrganizeApps)
	drawToggleCard(cv, addZone, "toggle:folders", pad+cardW+gap, y, cardW, cardH, "桌面文件夹", "收纳普通文件夹(保护收纳目录)", cfg.OrganizeFolders)
	y += cardH + sc(12)

	// ---------- 3. 文件类型 ----------
	cv.drawText("文件类型（点击勾选或取消）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(22)

	type checkItem struct {
		id, title, sub string
		checked        bool
	}
	items := make([]checkItem, 0, len(cfg.Categories)+1)
	for i := range cfg.Categories {
		c := &cfg.Categories[i]
		items = append(items, checkItem{
			id:      "cat:" + c.Name,
			title:   c.Name,
			sub:     extsSummary(c.Exts),
			checked: c.isEnabled(),
		})
	}
	items = append(items, checkItem{
		id:      "toggle:other",
		title:   "其他与无后缀",
		sub:     "无后缀及未分类散落文件",
		checked: cfg.OrganizeOther,
	})

	rowH := sc(38)
	rowGap := sc(6)
	for i, it := range items {
		col := int32(i % 2)
		row := int32(i / 2)
		cx := pad + col*(cardW+gap)
		cy := y + row*(rowH+rowGap)
		drawCheckCard(cv, addZone, it.id, cx, cy, cardW, rowH, it.title, it.sub, it.checked)
	}
	rows := int32((len(items) + 1) / 2)
	y += rows*(rowH+rowGap) + sc(6)

	// ---------- 4. 外观与排布（Dock 样式与毛玻璃） ----------
	cv.drawText("外观与排布（Dock 样式与毛玻璃）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(22)

	segX := pad + sc(48)
	segGap := sc(8)
	layW := (w - pad - segX - segGap) / 2
	segW := (w - pad - segX - segGap*2) / 3

	// 排布
	cv.drawText("排布", pad, y, pad+sc(44), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	drawPill(cv, addZone, "layout:vertical", segX, y, layW, sc(28), "竖排（侧边栏）", !isHorizontal())
	drawPill(cv, addZone, "layout:horizontal", segX+layW+segGap, y, layW, sc(28), "横排（Dock 样式）", isHorizontal())
	y += sc(34)

	// 外观
	cv.drawText("外观", pad, y, pad+sc(44), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	themes := []struct{ id, label string }{
		{"theme:glass", "液态毛玻璃"},
		{"theme:clear", "纯透明无框"},
		{"theme:frosted", "深色磨砂"},
	}
	for i, th := range themes {
		x0 := segX + int32(i)*(segW+segGap)
		drawPill(cv, addZone, th.id, x0, y, segW, sc(28), th.label, "theme:"+cfg.Theme == th.id)
	}
	y += sc(32)

	// 滑块 1：毛玻璃模糊度 (0% ~ 100%)
	blurSliderR = drawSliderRow(cv, addZone, "slider:blur", "模糊", pad, segX, w-pad, y, cfg.GlassBlur, activeSlider == "blur")
	y += sc(30)

	// 滑块 2：玻璃浓度/透明度 (0% ~ 100%)
	opacitySliderR = drawSliderRow(cv, addZone, "slider:opacity", "浓度", pad, segX, w-pad, y, cfg.GlassOpacity, activeSlider == "opacity")
	y += sc(32)

	// 名称显示方式
	cv.drawText("名称", pad, y, pad+sc(44), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	labels := []struct{ id, label string }{
		{"label:hover", "悬停显示"},
		{"label:always", "始终显示"},
		{"label:never", "不显示"},
	}
	curLM := labelMode()
	for i, lb := range labels {
		x0 := segX + int32(i)*(segW+segGap)
		drawPill(cv, addZone, lb.id, x0, y, segW, sc(28), lb.label, "label:"+curLM == lb.id)
	}
	y += sc(34)

	// 原生任务栏配套（自定义开关：系统默认 / 透明 / 磨砂 / 沉浸隐藏）
	cv.drawText("任务栏", pad, y, pad+sc(46), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	tbModes := []struct{ id, label string }{
		{"taskbar:off", "系统默认"},
		{"taskbar:clear", "全透明"},
		{"taskbar:blur", "磨砂"},
		{"taskbar:autohide", "沉浸隐藏"},
	}
	tbW := (w - pad - segX - segGap*3) / 4
	curTB := taskbarMode()
	for i, tm := range tbModes {
		x0 := segX + int32(i)*(tbW+segGap)
		drawPill(cv, addZone, tm.id, x0, y, tbW, sc(28), tm.label, "taskbar:"+curTB == tm.id)
	}
	y += sc(38)

	// ---------- 5. 待办提醒（撞方块 / 攀天藤） ----------
	cv.fillRect(pad, y-sc(4), w-pad, y-sc(3), colGlassHair)
	cv.drawText("待办提醒（右键 Dock 图标设待办，每项可独立选样式）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(22)

	// 新建待办默认提醒样式（二选一：撞方块蹦金币 / 攀天藤）
	cv.drawText("样式", pad, y, pad+sc(46), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	todoStyles := []struct{ id, label string }{
		{"todos:coin", "撞方块蹦金币"},
		{"todos:vine", "攀天藤"},
	}
	tsW := (w - pad - segX - segGap) / 2
	curTS := todoStyleMode()
	for i, ts := range todoStyles {
		x0 := segX + int32(i)*(tsW+segGap)
		drawPill(cv, addZone, ts.id, x0, y, tsW, sc(28), ts.label, "todos:"+curTS == ts.id)
	}
	y += sc(34)

	// 待办区自定义位置（左侧 / 中间 / 右侧）
	cv.drawText("位置", pad, y, pad+sc(46), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	todoPos := []struct{ id, label string }{
		{"todop:left", "最左侧"},
		{"todop:center", "中间"},
		{"todop:right", "最右侧"},
	}
	curTP := todoPositionMode()
	for i, tp := range todoPos {
		x0 := segX + int32(i)*(segW+segGap)
		drawPill(cv, addZone, tp.id, x0, y, segW, sc(28), tp.label, "todop:"+curTP == tp.id)
	}
	y += sc(34)

	// 待办弹跳高度（三档：低 / 中 / 高 + 自动调高开关，含临界上限）
	cv.drawText("高度", pad, y, pad+sc(46), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	todoHs := []struct{ id, label string }{
		{"todoh:low", "低"},
		{"todoh:medium", "中"},
		{"todoh:high", "高"},
	}
	escW := sc(80)
	thW := (w - pad - segX - escW - segGap*3) / 3
	curTH := todoBounceHeightMode()
	for i, th := range todoHs {
		x0 := segX + int32(i)*(thW+segGap)
		drawPill(cv, addZone, th.id, x0, y, thW, sc(28), th.label, "todoh:"+curTH == th.id)
	}
	drawPill(cv, addZone, "toggle:todoesc", w-pad-escW, y, escW, sc(28), "自动调高", todoGlobalEscalate())
	y += sc(34)

	// 动画速度（影响 Dock 放大与待办撞方块/攀天藤节奏）
	cv.drawText("动画", pad, y, pad+sc(46), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	animModes := []struct{ id, label string }{
		{"anim:slow", "慢"},
		{"anim:normal", "中"},
		{"anim:fast", "快"},
	}
	curAS := animSpeedMode()
	for i, am := range animModes {
		x0 := segX + int32(i)*(segW+segGap)
		drawPill(cv, addZone, am.id, x0, y, segW, sc(28), am.label, "anim:"+curAS == am.id)
	}
	y += sc(32)

	// 滑块 0：待办变大/变长无级成长速度 (0% ~ 100%，最高 60×)
	growthSliderR = drawSliderRow(cv, addZone, "slider:growth", "成长", pad, segX, w-pad, y, todoGrowthSpeedVal(), activeSlider == "growth")
	y += sc(38)

	// ---------- 6. 交互与收纳（打开方式 / 延迟 / 快捷入口） ----------
	cv.fillRect(pad, y-sc(4), w-pad, y-sc(3), colGlassHair)
	cv.drawText("交互与收纳（打开方式、延迟与快捷功能）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(22)

	// 文件/文件夹打开方式
	cv.drawText("打开", pad, y, pad+sc(44), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	drawPill(cv, addZone, "click:single", segX, y, layW, sc(28), "单击直接打开", !isDoubleClickOpen())
	drawPill(cv, addZone, "click:double", segX+layW+segGap, y, layW, sc(28), "双击打开（单击选中）", isDoubleClickOpen())
	y += sc(34)

	// 延迟
	cv.drawText("延迟", pad, y, pad+sc(44), y+sc(28), fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	delays := []struct {
		sec   int
		id    string
		label string
	}{
		{2, "delay:2", "2 秒"},
		{5, "delay:5", "5 秒"},
		{30, "delay:30", "30 秒"},
		{300, "delay:300", "5 分钟"},
	}
	dW := (w - pad - segX - segGap*3) / 4
	for i, dl := range delays {
		x0 := segX + int32(i)*(dW+segGap)
		drawPill(cv, addZone, dl.id, x0, y, dW, sc(28), dl.label, cfg.DelaySeconds == dl.sec)
	}
	y += sc(36)

	// 四个实用交互开关/入口
	hkSub := "按 " + activeHotkeyLabel + " 随时浮出叠放栏"
	drawToggleCard(cv, addZone, "toggle:autohide", pad, y, cardW, sc(50), "自动贴边收起", "滑过 0ms 浮出，移开 3 秒收起", cfg.AutoHide)
	drawToggleCard(cv, addZone, "toggle:hotkey", pad+cardW+gap, y, cardW, sc(50), "快捷键呼出叠放栏", hkSub, cfg.Hotkey)
	y += sc(58)
	sSub := "按 " + activeSearchHotkeyLabel + " 跨全部分类秒搜"
	drawToggleCard(cv, addZone, "toggle:search", pad, y, cardW, sc(50), "全局秒搜弹窗", sSub, searchHotkeyEnabled())
	mapSub := fmt.Sprintf("已映射 %d 个目录（点此新增）", len(cfg.MappedDirs))
	drawToggleCard(cv, addZone, "btn:mapdir", pad+cardW+gap, y, cardW, sc(50), "映射硬盘文件夹…", mapSub, len(cfg.MappedDirs) > 0)

	// 若内容超出当前屏幕高度，右侧绘制精致细圆角滚动条
	cv.resetClip()
	if settingsMaxScroll > 0 {
		trackTop := float64(headerH + sc(6))
		trackBot := float64(h - footerH - sc(6))
		trackH := trackBot - trackTop
		thumbH := math.Max(float64(sc(28)), trackH*float64(bodyViewH)/float64(bodyContentH))
		thumbY := trackTop + (trackH-thumbH)*float64(settingsScroll)/float64(settingsMaxScroll)
		tx := float64(w - sc(8))
		cv.fillRound(tx, thumbY, tx+float64(sc(4)), thumbY+thumbH, float64(sc(2)), argb(125, 255, 255, 255))
	}

	// ---------- 固定顶部标题栏（永远可见、任何小屏笔记本都能点到 × 关闭） ----------
	cv.drawText("收纳设置", pad, sc(10), pad+sc(100), sc(36), fontTitle, colTextWhite, 165, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	cv.drawText("定制规则、毛玻璃与交互", pad+sc(84), sc(12), w-sc(168), sc(36), fontSmall, colTextSub, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	closeR := RECT{w - sc(42), sc(10), w - sc(14), sc(38)}
	addFixedZone("close", closeR.Left, closeR.Top, closeR.Right, closeR.Bottom)
	if settingsHover == "close" {
		cv.fillRound(float64(closeR.Left), float64(closeR.Top), float64(closeR.Right), float64(closeR.Bottom), float64(sc(8)), colGlassHover)
	}
	cv.drawText("×", closeR.Left, closeR.Top-sc(1), closeR.Right, closeR.Bottom, fontTitle, colTextWhite, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	updLabel := appVersion + " · 检查更新"
	updW := textWidth(updLabel, fontSmall) + sc(16)
	updR := RECT{closeR.Left - updW - sc(8), sc(12), closeR.Left - sc(8), sc(36)}
	addFixedZone("btn:update", updR.Left, updR.Top, updR.Right, updR.Bottom)
	uBg := argb(28, 255, 255, 255)
	if settingsHover == "btn:update" {
		uBg = colGlassHover
	}
	cv.fillRound(float64(updR.Left), float64(updR.Top), float64(updR.Right), float64(updR.Bottom), float64(sc(8)), uBg)
	cv.strokeRound(float64(updR.Left)+0.5, float64(updR.Top)+0.5, float64(updR.Right)-0.5, float64(updR.Bottom)-0.5, float64(sc(8)), 1.0, colGlassHair)
	cv.drawText(updLabel, updR.Left, updR.Top, updR.Right, updR.Bottom, fontSmall, colTextSub, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	cv.fillRect(pad, sc(47), w-pad, sc(48), colGlassHair)

	// ---------- 固定底部操作栏 ----------
	footY := h - footerH
	cv.fillRect(pad, footY, w-pad, footY+1, colGlassHair)

	btnY := footY + sc(9)
	btnH := sc(34)
	drawGhostBtn(cv, addFixedZone, "btn:json", pad, btnY, sc(112), btnH, "高级规则(JSON)")
	releaseLabel := "放回未启用项"
	if hasDisabledItems() {
		releaseLabel = "放回未启用项 •"
	}
	drawGhostBtn(cv, addFixedZone, "btn:release", pad+sc(120), btnY, sc(112), btnH, releaseLabel)

	applyW := sc(124)
	applyX := w - pad - applyW
	addFixedZone("btn:apply", applyX, btnY, applyX+applyW, btnY+btnH)
	bg := colBlueOn
	if settingsHover == "btn:apply" {
		bg = colBlueOnHover
	}
	cv.fillRound(float64(applyX), float64(btnY), float64(applyX+applyW), float64(btnY+btnH), float64(sc(9)), bg)
	cv.strokeRound(float64(applyX)+0.5, float64(btnY)+0.5, float64(applyX+applyW)-0.5, float64(btnY+btnH)-0.5, float64(sc(9)), 1.0, argb(90, 255, 255, 255))
	applyLabel := "应用并整理"
	if firstRunPending {
		applyLabel = "开始整理"
	}
	cv.drawText(applyLabel, applyX, btnY, applyX+applyW, btnY+btnH, fontLabel, colTextWhite, 90, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	settingsZones = zones
	cv.presentLayered(settingsHwnd)
}

func drawSliderRow(cv *Canvas, addZone func(string, int32, int32, int32, int32), id, label string, pad, segX, rightEdge, y int32, val int, dragging bool) RECT {
	rowH := sc(26)
	cv.drawText(label, pad, y, pad+sc(44), y+rowH, fontName, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	valW := sc(40)
	trL := segX + sc(6)
	trR := rightEdge - valW - sc(8)
	trCY := y + rowH/2
	r := RECT{trL, y, trR, y + rowH}
	addZone(id, trL-sc(8), y, trR+sc(8), y+rowH)

	trH := float64(sc(5))
	cv.fillRound(float64(trL), float64(trCY)-trH*0.5, float64(trR), float64(trCY)+trH*0.5, trH*0.5, argb(68, 255, 255, 255))
	knobX := float64(trL) + float64(trR-trL)*float64(val)/100.0
	if knobX > float64(trL)+2 {
		cv.fillRound(float64(trL), float64(trCY)-trH*0.5, knobX, float64(trCY)+trH*0.5, trH*0.5, colBlueOn)
	}
	knobR := float64(sc(7))
	if settingsHover == id || dragging {
		knobR = float64(sc(8))
	}
	cv.drawSoftShadow(knobX-knobR, float64(trCY)-knobR+1, knobX+knobR, float64(trCY)+knobR+1, knobR, float64(sc(4)), 80)
	cv.fillCircle(knobX, float64(trCY), knobR, argb(252, 255, 255, 255))
	cv.drawText(fmt.Sprintf("%d%%", val), rightEdge-valW, y, rightEdge, y+rowH, fontName, colTextWhite, 145, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	return r
}

func drawToggleCard(cv *Canvas, addZone func(string, int32, int32, int32, int32), id string, x, y, w, h int32, title, sub string, on bool) {
	addZone(id, x, y, x+w, y+h)
	bg := colCardIdle
	border := colGlassHair
	if on {
		bg = colCardChecked
		border = colGlassBorder
	}
	if settingsHover == id {
		bg = colCardHover
	}
	cv.fillRound(float64(x), float64(y), float64(x+w), float64(y+h), float64(sc(11)), bg)
	cv.strokeRound(float64(x)+0.5, float64(y)+0.5, float64(x+w)-0.5, float64(y+h)-0.5, float64(sc(11)), 1.0, border)

	tw := sc(40)
	cv.drawText(title, x+sc(12), y+sc(6), x+w-tw-sc(12), y+sc(25), fontLabel, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	cv.drawText(sub, x+sc(12), y+sc(25), x+w-tw-sc(10), y+h-sc(5), fontSmall, colTextSub, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

	swW := float64(sc(36))
	swH := float64(sc(20))
	sx := float64(x+w-sc(11)) - swW
	sy := float64(y) + (float64(h)-swH)*0.5
	trackCol := colTrackOff
	if on {
		trackCol = colBlueOn
	}
	cv.fillRound(sx, sy, sx+swW, sy+swH, swH*0.5, trackCol)
	knobR := swH*0.5 - float64(sc(2))
	knobCX := sx + swH*0.5
	if on {
		knobCX = sx + swW - swH*0.5
	}
	cv.fillCircle(knobCX, sy+swH*0.5, knobR, argb(250, 255, 255, 255))
}

func drawCheckCard(cv *Canvas, addZone func(string, int32, int32, int32, int32), id string, x, y, w, h int32, title, sub string, checked bool) {
	addZone(id, x, y, x+w, y+h)
	bg := colCardIdle
	border := colGlassHair
	if checked {
		bg = colCardChecked
		border = colGlassBorder
	}
	if settingsHover == id {
		bg = colCardHover
	}
	cv.fillRound(float64(x), float64(y), float64(x+w), float64(y+h), float64(sc(10)), bg)
	cv.strokeRound(float64(x)+0.5, float64(y)+0.5, float64(x+w)-0.5, float64(y+h)-0.5, float64(sc(10)), 1.0, border)

	box := float64(sc(16))
	bx := float64(x + sc(11))
	by := float64(y) + (float64(h)-box)*0.5
	if checked {
		cv.fillRound(bx, by, bx+box, by+box, float64(sc(5)), colBlueOn)
		cv.drawCheckmark(bx+box*0.5, by+box*0.5, box*0.66, float64(sc(2)), argb(255, 255, 255, 255))
	} else {
		cv.strokeRound(bx+0.5, by+0.5, bx+box-0.5, by+box-0.5, float64(sc(5)), 1.2, argb(135, 255, 255, 255))
	}

	tx := x + sc(36)
	cv.drawText(title, tx, y+sc(2), x+w-sc(8), y+sc(20), fontLabel, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
	cv.drawText(sub, tx, y+sc(19), x+w-sc(8), y+h-sc(2), fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
}

func drawPill(cv *Canvas, addZone func(string, int32, int32, int32, int32), id string, x, y, w, h int32, label string, active bool) {
	addZone(id, x, y, x+w, y+h)
	bg := colCardIdle
	border := colGlassHair
	if active {
		bg = colBlueOn
		border = argb(120, 255, 255, 255)
	} else if settingsHover == id {
		bg = colCardHover
	}
	cv.fillRound(float64(x), float64(y), float64(x+w), float64(y+h), float64(sc(8)), bg)
	cv.strokeRound(float64(x)+0.5, float64(y)+0.5, float64(x+w)-0.5, float64(y+h)-0.5, float64(sc(8)), 1.0, border)
	cv.drawText(label, x, y, x+w, y+h, fontName, colTextWhite, 140, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}

func drawGhostBtn(cv *Canvas, addZone func(string, int32, int32, int32, int32), id string, x, y, w, h int32, label string) {
	addZone(id, x, y, x+w, y+h)
	bg := colCardIdle
	if settingsHover == id {
		bg = colCardHover
	}
	cv.fillRound(float64(x), float64(y), float64(x+w), float64(y+h), float64(sc(8)), bg)
	cv.strokeRound(float64(x)+0.5, float64(y)+0.5, float64(x+w)-0.5, float64(y+h)-0.5, float64(sc(8)), 1.0, colGlassHair)
	cv.drawText(label, x, y, x+w, y+h, fontSmall, colTextWhite, 140, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}
