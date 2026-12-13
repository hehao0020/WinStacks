package main

// 毛玻璃风格「收纳设置」窗口：自由勾选应用/文件夹/文件类型，
// 无级透明度滑块实时预览、横竖排布、自动贴边收起与全局快捷键开关。

import (
	"fmt"
	"strings"
	"unsafe"
)

type hitZone struct {
	id   string
	rect RECT
}

var (
	settingsHwnd     uintptr
	settingsCls      *uint16
	settingsSurf     GlassSurface
	settingsVisible  bool
	settingsHover    string
	settingsTracking bool
	settingsZones    []hitZone
	sliderRect       RECT
	sliderDragging   bool
)

var (
	colBlueOn      = argb(235, 52, 148, 255)
	colBlueOnHover = argb(248, 76, 164, 255)
	colCardIdle    = argb(24, 255, 255, 255)
	colCardChecked = argb(46, 255, 255, 255)
	colCardHover   = argb(58, 255, 255, 255)
	colTrackOff    = argb(56, 255, 255, 255)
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
	// 关闭发灰虚化，改用苹果大圆角清透液态玻璃
	applyBackdrop(settingsHwnd, accentDisabled, 0, false)
	if settingsVisible {
		renderSettings()
	}
}

func settingsSize() (int32, int32) {
	w := sc(508)
	nTypes := len(cfg.Categories) + 1
	rows := (nTypes + 1) / 2
	// 顶栏(52) + 应用文件夹(96) + 文件类型(24+rows*46+8) + 外观排布滑块开关(24+40+40+38+40+54+10) + 底栏(56)
	h := sc(52) + sc(96) + sc(24) + int32(rows)*sc(46) + sc(8) + sc(246) + sc(56)
	return w, h
}

func showSettings() {
	hidePopup()
	if settingsHwnd == 0 {
		createSettings()
	}
	applySettingsTheme()
	w, h := settingsSize()
	var wa RECT
	pSystemParametersInfoW.Call(SPI_GETWORKAREA, 0, uintptr(unsafe.Pointer(&wa)), 0)
	x := wa.Left + (wa.Right-wa.Left-w)/2
	y := wa.Top + (wa.Bottom-wa.Top-h)/2
	pSetWindowPos.Call(settingsHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(w), uintptr(h), SWP_NOACTIVATE)
	settingsVisible = true
	settingsHover = ""
	sliderDragging = false
	renderSettings()
	pShowWindow.Call(settingsHwnd, SW_SHOWNORMAL)
	forceForeground(settingsHwnd)
}

func hideSettings() {
	if !settingsVisible {
		return
	}
	sliderDragging = false
	settingsVisible = false
	pShowWindow.Call(settingsHwnd, SW_HIDE)
	settingsSurf.release()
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

func updateSliderFromX(x int32) {
	w := sliderRect.Right - sliderRect.Left
	if w <= 0 {
		return
	}
	v := int((x-sliderRect.Left)*100/w + 0)
	if v < 0 {
		v = 0
	} else if v > 100 {
		v = 100
	}
	setGlassOpacity(v)
}

func settingsProc(hwnd, msg, wp, lp uintptr) uintptr {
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
			hideSettings()
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if sliderDragging {
			updateSliderFromX(x)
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
		if !sliderDragging && settingsHover != "" {
			settingsHover = ""
			renderSettings()
		}
		return 0
	case WM_LBUTTONDOWN:
		x, y := lparamXY(lp)
		if settingsHit(x, y) == "slider:opacity" {
			sliderDragging = true
			pSetCapture.Call(hwnd)
			updateSliderFromX(x)
			return 0
		}
		if y < sc(50) && settingsHit(x, y) == "" {
			pSendMessageW.Call(hwnd, WM_NCLBUTTONDOWN, HTCAPTION, 0)
			return 0
		}
		return 0
	case WM_LBUTTONUP:
		if sliderDragging {
			sliderDragging = false
			pReleaseCapture.Call()
			saveConfig()
			return 0
		}
		x, y := lparamXY(lp)
		if id := settingsHit(x, y); id != "" && id != "slider:opacity" {
			handleSettingsClick(id)
		}
		return 0
	case WM_CAPTURECHANGED:
		if sliderDragging {
			sliderDragging = false
			saveConfig()
		}
		return 0
	case WM_DESTROY:
		settingsSurf.release()
	}
	return defProc(hwnd, msg, wp, lp)
}

func handleSettingsClick(id string) {
	switch {
	case id == "close":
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
		saveConfig()
		hideSettings()
		runCycle(true)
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
	isDark := cfg.Theme == "frosted"
	cv := settingsSurf.prepare(w, h, float64(sc(22)), min(cfg.GlassOpacity+18, 100), isDark, false)
	if cv == nil {
		return
	}

	zones := make([]hitZone, 0, 32)
	addZone := func(id string, l, t, r, b int32) {
		zones = append(zones, hitZone{id: id, rect: RECT{l, t, r, b}})
	}

	pad := sc(20)

	// ---------- 1. 顶部标题栏 ----------
	cv.drawText("收纳设置", pad, sc(11), pad+sc(120), sc(37), fontTitle, colTextWhite, 150, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	cv.drawText("自定义收纳规则、无级透明度与交互习惯", pad+sc(84), sc(13), w-sc(56), sc(37), fontSmall, colTextSub, 130, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	closeR := RECT{w - sc(42), sc(11), w - sc(14), sc(39)}
	addZone("close", closeR.Left, closeR.Top, closeR.Right, closeR.Bottom)
	if settingsHover == "close" {
		cv.fillRound(float64(closeR.Left), float64(closeR.Top), float64(closeR.Right), float64(closeR.Bottom), float64(sc(8)), colGlassHover)
	}
	cv.drawText("×", closeR.Left, closeR.Top-sc(1), closeR.Right, closeR.Bottom, fontTitle, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	cv.fillRect(pad, sc(49), w-pad, sc(50), colGlassHair)

	y := sc(58)

	// ---------- 2. 分区一：应用与文件夹 ----------
	cv.drawText("应用与文件夹（可选）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(24)

	gap := sc(12)
	cardW := (w - pad*2 - gap) / 2
	cardH := sc(56)
	drawToggleCard(cv, addZone, "toggle:apps", pad, y, cardW, cardH, "应用与快捷方式", "含公用桌面全部软件图标", cfg.OrganizeApps)
	drawToggleCard(cv, addZone, "toggle:folders", pad+cardW+gap, y, cardW, cardH, "桌面文件夹", "收纳普通文件夹(保护收纳目录)", cfg.OrganizeFolders)
	y += cardH + sc(14)

	// ---------- 3. 分区二：文件类型 ----------
	cv.drawText("文件类型（点击勾选或取消）", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(24)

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

	rowH := sc(40)
	rowGap := sc(6)
	for i, it := range items {
		col := int32(i % 2)
		row := int32(i / 2)
		cx := pad + col*(cardW+gap)
		cy := y + row*(rowH+rowGap)
		drawCheckCard(cv, addZone, it.id, cx, cy, cardW, rowH, it.title, it.sub, it.checked)
	}
	rows := int32((len(items) + 1) / 2)
	y += rows*(rowH+rowGap) + sc(8)

	// ---------- 4. 分区三：外观、无级透明度与交互 ----------
	cv.drawText("排布、毛玻璃透明度与交互", pad, y, w-pad, y+sc(18), fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	y += sc(24)

	segX := pad + sc(48)
	segGap := sc(8)

	// 排布方向
	cv.drawText("排布", pad, y, pad+sc(44), y+sc(30), fontName, colTextSub, 130, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	layW := (w - pad - segX - segGap) / 2
	drawPill(cv, addZone, "layout:vertical", segX, y, layW, sc(30), "竖排（侧边栏）", !isHorizontal())
	drawPill(cv, addZone, "layout:horizontal", segX+layW+segGap, y, layW, sc(30), "横排（Dock 样式）", isHorizontal())
	y += sc(38)

	// 外观风格
	cv.drawText("外观", pad, y, pad+sc(44), y+sc(30), fontName, colTextSub, 130, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	themes := []struct{ id, label string }{
		{"theme:glass", "液态玻璃"},
		{"theme:clear", "纯透明无框"},
		{"theme:frosted", "深色玻璃"},
	}
	segW := (w - pad - segX - segGap*2) / 3
	for i, th := range themes {
		x0 := segX + int32(i)*(segW+segGap)
		drawPill(cv, addZone, th.id, x0, y, segW, sc(30), th.label, "theme:"+cfg.Theme == th.id)
	}
	y += sc(38)

	// 无级透明度滑块 (0% ~ 100%)
	cv.drawText("浓度", pad, y, pad+sc(44), y+sc(28), fontName, colTextSub, 130, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	valW := sc(40)
	trL := segX + sc(6)
	trR := w - pad - valW - sc(8)
	trCY := y + sc(14)
	sliderRect = RECT{trL, y, trR, y + sc(28)}
	addZone("slider:opacity", trL-sc(8), y, trR+sc(8), y+sc(28))

	// 滑轨底色 + 蓝光填充 + 立体圆球滑块
	trH := float64(sc(5))
	cv.fillRound(float64(trL), float64(trCY)-trH*0.5, float64(trR), float64(trCY)+trH*0.5, trH*0.5, argb(62, 255, 255, 255))
	knobX := float64(trL) + float64(trR-trL)*float64(cfg.GlassOpacity)/100.0
	if knobX > float64(trL)+2 {
		cv.fillRound(float64(trL), float64(trCY)-trH*0.5, knobX, float64(trCY)+trH*0.5, trH*0.5, colBlueOn)
	}
	knobR := float64(sc(8))
	if settingsHover == "slider:opacity" || sliderDragging {
		knobR = float64(sc(9))
	}
	cv.drawSoftShadow(knobX-knobR, float64(trCY)-knobR+1, knobX+knobR, float64(trCY)+knobR+1, knobR, float64(sc(4)), 75)
	cv.fillCircle(knobX, float64(trCY), knobR, argb(252, 255, 255, 255))
	cv.drawText(fmt.Sprintf("%d%%", cfg.GlassOpacity), w-pad-valW, y, w-pad, y+sc(28), fontName, colTextWhite, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	y += sc(36)

	// 停留延迟
	cv.drawText("延迟", pad, y, pad+sc(44), y+sc(30), fontName, colTextSub, 130, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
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
		drawPill(cv, addZone, dl.id, x0, y, dW, sc(30), dl.label, cfg.DelaySeconds == dl.sec)
	}
	y += sc(38)

	// 两个实用交互开关：自动贴边收起 & 全局快捷键呼出
	hkSub := "按 " + activeHotkeyLabel + " 随时浮出叠放栏"
	drawToggleCard(cv, addZone, "toggle:autohide", pad, y, cardW, sc(52), "自动贴边收起", "平时收为细光条，滑过浮出", cfg.AutoHide)
	drawToggleCard(cv, addZone, "toggle:hotkey", pad+cardW+gap, y, cardW, sc(52), "快捷键全局呼出", hkSub, cfg.Hotkey)

	// ---------- 5. 底部操作栏 ----------
	footY := h - sc(54)
	cv.fillRect(pad, footY, w-pad, footY+1, colGlassHair)

	btnY := footY + sc(10)
	btnH := sc(34)

	drawGhostBtn(cv, addZone, "btn:json", pad, btnY, sc(112), btnH, "高级规则(JSON)")
	releaseLabel := "放回未启用项"
	if hasDisabledItems() {
		releaseLabel = "放回未启用项 •"
	}
	drawGhostBtn(cv, addZone, "btn:release", pad+sc(120), btnY, sc(112), btnH, releaseLabel)

	applyW := sc(124)
	applyX := w - pad - applyW
	addZone("btn:apply", applyX, btnY, applyX+applyW, btnY+btnH)
	bg := colBlueOn
	if settingsHover == "btn:apply" {
		bg = colBlueOnHover
	}
	cv.fillRound(float64(applyX), float64(btnY), float64(applyX+applyW), float64(btnY+btnH), float64(sc(9)), bg)
	cv.strokeRound(float64(applyX)+0.5, float64(btnY)+0.5, float64(applyX+applyW)-0.5, float64(btnY+btnH)-0.5, float64(sc(9)), 1.0, argb(90, 255, 255, 255))
	cv.drawText("应用并整理", applyX, btnY, applyX+applyW, btnY+btnH, fontLabel, colTextWhite, 90, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	settingsZones = zones
	cv.presentLayered(settingsHwnd)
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
	cv.drawText(title, x+sc(12), y+sc(7), x+w-tw-sc(12), y+sc(27), fontLabel, colTextWhite, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	cv.drawText(sub, x+sc(12), y+sc(27), x+w-tw-sc(10), y+h-sc(6), fontSmall, colTextSub, 125, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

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

	box := float64(sc(17))
	bx := float64(x + sc(11))
	by := float64(y) + (float64(h)-box)*0.5
	if checked {
		cv.fillRound(bx, by, bx+box, by+box, float64(sc(5)), colBlueOn)
		cv.drawCheckmark(bx+box*0.5, by+box*0.5, box*0.66, float64(sc(2)), argb(255, 255, 255, 255))
	} else {
		cv.strokeRound(bx+0.5, by+0.5, bx+box-0.5, by+box-0.5, float64(sc(5)), 1.2, argb(120, 255, 255, 255))
	}

	tx := x + sc(37)
	cv.drawText(title, tx, y+sc(2), x+w-sc(8), y+sc(21), fontLabel, colTextWhite, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
	cv.drawText(sub, tx, y+sc(20), x+w-sc(8), y+h-sc(3), fontSmall, colTextSub, 120, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
}

func drawPill(cv *Canvas, addZone func(string, int32, int32, int32, int32), id string, x, y, w, h int32, label string, active bool) {
	addZone(id, x, y, x+w, y+h)
	bg := colCardIdle
	border := colGlassHair
	if active {
		bg = colBlueOn
		border = argb(110, 255, 255, 255)
	} else if settingsHover == id {
		bg = colCardHover
	}
	cv.fillRound(float64(x), float64(y), float64(x+w), float64(y+h), float64(sc(8)), bg)
	cv.strokeRound(float64(x)+0.5, float64(y)+0.5, float64(x+w)-0.5, float64(y+h)-0.5, float64(sc(8)), 1.0, border)
	cv.drawText(label, x, y, x+w, y+h, fontName, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}

func drawGhostBtn(cv *Canvas, addZone func(string, int32, int32, int32, int32), id string, x, y, w, h int32, label string) {
	addZone(id, x, y, x+w, y+h)
	bg := colCardIdle
	if settingsHover == id {
		bg = colCardHover
	}
	cv.fillRound(float64(x), float64(y), float64(x+w), float64(y+h), float64(sc(8)), bg)
	cv.strokeRound(float64(x)+0.5, float64(y)+0.5, float64(x+w)-0.5, float64(y+h)-0.5, float64(sc(8)), 1.0, colGlassHair)
	cv.drawText(label, x, y, x+w, y+h, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}
