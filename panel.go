package main

// 桌面叠放栏：苹果 Liquid Glass 清透大圆角立体玻璃 + 常用软件拖拽固定直达启动（Dock 快捷区）
// + 自动贴边收起 + 全局快捷键呼出 + 自研平滑拖动。

import (
	"fmt"
	"unsafe"
)

const timerPanelHide = 21

// slotKind 区分叠放栏上点中的是「分类叠放」还是「常用快捷启动图标」。
type slotHit struct {
	isQuick bool
	index   int // -1 表示未命中
}

var (
	panelHwnd      uintptr
	panelCls       *uint16
	panelSurf      GlassSurface
	panelHover     = slotHit{index: -1}
	panelOpen      = -1 // 当前展开的分类叠放索引
	panelDown      bool
	panelDragging  bool
	panelTracking  bool
	panelCollapsed bool
	panelRaised    bool
	dragStartCur   POINT
	dragStartRect  RECT
	panelDownLocal POINT
)

func isHorizontal() bool { return cfg != nil && cfg.Layout == "horizontal" }
func pW() int32          { return sc(82) }
func pItemW() int32      { return sc(74) }
func pPad() int32        { return sc(8) }
func pItemH() int32      { return sc(72) }
func pSep() int32        { return sc(14) }

func hasPanelItems() bool { return len(visible) > 0 || len(quickItems) > 0 }

func panelExpandedSize() (int32, int32) {
	nv := int32(len(visible))
	nq := int32(len(quickItems))
	sep := int32(0)
	if nv > 0 && nq > 0 {
		sep = pSep()
	}
	if isHorizontal() {
		return pPad()*2 + (nv+nq)*pItemW() + sep, pPad()*2 + pItemH()
	}
	return pW(), pPad()*2 + (nv+nq)*pItemH() + sep
}

func panelSize() (int32, int32) {
	if panelCollapsed {
		if isHorizontal() {
			return sc(156), sc(8)
		}
		return sc(8), sc(136)
	}
	return panelExpandedSize()
}

func stackSlotRect(i int) RECT {
	if isHorizontal() {
		x := pPad() + int32(i)*pItemW()
		return RECT{x + sc(2), pPad(), x + pItemW() - sc(2), pPad() + pItemH()}
	}
	y := pPad() + int32(i)*pItemH()
	return RECT{sc(6), y + sc(1), pW() - sc(6), y + pItemH() - sc(1)}
}

func quickSlotRect(i int) RECT {
	nv := int32(len(visible))
	sep := int32(0)
	if nv > 0 {
		sep = pSep()
	}
	if isHorizontal() {
		x := pPad() + nv*pItemW() + sep + int32(i)*pItemW()
		return RECT{x + sc(2), pPad(), x + pItemW() - sc(2), pPad() + pItemH()}
	}
	y := pPad() + nv*pItemH() + sep + int32(i)*pItemH()
	return RECT{sc(6), y + sc(1), pW() - sc(6), y + pItemH() - sc(1)}
}

// 兼容 popup.go 调用
func slotRect(i int) RECT { return stackSlotRect(i) }

func createPanel() {
	if panelCls == nil {
		panelCls = registerClass("WinStacksPanel", 0, panelProc)
	}
	progman, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("Progman"))), 0)
	panelHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_LAYERED|WS_EX_ACCEPTFILES,
		uintptr(unsafe.Pointer(panelCls)), uintptr(unsafe.Pointer(u16("桌面叠放"))),
		WS_POPUP, 0, 0, 10, 10, progman, 0, hInstance, 0)
	pDragAcceptFiles.Call(panelHwnd, 1)
	applyPanelTheme()
}

func applyPanelTheme() {
	if panelHwnd == 0 {
		return
	}
	// 关闭发灰的系统 Acrylic 虚化，改由 Canvas 绘制通透大圆角苹果 Liquid Glass
	applyBackdrop(panelHwnd, accentDisabled, 0, false)
	renderPanel()
}

func setTheme(theme string) {
	cfg.Theme = theme
	saveConfig()
	applyPanelTheme()
	applyPopupTheme()
	applySettingsTheme()
}

func setGlassOpacity(op int) {
	if op < 0 {
		op = 0
	} else if op > 100 {
		op = 100
	}
	if cfg.GlassOpacity == op {
		return
	}
	cfg.GlassOpacity = op
	renderPanel()
	if popupVisible {
		renderPopup()
	}
	if settingsVisible {
		renderSettings()
	}
}

func setLayout(layout string) {
	if layout != "vertical" && layout != "horizontal" || cfg.Layout == layout {
		return
	}
	cfg.Layout = layout
	cfg.PanelPosSet = false
	panelCollapsed = false
	saveConfig()
	hidePopup()
	updatePanel()
	if settingsVisible {
		renderSettings()
	}
}

func setAutoHide(on bool) {
	cfg.AutoHide = on
	saveConfig()
	if !on {
		pKillTimer.Call(panelHwnd, timerPanelHide)
		if panelCollapsed {
			panelCollapsed = false
			updatePanel()
		}
	} else if !popupVisible && !panelRaised {
		panelCollapsed = true
		updatePanel()
	}
}

func toggleRaisePanel() {
	if !hasPanelItems() || !cfg.ShowPanel {
		return
	}
	if panelRaised {
		lowerPanel()
		return
	}
	pKillTimer.Call(panelHwnd, timerPanelHide)
	panelRaised = true
	panelCollapsed = false
	updatePanel()
	forceForeground(panelHwnd)
}

func lowerPanel() {
	if !panelRaised {
		return
	}
	panelRaised = false
	hidePopup()
	if cfg.AutoHide {
		panelCollapsed = true
	}
	updatePanel()
}

func panelZOrder() uintptr {
	if panelRaised {
		return HWND_TOPMOST
	}
	return HWND_BOTTOM
}

func updatePanel() {
	if panelHwnd == 0 {
		return
	}
	if !cfg.ShowPanel || !hasPanelItems() {
		pShowWindow.Call(panelHwnd, SW_HIDE)
		return
	}
	ew, eh := panelExpandedSize()
	var ex, ey int32
	if cfg.PanelPosSet {
		ex, ey = cfg.PanelX, cfg.PanelY
	} else {
		var wa RECT
		pSystemParametersInfoW.Call(SPI_GETWORKAREA, 0, uintptr(unsafe.Pointer(&wa)), 0)
		if isHorizontal() {
			ex = wa.Left + (wa.Right-wa.Left-ew)/2
			ey = wa.Bottom - eh - sc(16)
		} else {
			ex = wa.Right - ew - sc(18)
			ey = wa.Top + sc(18)
		}
	}
	wa := workAreaAt(ex+ew/2, ey+eh/2)
	ex = max(wa.Left, min(ex, wa.Right-ew))
	ey = max(wa.Top, min(ey, wa.Bottom-eh))

	w, h := panelSize()
	x, y := ex, ey
	if panelCollapsed {
		if isHorizontal() {
			x = ex + (ew-w)/2
			x = max(wa.Left+sc(8), min(x, wa.Right-w-sc(8)))
			if (ey + eh/2) > (wa.Top+wa.Bottom)/2 {
				y = wa.Bottom - h - sc(2)
			} else {
				y = wa.Top + sc(2)
			}
		} else {
			y = ey + (eh-h)/2
			y = max(wa.Top+sc(8), min(y, wa.Bottom-h-sc(8)))
			if (ex + ew/2) > (wa.Left+wa.Right)/2 {
				x = wa.Right - w - sc(2)
			} else {
				x = wa.Left + sc(2)
			}
		}
	}

	pSetWindowPos.Call(panelHwnd, panelZOrder(), uintptr(x), uintptr(y), uintptr(w), uintptr(h), SWP_NOACTIVATE|SWP_SHOWWINDOW)
	panelOpen = -1
	for i, s := range visible {
		if popupVisible && s == popupStack {
			panelOpen = i
		}
	}
	requestPanelThumbs()
	renderPanel()
}

func panelHitSlot(x, y int32) slotHit {
	if panelCollapsed {
		return slotHit{index: -1}
	}
	for i := range visible {
		if inRect(stackSlotRect(i), x, y) {
			return slotHit{isQuick: false, index: i}
		}
	}
	for i := range quickItems {
		if inRect(quickSlotRect(i), x, y) {
			return slotHit{isQuick: true, index: i}
		}
	}
	return slotHit{index: -1}
}

func finishDrag() {
	if !panelDragging {
		return
	}
	panelDragging = false
	r := windowRect(panelHwnd)
	w, h := r.Right-r.Left, r.Bottom-r.Top
	wa := workAreaAt(r.Left+w/2, r.Top+h/2)
	nx := max(wa.Left, min(r.Left, wa.Right-w))
	ny := max(wa.Top, min(r.Top, wa.Bottom-h))
	if nx != r.Left || ny != r.Top {
		pSetWindowPos.Call(panelHwnd, panelZOrder(), uintptr(nx), uintptr(ny), 0, 0, SWP_NOSIZE|SWP_NOACTIVATE)
	}
	cfg.PanelX, cfg.PanelY, cfg.PanelPosSet = nx, ny, true
	saveConfig()
	renderPanel()
}

func panelProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case WM_PAINT:
		var ps PAINTSTRUCT
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_MOUSEACTIVATE:
		if panelRaised {
			return 1
		}
		return MA_NOACTIVATE
	case WM_ACTIVATE:
		if wp&0xFFFF == 0 && panelRaised && !popupVisible {
			lowerPanel()
		}
	case WM_KEYDOWN:
		if wp == VK_ESCAPE && panelRaised {
			lowerPanel()
			return 0
		}
	case WM_WINDOWPOSCHANGING:
		if !panelRaised {
			p := (*WINDOWPOS)(unsafe.Pointer(lp))
			p.HwndInsertAfter = HWND_BOTTOM
			p.Flags &^= SWP_NOZORDER
		}
		return 0
	case WM_DROPFILES:
		// 拖入软件/文件/文件夹到叠放栏，自动扩增到常用快捷启动区
		files := droppedFiles(wp)
		if n := addQuickLaunch(files...); n > 0 {
			notify("已添加到快捷栏", fmt.Sprintf("已固定 %d 个常用项，单击即可直接启动。", n))
		}
		return 0
	case WM_TIMER:
		if wp == timerPanelHide {
			pKillTimer.Call(hwnd, timerPanelHide)
			if cfg.AutoHide && !panelTracking && !popupVisible && !panelDragging && !panelRaised {
				panelCollapsed = true
				updatePanel()
			}
			return 0
		}
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		pKillTimer.Call(hwnd, timerPanelHide)
		if panelCollapsed {
			panelCollapsed = false
			updatePanel()
		}
		if panelDown {
			if !panelDragging && (abs32(x-panelDownLocal.X) > sc(4) || abs32(y-panelDownLocal.Y) > sc(4)) {
				panelDragging = true
				panelHover = slotHit{index: -1}
				hidePopup()
				renderPanel()
			}
			if panelDragging {
				cur := cursorPos()
				nx := dragStartRect.Left + (cur.X - dragStartCur.X)
				ny := dragStartRect.Top + (cur.Y - dragStartCur.Y)
				pSetWindowPos.Call(hwnd, panelZOrder(), uintptr(nx), uintptr(ny), 0, 0, SWP_NOSIZE|SWP_NOACTIVATE)
			}
			return 0
		}
		if !panelTracking {
			tme := TRACKMOUSEEVENT{DwFlags: TME_LEAVE, HwndTrack: hwnd}
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			panelTracking = true
		}
		if h := panelHitSlot(x, y); h != panelHover {
			panelHover = h
			renderPanel()
		}
		return 0
	case WM_MOUSELEAVE:
		panelTracking = false
		if panelHover.index != -1 {
			panelHover = slotHit{index: -1}
			renderPanel()
		}
		if cfg.AutoHide && !popupVisible && !panelDragging && !panelRaised {
			pSetTimer.Call(hwnd, timerPanelHide, 450, 0)
		}
		return 0
	case WM_LBUTTONDOWN:
		if panelCollapsed {
			panelCollapsed = false
			updatePanel()
			return 0
		}
		x, y := lparamXY(lp)
		panelDown = true
		panelDragging = false
		panelDownLocal = POINT{x, y}
		dragStartCur = cursorPos()
		dragStartRect = windowRect(hwnd)
		pSetCapture.Call(hwnd)
		return 0
	case WM_LBUTTONUP:
		if panelDown {
			wasDrag := panelDragging
			panelDown = false
			pReleaseCapture.Call()
			if wasDrag {
				finishDrag()
			} else {
				x, y := lparamXY(lp)
				h := panelHitSlot(x, y)
				if h.index >= 0 {
					if h.isQuick {
						p := quickItems[h.index].Path
						if panelRaised {
							lowerPanel()
						}
						shellOpen(p, "")
					} else {
						togglePopup(h.index)
					}
				}
			}
		}
		return 0
	case WM_CAPTURECHANGED:
		if panelDown {
			panelDown = false
			finishDrag()
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		panelMenu(panelHitSlot(x, y))
		return 0
	case WM_DESTROY:
		panelSurf.release()
		if hwnd == panelHwnd {
			panelHwnd = 0
		}
	}
	return defProc(hwnd, msg, wp, lp)
}

func panelMenu(hit slotHit) {
	items := []menuItem{}
	var targetStack string
	var targetQuick string
	if hit.index >= 0 && hit.isQuick && hit.index < len(quickItems) {
		it := quickItems[hit.index]
		targetQuick = it.Path
		prevLabel, nextLabel := "向前移动", "向后移动"
		if isHorizontal() {
			prevLabel, nextLabel = "向左移动", "向右移动"
		}
		items = append(items,
			menuItem{ID: 31, Text: "打开「" + it.Name + "」"},
			menuItem{ID: 32, Text: prevLabel, Disabled: hit.index == 0},
			menuItem{ID: 33, Text: nextLabel, Disabled: hit.index == len(quickItems)-1},
			menuItem{ID: 34, Text: "从快捷栏移除"},
			menuItem{},
		)
	}
	items = append(items,
		menuItem{ID: 10, Text: "收纳设置…（透明度/贴边/热键/类型）"},
		menuItem{ID: 1, Text: "立即整理桌面"},
		menuItem{ID: 2, Text: "打开收纳文件夹"},
	)
	if hit.index >= 0 && !hit.isQuick && hit.index < len(visible) {
		targetStack = visible[hit.index].Name
		items = append(items,
			menuItem{},
			menuItem{ID: 14, Text: fmt.Sprintf("解散「%s」叠放（全部放回桌面）", targetStack)},
		)
	}
	items = append(items,
		menuItem{},
		menuItem{ID: 15, Text: "排布：竖排（侧边叠放栏）", Checked: !isHorizontal()},
		menuItem{ID: 16, Text: "排布：横排（Dock 样式）", Checked: isHorizontal()},
		menuItem{ID: 17, Text: "自动贴边收起（鼠标滑过浮出）", Checked: cfg.AutoHide},
		menuItem{},
		menuItem{ID: 11, Text: "外观：苹果液态玻璃（清透无虚化）", Checked: cfg.Theme == "glass"},
		menuItem{ID: 12, Text: "外观：纯透明（无底框）", Checked: cfg.Theme == "clear"},
		menuItem{ID: 13, Text: "外观：深色通透玻璃", Checked: cfg.Theme == "frosted"},
		menuItem{},
		menuItem{ID: 3, Text: "叠放栏回到默认位置"},
		menuItem{ID: 4, Text: "隐藏叠放栏（可在托盘重新打开）"},
	)
	switch trackMenu(mainHwnd, items) {
	case 31:
		if targetQuick != "" {
			shellOpen(targetQuick, "")
		}
	case 32:
		moveQuickLaunch(targetQuick, -1)
	case 33:
		moveQuickLaunch(targetQuick, 1)
	case 34:
		removeQuickLaunch(targetQuick)
	case 10:
		showSettings()
	case 1:
		runCycle(true)
	case 2:
		openArchive()
	case 14:
		if targetStack != "" {
			hidePopup()
			n := releaseStack(targetStack)
			refreshAll()
			if settingsVisible {
				renderSettings()
			}
			notify("已解散叠放", fmt.Sprintf("「%s」中的 %d 项已全部放回桌面，并已关闭该类自动收纳。", targetStack, n))
		}
	case 15:
		setLayout("vertical")
	case 16:
		setLayout("horizontal")
	case 17:
		setAutoHide(!cfg.AutoHide)
		if settingsVisible {
			renderSettings()
		}
	case 11:
		setTheme("glass")
	case 12:
		setTheme("clear")
	case 13:
		setTheme("frosted")
	case 3:
		cfg.PanelPosSet = false
		saveConfig()
		updatePanel()
	case 4:
		cfg.ShowPanel = false
		saveConfig()
		updatePanel()
	}
}

func renderPanel() {
	if panelHwnd == 0 || !cfg.ShowPanel || !hasPanelItems() {
		return
	}
	w, h := panelSize()
	isClear := cfg.Theme == "clear"
	isDark := cfg.Theme == "frosted"
	rad := float64(sc(22))
	cv := panelSurf.prepare(w, h, rad, cfg.GlassOpacity, isDark, isClear || panelCollapsed)
	if cv == nil {
		return
	}

	if panelCollapsed {
		cr := float64(min(w, h)) * 0.5
		cv.fillRound(0, 0, float64(w), float64(h), cr, argb(150, 245, 248, 255))
		cv.strokeRound(0.5, 0.5, float64(w)-0.5, float64(h)-0.5, cr, 1.0, argb(210, 255, 255, 255))
		cv.presentLayered(panelHwnd)
		return
	}

	shadowA := byte(175)
	if isClear {
		shadowA = 215
		if panelDragging {
			cv.fillRound(0, 0, float64(w), float64(h), rad, argb(32, 255, 255, 255))
			cv.strokeRound(0.5, 0.5, float64(w)-0.5, float64(h)-0.5, rad, 1.2, argb(150, 255, 255, 255))
		}
	}

	// 1. 绘制分类叠放区
	for i, st := range visible {
		r := stackSlotRect(i)
		cx := (r.Left + r.Right) / 2
		if isClear {
			cv.fillRound(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom), float64(sc(12)), argb(1, 0, 0, 0))
		}
		liftY := int32(0)
		if i == panelOpen {
			cv.fillRound(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom), float64(sc(12)), argb(62, 255, 255, 255))
			cv.strokeRound(float64(r.Left)+0.5, float64(r.Top)+0.5, float64(r.Right)-0.5, float64(r.Bottom)-0.5, float64(sc(12)), 1.0, argb(125, 255, 255, 255))
			liftY = -sc(1)
		} else if !panelHover.isQuick && panelHover.index == i {
			cv.fillRound(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom), float64(sc(12)), argb(42, 255, 255, 255))
			liftY = -sc(2)
		}
		drawStackIcon(cv, st, cx, r.Top+sc(3)+liftY)
		flags := uint32(DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS)
		cv.drawText(st.Name, r.Left+sc(2), r.Top+sc(52), r.Right-sc(2), r.Top+sc(69), fontLabel, colTextWhite, shadowA, flags)
	}

	// 2. 分隔线（同时存在叠放与常用软件时）
	if len(visible) > 0 && len(quickItems) > 0 {
		if isHorizontal() {
			sx := pPad() + int32(len(visible))*pItemW() + pSep()/2
			cv.fillRect(sx, pPad()+sc(14), sx+1, h-pPad()-sc(14), argb(95, 255, 255, 255))
		} else {
			sy := pPad() + int32(len(visible))*pItemH() + pSep()/2
			cv.fillRect(sc(16), sy, w-sc(16), sy+1, argb(95, 255, 255, 255))
		}
	}

	// 3. 绘制常用快捷启动区（单击直达启动）
	qSz := sc(40)
	for i := range quickItems {
		it := &quickItems[i]
		r := quickSlotRect(i)
		cx := (r.Left + r.Right) / 2
		if isClear {
			cv.fillRound(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom), float64(sc(12)), argb(1, 0, 0, 0))
		}
		liftY := int32(0)
		if panelHover.isQuick && panelHover.index == i {
			cv.fillRound(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom), float64(sc(12)), argb(42, 255, 255, 255))
			liftY = -sc(2)
		}
		ix := cx - qSz/2
		iy := r.Top + sc(9) + liftY
		if t := getThumbCached(it, qSz); t != nil {
			if t.opaque {
				dx, dy, dw, dh := thumbRect(t, ix, iy, qSz)
				cv.drawSoftShadow(float64(dx), float64(dy+sc(2)), float64(dx+dw), float64(dy+dh+sc(2)), float64(sc(9)), float64(sc(5)), 65)
				cv.drawThumb(t, ix, iy, qSz, float64(sc(9)))
			} else {
				cv.drawThumb(t, ix, iy, qSz, 0)
			}
		} else {
			cv.fillRound(float64(ix+sc(2)), float64(iy+sc(2)), float64(ix+qSz-sc(2)), float64(iy+qSz-sc(2)), float64(sc(10)), argb(48, 255, 255, 255))
		}
		flags := uint32(DT_CENTER | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS)
		cv.drawText(it.Name, r.Left+sc(2), r.Top+sc(52), r.Right-sc(2), r.Top+sc(69), fontLabel, colTextWhite, shadowA, flags)
	}
	cv.presentLayered(panelHwnd)
}

func drawStackIcon(cv *Canvas, st *Stack, cx, top int32) {
	cs := float64(sc(40))
	rad := float64(sc(9))
	ftop := float64(top + sc(7))
	n := min(len(st.Items), 3)

	backCols := []uint32{colCardFront, colCardMid, colCardBack}
	for k := n - 1; k >= 1; k-- {
		shrink := float64(k) * float64(sc(3))
		lift := float64(k) * float64(sc(3))
		bw := cs - shrink*2
		bx0 := float64(cx) - bw*0.5
		by0 := ftop - lift
		cv.drawSoftShadow(bx0, by0+1, bx0+bw, by0+cs*0.45, rad-1, float64(sc(3)), 26)
		cv.fillRound(bx0, by0, bx0+bw, by0+cs, rad-float64(k), backCols[k])
		cv.strokeRound(bx0+0.5, by0+0.5, bx0+bw-0.5, by0+cs-0.5, rad-float64(k), 1.0, colGlassHair)
	}

	x0 := float64(cx) - cs*0.5
	y0 := ftop
	cv.drawSoftShadow(x0, y0+float64(sc(2)), x0+cs, y0+cs+float64(sc(2)), rad, float64(sc(5)), 74)

	inner := sc(34)
	t := getThumbCached(&st.Items[0], inner)
	if t != nil && t.opaque {
		cv.fillRound(x0, y0, x0+cs, y0+cs, rad, argb(238, 255, 255, 255))
		pad := sc(2)
		cv.drawThumb(t, int32(x0)+pad, int32(y0)+pad, int32(cs)-pad*2, float64(sc(7)))
		cv.strokeRound(x0+0.5, y0+0.5, x0+cs-0.5, y0+cs-0.5, rad, 1.0, colCardEdge)
	} else {
		cv.fillRound(x0, y0, x0+cs, y0+cs, rad, colCardFront)
		cv.strokeRound(x0+0.5, y0+0.5, x0+cs-0.5, y0+cs-0.5, rad, 1.0, colCardEdge)
		if t != nil {
			cv.drawThumb(t, int32(x0)+sc(4), int32(y0)+sc(4), int32(cs)-sc(8), 0)
		}
	}

	if cnt := len(st.Items); cnt >= 2 {
		label := fmt.Sprintf("%d", cnt)
		if cnt > 99 {
			label = "99+"
		}
		bh := sc(14)
		bw := max(bh, textWidth(label, fontBadge)+sc(8))
		bx1 := int32(x0+cs) + sc(6)
		by0 := int32(y0) - sc(4)
		bx0 := bx1 - bw
		by1 := by0 + bh
		cv.drawSoftShadow(float64(bx0), float64(by0+1), float64(bx1), float64(by1+1), float64(bh)*0.5, float64(sc(3)), 60)
		cv.fillRound(float64(bx0), float64(by0), float64(bx1), float64(by1), float64(bh)*0.5, argb(182, 24, 30, 42))
		cv.strokeRound(float64(bx0)+0.5, float64(by0)+0.5, float64(bx1)-0.5, float64(by1)-0.5, float64(bh)*0.5, 1.0, argb(110, 255, 255, 255))
		cv.drawText(label, bx0, by0, bx1, by1, fontBadge, colTextWhite, 0, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	}
}
