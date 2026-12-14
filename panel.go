package main

// 桌面叠放栏：正宗 MacBook / MyDockFinder 连续余弦波浪放大物理引擎（零抖动）
// + 苹果 Liquid Glass 可调毛玻璃 + 常用软件拖拽固定直达启动 + 自动贴边收起 + 全局快捷键呼出。

import (
	"fmt"
	"math"
	"unsafe"
)

const (
	timerPanelHide = 21
	timerPanelAnim = 22
	timerQuickHold = 23
)

type slotHit struct {
	isQuick bool
	index   int // -1 表示未命中
}

// dockItemPos 记录流式波浪放大后每一项的精确浮点位置与缩放值。
type dockItemPos struct {
	cx, cy float64
	span   float64
	scale  float64
}

type dockFrame struct {
	gx0, gy0, gx1, gy1 float64 // 动态伸缩的玻璃底座矩形（在窗口坐标系内）
	sepPos             float64 // 叠放区与快捷区的分隔线位置
	hasSep             bool
	items              []dockItemPos
}

var (
	panelHwnd       uintptr
	panelCls        *uint16
	panelCanvas     *Canvas
	panelBackdrop   *BackdropSample // 覆盖整个固定外框的 1/4 降采样背景，玻璃伸缩时像素严格对齐零漂移
	panelHover      = slotHit{index: -1}
	panelOpen       = -1
	panelScales     []float64 // 连续平滑放大系数 (1.0 ~ 1.54)
	panelAnimOn     bool
	panelMouseIn    bool
	panelMouseX     float64
	panelMouseY     float64
	panelDown       bool
	panelDragging   bool
	panelTracking   bool
	panelCollapsed  bool
	panelRaised     bool
	panelPosX       int32
	panelPosY       int32
	dragStartCur    POINT
	dragStartRect   RECT
	panelDownLocal  POINT
	panelDownQuick  = -1    // 按下时命中的快捷启动应用索引
	quickReorderIdx = -1    // >=0 表示已进入长按拖动重排模式，当前正在拖动的快捷应用索引
	quickDragAxis   float64 // 长按拖动中图标跟随鼠标的实时主轴位置
	quickDragOffset float64 // 按下点到图标中心的偏移量
	quickReordered  bool    // 本次按下是否触发了长按重排（避免松手误启动应用）
)

func isHorizontal() bool { return cfg != nil && cfg.Layout == "horizontal" }
func pW() int32          { return sc(82) }
func pItemW() int32      { return sc(70) }
func pItemH() int32      { return sc(68) }
func pPad() int32        { return sc(8) }
func pSep() int32        { return sc(14) }
func pHeadroom() int32   { return sc(38) } // 横排上方透明跃出空间（图标放大冲出玻璃顶边不裁切）
func pSideBuf() int32    { return sc(46) } // 沿主轴两端透明伸展余量（窗口不动，玻璃居中伸展零抖动）
func pVertPop() int32    { return sc(26) } // 竖排左右透明跃出余量

func hasPanelItems() bool  { return len(visible) > 0 || len(quickItems) > 0 }
func totalPanelCount() int { return len(visible) + len(quickItems) }

// baseDockDims 返回静止状态（所有图标 scale=1.0）下玻璃底座自身的逻辑宽高。
func baseDockDims() (int32, int32) {
	n := int32(totalPanelCount())
	sep := int32(0)
	if len(visible) > 0 && len(quickItems) > 0 {
		sep = pSep()
	}
	if isHorizontal() {
		return pPad()*2 + n*pItemW() + sep, pPad()*2 + pItemH()
	}
	return pW(), pPad()*2 + n*pItemH() + sep
}

// panelExpandedSize 返回包含透明跃出/伸展缓冲区的固定窗口总尺寸（动画期间绝不改变，彻底零抖动）。
func panelExpandedSize() (int32, int32) {
	dw, dh := baseDockDims()
	if isHorizontal() {
		return dw + pSideBuf()*2, dh + pHeadroom()
	}
	return dw + pVertPop()*2, dh + pSideBuf()*2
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

// panelGlassRect 返回玻璃底座在屏幕上的真实可见矩形（不含透明跃出缓冲区，供展开面板贴边定位）。
func panelGlassRect() RECT {
	pr := windowRect(panelHwnd)
	if panelCollapsed {
		return pr
	}
	f := computeDockFrame()
	return RECT{
		Left:   pr.Left + int32(math.Round(f.gx0)),
		Top:    pr.Top + int32(math.Round(f.gy0)),
		Right:  pr.Left + int32(math.Round(f.gx1)),
		Bottom: pr.Top + int32(math.Round(f.gy1)),
	}
}

func slotRect(i int) RECT {
	f := computeDockFrame()
	if i < 0 || i >= len(f.items) {
		return RECT{}
	}
	it := f.items[i]
	if isHorizontal() {
		half := it.span * 0.5
		return RECT{int32(it.cx - half), int32(f.gy0), int32(it.cx + half), int32(f.gy1)}
	}
	half := it.span * 0.5
	return RECT{int32(f.gx0), int32(it.cy - half), int32(f.gx1), int32(it.cy + half)}
}

func ensurePanelScales() {
	n := totalPanelCount()
	if len(panelScales) != n {
		panelScales = make([]float64, n)
		for i := range panelScales {
			panelScales[i] = 1.0
		}
	}
}

// baseItemCenters 返回静止状态下每个图标沿主轴的基准中心坐标（用于连续余弦钟形距离计算）。
func baseItemCenters() []float64 {
	n := totalPanelCount()
	out := make([]float64, n)
	nv := len(visible)
	hasSep := nv > 0 && len(quickItems) > 0
	sep := float64(0)
	if hasSep {
		sep = float64(pSep())
	}
	if isHorizontal() {
		slot := float64(pItemW())
		cur := float64(pSideBuf()+pPad()) + slot*0.5
		for i := 0; i < n; i++ {
			if hasSep && i == nv {
				cur += sep
			}
			out[i] = cur
			cur += slot
		}
	} else {
		slot := float64(pItemH())
		cur := float64(pSideBuf()+pPad()) + slot*0.5
		for i := 0; i < n; i++ {
			if hasSep && i == nv {
				cur += sep
			}
			out[i] = cur
			cur += slot
		}
	}
	return out
}

// computeDockFrame 根据当前连续缩放系数 panelScales 计算居中平滑伸展的流式布局。
func computeDockFrame() dockFrame {
	ensurePanelScales()
	n := len(panelScales)
	nv := len(visible)
	hasSep := nv > 0 && len(quickItems) > 0
	sep := float64(0)
	if hasSep {
		sep = float64(pSep())
	}
	w, h := panelExpandedSize()
	f := dockFrame{hasSep: hasSep, items: make([]dockItemPos, n)}

	if isHorizontal() {
		baseSlot := float64(pItemW())
		push := float64(sc(38)) // 图标放大时自然推开邻居的宽度系数，绝不互相挤压
		total := float64(pPad()*2) + sep
		for i := 0; i < n; i++ {
			sp := baseSlot + (panelScales[i]-1.0)*push
			f.items[i].span = sp
			f.items[i].scale = panelScales[i]
			total += sp
		}
		// 夹在固定窗口宽度内防越界
		maxW := float64(w - sc(4))
		if total > maxW {
			ratio := (maxW - float64(pPad()*2) - sep) / (total - float64(pPad()*2) - sep)
			total = maxW
			for i := range f.items {
				f.items[i].span *= ratio
			}
		}
		f.gx0 = (float64(w) - total) * 0.5
		f.gx1 = f.gx0 + total
		f.gy0 = float64(pHeadroom())
		f.gy1 = float64(h)

		cur := f.gx0 + float64(pPad())
		for i := 0; i < n; i++ {
			if hasSep && i == nv {
				f.sepPos = cur + sep*0.5
				cur += sep
			}
			f.items[i].cx = cur + f.items[i].span*0.5
			f.items[i].cy = (f.gy0 + f.gy1) * 0.5
			cur += f.items[i].span
		}
	} else {
		baseSlot := float64(pItemH())
		push := float64(sc(28))
		total := float64(pPad()*2) + sep
		for i := 0; i < n; i++ {
			sp := baseSlot + (panelScales[i]-1.0)*push
			f.items[i].span = sp
			f.items[i].scale = panelScales[i]
			total += sp
		}
		maxH := float64(h - sc(4))
		if total > maxH {
			ratio := (maxH - float64(pPad()*2) - sep) / (total - float64(pPad()*2) - sep)
			total = maxH
			for i := range f.items {
				f.items[i].span *= ratio
			}
		}
		f.gx0 = float64(pVertPop())
		f.gx1 = float64(w - pVertPop())
		f.gy0 = (float64(h) - total) * 0.5
		f.gy1 = f.gy0 + total

		cur := f.gy0 + float64(pPad())
		for i := 0; i < n; i++ {
			if hasSep && i == nv {
				f.sepPos = cur + sep*0.5
				cur += sep
			}
			f.items[i].cx = (f.gx0 + f.gx1) * 0.5
			f.items[i].cy = cur + f.items[i].span*0.5
			cur += f.items[i].span
		}
	}
	return f
}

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
	applyBackdrop(panelHwnd, accentDisabled, 0, false)
	renderPanel()
}

func setTheme(theme string) {
	cfg.Theme = theme
	saveConfig()
	if theme == "clear" {
		panelBackdrop = nil
	} else if cfg.GlassBlur > 0 && panelBackdrop == nil {
		recapturePanelBackdrop()
	}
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
	if sideVisible {
		renderSide()
	}
	if settingsVisible {
		renderSettings()
	}
}

func setGlassBlur(blur int) {
	if blur < 0 {
		blur = 0
	} else if blur > 100 {
		blur = 100
	}
	if cfg.GlassBlur == blur {
		return
	}
	wasZero := cfg.GlassBlur == 0
	cfg.GlassBlur = blur
	if blur == 0 {
		panelBackdrop = nil
	} else if wasZero && cfg.Theme != "clear" && panelBackdrop == nil && !panelCollapsed {
		recapturePanelBackdrop()
	}
	renderPanel()
	if popupVisible {
		renderPopup()
	}
	if sideVisible {
		renderSide()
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
	panelBackdrop = nil
	panelMouseIn = false
	stopPanelAnim()
	for i := range panelScales {
		panelScales[i] = 1.0
	}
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
			panelBackdrop = nil
			updatePanel()
		}
	} else if !popupVisible && !panelRaised {
		panelCollapsed = true
		panelBackdrop = nil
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
	panelBackdrop = nil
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
	panelBackdrop = nil
	updatePanel()
}

func panelZOrder() uintptr {
	if panelRaised {
		return HWND_TOPMOST
	}
	return HWND_BOTTOM
}

func recapturePanelBackdrop() {
	if panelHwnd == 0 || !cfg.ShowPanel || !hasPanelItems() || panelCollapsed || cfg.Theme == "clear" || cfg.GlassBlur <= 0 {
		panelBackdrop = nil
		return
	}
	w, h := panelSize()
	pShowWindow.Call(panelHwnd, SW_HIDE)
	panelBackdrop = captureBackdrop(panelPosX, panelPosY, w, h)
	pSetWindowPos.Call(panelHwnd, panelZOrder(), uintptr(panelPosX), uintptr(panelPosY), uintptr(w), uintptr(h), SWP_NOACTIVATE|SWP_SHOWWINDOW)
}

func startPanelAnim() {
	if !panelAnimOn && panelHwnd != 0 {
		panelAnimOn = true
		pSetTimer.Call(panelHwnd, timerPanelAnim, 16, 0) // 60fps
	}
}

func stopPanelAnim() {
	if panelAnimOn {
		panelAnimOn = false
		pKillTimer.Call(panelHwnd, timerPanelAnim)
	}
}

// stepPanelAnim 正宗 MacBook Dock 连续余弦钟形曲线物理插值（按像素距离光滑计算，彻底零抖动！）。
func stepPanelAnim() bool {
	ensurePanelScales()
	centers := baseItemCenters()
	active := panelMouseIn && !panelDragging && !panelCollapsed
	var radius, mouseAxis, maxBoost float64
	if isHorizontal() {
		radius = float64(pItemW()) * 2.15
		mouseAxis = panelMouseX
		maxBoost = 0.54 // 主图标丝滑放大至 1.54x 并跃出玻璃顶边，形成正宗 MacBook 波浪弧线
	} else {
		radius = float64(pItemH()) * 2.1
		mouseAxis = panelMouseY
		maxBoost = 0.42
	}

	moving := false
	for i := range panelScales {
		target := 1.0
		if active && i < len(centers) {
			d := math.Abs(mouseAxis - centers[i])
			if d < radius {
				// C² 连续余弦钟形权重：鼠标移动 1 像素也是连续丝滑微变，绝无阶梯跳变！
				w := 0.5 * (1.0 + math.Cos(math.Pi*d/radius))
				target = 1.0 + maxBoost*w
			}
		}
		ds := target - panelScales[i]
		if math.Abs(ds) < 0.002 {
			panelScales[i] = target
		} else {
			panelScales[i] += ds * 0.28 // 液态阻尼平滑追踪，滤除手部微抖，丝滑无回弹震荡
			moving = true
		}
	}
	return moving
}

func updatePanel() {
	if panelHwnd == 0 {
		return
	}
	if !cfg.ShowPanel || !hasPanelItems() {
		pShowWindow.Call(panelHwnd, SW_HIDE)
		panelBackdrop = nil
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
			ey = wa.Bottom - eh - sc(14)
		} else {
			ex = wa.Right - ew - sc(4)
			ey = wa.Top + sc(10)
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

	prevW, prevH := int32(0), int32(0)
	if panelCanvas != nil {
		prevW, prevH = panelCanvas.w, panelCanvas.h
	}
	moved := x != panelPosX || y != panelPosY || prevW != w || prevH != h
	panelPosX, panelPosY = x, y

	if !panelCollapsed && cfg.Theme != "clear" && cfg.GlassBlur > 0 && (moved || panelBackdrop == nil) {
		pShowWindow.Call(panelHwnd, SW_HIDE)
		panelBackdrop = captureBackdrop(x, y, w, h)
	} else if panelCollapsed || cfg.Theme == "clear" || cfg.GlassBlur <= 0 {
		panelBackdrop = nil
	}

	pSetWindowPos.Call(panelHwnd, panelZOrder(), uintptr(x), uintptr(y), uintptr(w), uintptr(h), SWP_NOACTIVATE|SWP_SHOWWINDOW)
	panelOpen = -1
	for i, s := range visible {
		if popupVisible && s == popupStack {
			panelOpen = i
		}
	}
	ensurePanelScales()
	requestPanelThumbs()
	renderPanel()
}

func panelHitSlot(x, y int32) slotHit {
	if panelCollapsed {
		return slotHit{index: -1}
	}
	f := computeDockFrame()
	fx, fy := float64(x), float64(y)
	nv := len(visible)
	for i, it := range f.items {
		var hit bool
		if isHorizontal() {
			hit = fx >= it.cx-it.span*0.5 && fx < it.cx+it.span*0.5 && fy >= f.gy0-float64(sc(34)) && fy <= f.gy1
		} else {
			hit = fy >= it.cy-it.span*0.5 && fy < it.cy+it.span*0.5 && fx >= f.gx0-float64(sc(22)) && fx <= f.gx1+float64(sc(22))
		}
		if hit {
			if i < nv {
				return slotHit{isQuick: false, index: i}
			}
			return slotHit{isQuick: true, index: i - nv}
		}
	}
	return slotHit{index: -1}
}

// quickInsertIndex 根据外部拖放落点 (x, y)，计算应插入到快捷启动区的精确位置（支持任意位置插入）。
func quickInsertIndex(x, y int32) int {
	nq := len(quickItems)
	if nq == 0 {
		return 0
	}
	f := computeDockFrame()
	nv := len(visible)
	axis := float64(y)
	if isHorizontal() {
		axis = float64(x)
	}
	for j := 0; j < nq; j++ {
		it := f.items[nv+j]
		c := it.cy
		if isHorizontal() {
			c = it.cx
		}
		if axis < c {
			return j
		}
	}
	return nq
}

func finishQuickReorder() {
	if quickReorderIdx < 0 {
		return
	}
	quickReorderIdx = -1
	panelDownQuick = -1
	syncQuickLaunchOrder()
	renderPanel()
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
	panelPosX, panelPosY = nx, ny
	if nx != r.Left || ny != r.Top {
		pSetWindowPos.Call(panelHwnd, panelZOrder(), uintptr(nx), uintptr(ny), 0, 0, SWP_NOSIZE|SWP_NOACTIVATE)
	}
	cfg.PanelX, cfg.PanelY, cfg.PanelPosSet = nx, ny, true
	saveConfig()
	if cfg.Theme != "clear" && cfg.GlassBlur > 0 {
		recapturePanelBackdrop()
	}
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
		files, pt := droppedFiles(wp)
		idx := quickInsertIndex(pt.X, pt.Y)
		added, moved := addQuickLaunchAt(idx, files...)
		if added > 0 {
			notify("已插入到快捷栏", fmt.Sprintf("已在拖放位置插入 %d 个常用项（长按图标可随时左右拖动调序）。", added))
		} else if moved > 0 {
			notify("已调整快捷栏位置", "已将应用移动到拖放的位置。")
		}
		return 0
	case WM_TIMER:
		switch wp {
		case timerPanelHide:
			pKillTimer.Call(hwnd, timerPanelHide)
			if cfg.AutoHide && !panelTracking && !popupVisible && !panelDragging && !panelRaised && quickReorderIdx < 0 {
				panelCollapsed = true
				updatePanel()
			}
			return 0
		case timerPanelAnim:
			if !stepPanelAnim() {
				stopPanelAnim()
			}
			renderPanel()
			return 0
		case timerQuickHold:
			pKillTimer.Call(hwnd, timerQuickHold)
			if panelDown && !panelDragging && panelDownQuick >= 0 && panelDownQuick < len(quickItems) {
				quickReorderIdx = panelDownQuick
				quickReordered = true
				panelMouseIn = false
				panelHover = slotHit{index: -1}
				stopPanelAnim()
				for i := range panelScales {
					panelScales[i] = 1.0
				}
				f := computeDockFrame()
				nv := len(visible)
				if nv+quickReorderIdx < len(f.items) {
					it := f.items[nv+quickReorderIdx]
					if isHorizontal() {
						quickDragAxis = it.cx
						quickDragOffset = it.cx - float64(panelDownLocal.X)
					} else {
						quickDragAxis = it.cy
						quickDragOffset = it.cy - float64(panelDownLocal.Y)
					}
				}
				hidePopup()
				renderPanel()
			}
			return 0
		}
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		pKillTimer.Call(hwnd, timerPanelHide)
		if panelCollapsed {
			panelCollapsed = false
			panelBackdrop = nil
			updatePanel()
		}
		if quickReorderIdx >= 0 && quickReorderIdx < len(quickItems) {
			f := computeDockFrame()
			nv := len(visible)
			nq := len(quickItems)
			axis := float64(y) + quickDragOffset
			if isHorizontal() {
				axis = float64(x) + quickDragOffset
			}
			// 限制在快捷启动区可视范围内顺滑跟随
			firstC, lastC := axis, axis
			if nq > 0 && nv+nq-1 < len(f.items) {
				if isHorizontal() {
					firstC = f.items[nv].cx - float64(sc(18))
					lastC = f.items[nv+nq-1].cx + float64(sc(18))
				} else {
					firstC = f.items[nv].cy - float64(sc(18))
					lastC = f.items[nv+nq-1].cy + float64(sc(18))
				}
			}
			quickDragAxis = math.Max(firstC, math.Min(lastC, axis))
			// 跨过左右/上下邻居中心即实时丝滑换位
			curIdx := quickReorderIdx
			for curIdx > 0 && nv+curIdx-1 < len(f.items) {
				nc := f.items[nv+curIdx-1].cy
				if isHorizontal() {
					nc = f.items[nv+curIdx-1].cx
				}
				if quickDragAxis < nc+float64(sc(6)) {
					quickItems[curIdx], quickItems[curIdx-1] = quickItems[curIdx-1], quickItems[curIdx]
					curIdx--
				} else {
					break
				}
			}
			for curIdx < nq-1 && nv+curIdx+1 < len(f.items) {
				nc := f.items[nv+curIdx+1].cy
				if isHorizontal() {
					nc = f.items[nv+curIdx+1].cx
				}
				if quickDragAxis > nc-float64(sc(6)) {
					quickItems[curIdx], quickItems[curIdx+1] = quickItems[curIdx+1], quickItems[curIdx]
					curIdx++
				} else {
					break
				}
			}
			quickReorderIdx = curIdx
			renderPanel()
			return 0
		}
		if panelDown {
			// 在快捷应用上按下等待长按时容忍轻微手抖(10px)，防止误触发整条 Dock 拖动
			thresh := sc(4)
			if panelDownQuick >= 0 {
				thresh = sc(10)
			}
			if !panelDragging && (abs32(x-panelDownLocal.X) > thresh || abs32(y-panelDownLocal.Y) > thresh) {
				pKillTimer.Call(hwnd, timerQuickHold)
				panelDownQuick = -1
				panelDragging = true
				panelMouseIn = false
				panelHover = slotHit{index: -1}
				stopPanelAnim()
				for i := range panelScales {
					panelScales[i] = 1.0
				}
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
		panelMouseX, panelMouseY = float64(x), float64(y)
		panelMouseIn = true
		panelHover = panelHitSlot(x, y)
		startPanelAnim()
		return 0
	case WM_MOUSELEAVE:
		panelTracking = false
		if quickReorderIdx >= 0 {
			return 0
		}
		panelMouseIn = false
		panelHover = slotHit{index: -1}
		startPanelAnim() // 平滑回落至 1.0 后自动停掉定时器
		if cfg.AutoHide && !popupVisible && !panelDragging && !panelRaised {
			pSetTimer.Call(hwnd, timerPanelHide, 450, 0)
		}
		return 0
	case WM_LBUTTONDOWN:
		if panelCollapsed {
			panelCollapsed = false
			panelBackdrop = nil
			updatePanel()
			return 0
		}
		x, y := lparamXY(lp)
		hit := panelHitSlot(x, y)
		panelDown = true
		panelDragging = false
		quickReorderIdx = -1
		quickReordered = false
		panelDownQuick = -1
		panelDownLocal = POINT{x, y}
		dragStartCur = cursorPos()
		dragStartRect = windowRect(hwnd)
		if hit.isQuick && hit.index >= 0 && hit.index < len(quickItems) {
			panelDownQuick = hit.index
			// 长按 220ms 浮起图标进入左右/上下拖动排序模式
			pSetTimer.Call(hwnd, timerQuickHold, 220, 0)
		}
		pSetCapture.Call(hwnd)
		return 0
	case WM_LBUTTONUP:
		pKillTimer.Call(hwnd, timerQuickHold)
		if panelDown {
			wasDrag := panelDragging
			wasReorder := quickReorderIdx >= 0 || quickReordered
			panelDown = false
			panelDownQuick = -1
			quickReordered = false
			pReleaseCapture.Call()
			if wasReorder {
				finishQuickReorder()
			} else if wasDrag {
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
		pKillTimer.Call(hwnd, timerQuickHold)
		if panelDown {
			panelDown = false
			panelDownQuick = -1
			quickReordered = false
			if quickReorderIdx >= 0 {
				finishQuickReorder()
			} else {
				finishDrag()
			}
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		panelMenu(panelHitSlot(x, y))
		return 0
	case WM_DESTROY:
		stopPanelAnim()
		if panelCanvas != nil {
			panelCanvas.close()
			panelCanvas = nil
		}
		panelBackdrop = nil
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
		menuItem{ID: 10, Text: "收纳设置…（模糊度/透明度/类型）"},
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
		menuItem{ID: 11, Text: "外观：苹果液态毛玻璃", Checked: cfg.Theme == "glass"},
		menuItem{ID: 12, Text: "外观：纯透明（无底框）", Checked: cfg.Theme == "clear"},
		menuItem{ID: 13, Text: "外观：深色磨砂玻璃", Checked: cfg.Theme == "frosted"},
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
		panelBackdrop = nil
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
	if panelCanvas == nil || panelCanvas.w != w || panelCanvas.h != h {
		if panelCanvas != nil {
			panelCanvas.close()
		}
		panelCanvas = newCanvas(w, h)
		if panelCanvas == nil {
			return
		}
	}
	cv := panelCanvas
	clear(cv.bits)
	cv.resetClip()

	if panelCollapsed {
		cr := float64(min(w, h)) * 0.5
		cv.fillRound(0, 0, float64(w), float64(h), cr, argb(150, 245, 248, 255))
		cv.strokeRound(0.5, 0.5, float64(w)-0.5, float64(h)-0.5, cr, 1.0, argb(210, 255, 255, 255))
		cv.presentLayered(panelHwnd)
		return
	}

	f := computeDockFrame()
	isClear := cfg.Theme == "clear"
	isDark := cfg.Theme == "frosted"
	rad := float64(sc(22))

	// 1. 绘制动态居中伸展的苹果液态毛玻璃底座（仅在底座区域有像素，上方跃出层与左右缓冲保持全透明穿透！）
	if isClear {
		if panelDragging {
			cv.fillRound(f.gx0, f.gy0, f.gx1, f.gy1, rad, argb(32, 255, 255, 255))
			cv.strokeRound(f.gx0+0.5, f.gy0+0.5, f.gx1-0.5, f.gy1-0.5, rad, 1.2, argb(150, 255, 255, 255))
		} else {
			// 纯透明模式下给底座放 Alpha=1 隐形接收层，鼠标滑过任意位置都能丝滑触发波浪放大
			cv.fillRound(f.gx0, f.gy0, f.gx1, f.gy1, rad, argb(1, 0, 0, 0))
		}
	} else {
		blur := cfg.GlassBlur
		bd := panelBackdrop
		if panelDragging {
			blur = 0
			bd = nil
		}
		cv.drawLiquidGlassRect(f.gx0, f.gy0, f.gx1, f.gy1, rad, cfg.GlassOpacity, blur, isDark, bd)
	}

	// 2. 分隔线（同时存在叠放与快捷启动软件时）
	if f.hasSep {
		if isHorizontal() {
			sx := int32(math.Round(f.sepPos))
			cv.fillRect(sx, int32(f.gy0)+sc(14), sx+1, int32(f.gy1)-sc(14), argb(110, 255, 255, 255))
		} else {
			sy := int32(math.Round(f.sepPos))
			cv.fillRect(int32(f.gx0)+sc(14), sy, int32(f.gx1)-sc(14), sy+1, argb(110, 255, 255, 255))
		}
	}

	shadowA := byte(175)
	if isClear {
		shadowA = 215
	}
	nv := len(visible)
	baseCS := float64(sc(39))
	thumbSz := sc(62)

	// 按放大系数从小到大排序绘制，确保鼠标下最大的图标始终在最上层（正宗 MacBook Z 序）
	order := make([]int, len(f.items))
	for i := range order {
		order[i] = i
	}
	for i := 1; i < len(order); i++ {
		cur := order[i]
		j := i - 1
		for j >= 0 && f.items[order[j]].scale > f.items[cur].scale {
			order[j+1] = order[j]
			j--
		}
		order[j+1] = cur
	}

	// 3. 逐项绘制（底边锚定+微浮起冲出玻璃顶边 + 全浮点亚像素零抖动！长按拖动重排的图标最后浮在最顶层绘制）
	dragItemIdx := -1
	if quickReorderIdx >= 0 && quickReorderIdx < len(quickItems) {
		dragItemIdx = nv + quickReorderIdx
	}
	for _, i := range order {
		itPos := f.items[i]
		scVal := itPos.scale
		cs := baseCS * scVal

		var iconBotY, cx float64
		var labelY0, labelY1 int32
		if isHorizontal() {
			cx = itPos.cx
			// 图标底边稳稳锚在文字上方，随放大轻盈微浮起并冲破玻璃顶边，形成优雅波浪拱形！
			iconBotY = f.gy0 + float64(sc(54)) - (scVal-1.0)*float64(sc(10))
			labelY0 = int32(f.gy0) + sc(57)
			labelY1 = int32(f.gy0) + sc(74)
		} else {
			cx = itPos.cx
			iconBotY = itPos.cy + float64(sc(14))
			labelY0 = int32(math.Round(itPos.cy)) + sc(16)
			labelY1 = labelY0 + sc(16)
		}

		if i == dragItemIdx {
			// 在落位槽绘制柔和玻璃占位提示框，清晰指示松手后会落在这里
			px0, py0 := cx-baseCS*0.52, iconBotY-baseCS*1.04
			px1, py1 := cx+baseCS*0.52, iconBotY+baseCS*0.04
			cv.fillRound(px0, py0, px1, py1, float64(sc(11)), argb(34, 255, 255, 255))
			cv.strokeRound(px0+0.5, py0+0.5, px1-0.5, py1-0.5, float64(sc(11)), 1.2, argb(135, 255, 255, 255))
			continue
		}

		if i < nv {
			st := visible[i]
			// 仅当前已点开的叠放显示柔和选中态指示点（MacBook 风格小亮白圆点！）
			if i == panelOpen && isHorizontal() {
				cv.fillCircle(cx, f.gy1-float64(sc(4)), float64(sc(2)), argb(235, 255, 255, 255))
			}
			drawStackIconAnchored(cv, st, cx, iconBotY, cs, scVal, thumbSz)
			half := int32(math.Round(itPos.span * 0.5))
			cxi := int32(math.Round(cx))
			cv.drawText(st.Name, cxi-half+sc(2), labelY0, cxi+half-sc(2), labelY1, fontLabel, colTextWhite, shadowA, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		} else {
			qi := &quickItems[i-nv]
			ix := cx - cs*0.5
			iy := iconBotY - cs
			if t := getThumbCached(qi, thumbSz); t != nil {
				if t.opaque {
					cv.drawSoftShadow(ix, iy+float64(sc(2)), ix+cs, iy+cs+float64(sc(2)), float64(sc(9))*scVal, float64(sc(5)), 68)
					cv.drawThumbFloat(t, ix, iy, cs, float64(sc(9))*scVal)
				} else {
					cv.drawThumbFloat(t, ix, iy, cs, 0)
				}
			} else {
				cv.fillRound(ix+2, iy+2, ix+cs-2, iy+cs-2, float64(sc(9))*scVal, argb(48, 255, 255, 255))
			}
			half := int32(math.Round(itPos.span * 0.5))
			cxi := int32(math.Round(cx))
			cv.drawText(qi.Name, cxi-half+sc(2), labelY0, cxi+half-sc(2), labelY1, fontLabel, colTextWhite, shadowA, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
	}

	// 4. 长按浮起拖动中的快捷应用：最后绘制在最顶层，带微放大、浮起投影与发光描边
	if dragItemIdx >= 0 && dragItemIdx < len(f.items) && quickReorderIdx >= 0 && quickReorderIdx < len(quickItems) {
		qi := &quickItems[quickReorderIdx]
		scVal := 1.26
		cs := baseCS * scVal
		var cx, iconBotY float64
		var labelY0, labelY1 int32
		if isHorizontal() {
			cx = quickDragAxis
			iconBotY = f.gy0 + float64(sc(46))
			labelY0 = int32(f.gy0) + sc(57)
			labelY1 = int32(f.gy0) + sc(74)
		} else {
			cx = f.items[dragItemIdx].cx
			iconBotY = quickDragAxis + float64(sc(10))
			labelY0 = int32(math.Round(quickDragAxis)) + sc(16)
			labelY1 = labelY0 + sc(16)
		}
		ix := cx - cs*0.5
		iy := iconBotY - cs
		radI := float64(sc(11)) * scVal
		cv.drawSoftShadow(ix-float64(sc(2)), iy+float64(sc(4)), ix+cs+float64(sc(2)), iy+cs+float64(sc(6)), radI, float64(sc(8)), 118)
		if t := getThumbCached(qi, thumbSz); t != nil {
			if t.opaque {
				cv.drawThumbFloat(t, ix, iy, cs, float64(sc(9))*scVal)
			} else {
				cv.drawThumbFloat(t, ix, iy, cs, 0)
			}
		} else {
			cv.fillRound(ix+2, iy+2, ix+cs-2, iy+cs-2, float64(sc(9))*scVal, argb(72, 255, 255, 255))
		}
		cv.strokeRound(ix-float64(sc(2)), iy-float64(sc(2)), ix+cs+float64(sc(2)), iy+cs+float64(sc(2)), radI, 1.5, argb(195, 255, 255, 255))
		half := int32(math.Round(float64(pItemW()) * 0.55))
		cxi := int32(math.Round(cx))
		cv.drawText(qi.Name, cxi-half, labelY0, cxi+half, labelY1, fontLabel, colTextWhite, 210, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	}
	cv.presentLayered(panelHwnd)
}

// drawStackIconAnchored 以底边 (cx, botY) 为锚点向上平滑放大绘制叠放卡片（全浮点亚像素，彻底无抖动）。
func drawStackIconAnchored(cv *Canvas, st *Stack, cx, botY, cs, scaleFactor float64, thumbSz int32) {
	rad := float64(sc(9)) * scaleFactor
	x0 := cx - cs*0.5
	y0 := botY - cs
	n := min(len(st.Items), 3)

	backCols := []uint32{colCardFront, colCardMid, colCardBack}
	for k := n - 1; k >= 1; k-- {
		shrink := float64(k) * float64(sc(3)) * scaleFactor
		lift := float64(k) * float64(sc(3)) * scaleFactor
		bw := cs - shrink*2
		bx0 := cx - bw*0.5
		by0 := y0 - lift
		cv.drawSoftShadow(bx0, by0+1, bx0+bw, by0+cs*0.45, rad-1, float64(sc(3)), 26)
		cv.fillRound(bx0, by0, bx0+bw, by0+cs, rad-float64(k), backCols[k])
		cv.strokeRound(bx0+0.5, by0+0.5, bx0+bw-0.5, by0+cs-0.5, rad-float64(k), 1.0, colGlassHair)
	}

	shA := byte(min(70+int((scaleFactor-1.0)*85), 112))
	cv.drawSoftShadow(x0, y0+float64(sc(2)), x0+cs, y0+cs+float64(sc(2)), rad, float64(sc(5)), shA)

	t := getThumbCached(&st.Items[0], thumbSz)
	if t != nil && t.opaque {
		cv.fillRound(x0, y0, x0+cs, y0+cs, rad, argb(238, 255, 255, 255))
		pad := float64(sc(2)) * scaleFactor
		cv.drawThumbFloat(t, x0+pad, y0+pad, cs-pad*2, float64(sc(7))*scaleFactor)
		cv.strokeRound(x0+0.5, y0+0.5, x0+cs-0.5, y0+cs-0.5, rad, 1.0, colCardEdge)
	} else {
		cv.fillRound(x0, y0, x0+cs, y0+cs, rad, colCardFront)
		cv.strokeRound(x0+0.5, y0+0.5, x0+cs-0.5, y0+cs-0.5, rad, 1.0, colCardEdge)
		if t != nil {
			pad := float64(sc(4)) * scaleFactor
			cv.drawThumbFloat(t, x0+pad, y0+pad, cs-pad*2, 0)
		}
	}

	if cnt := len(st.Items); cnt >= 2 {
		label := fmt.Sprintf("%d", cnt)
		if cnt > 99 {
			label = "99+"
		}
		bh := sc(14)
		bw := max(bh, textWidth(label, fontBadge)+sc(8))
		bx1 := int32(math.Round(x0+cs)) + sc(4)
		by0 := int32(math.Round(y0)) - sc(3)
		bx0 := bx1 - bw
		by1 := by0 + bh
		cv.drawSoftShadow(float64(bx0), float64(by0+1), float64(bx1), float64(by1+1), float64(bh)*0.5, float64(sc(3)), 58)
		cv.fillRound(float64(bx0), float64(by0), float64(bx1), float64(by1), float64(bh)*0.5, argb(190, 24, 30, 42))
		cv.strokeRound(float64(bx0)+0.5, float64(by0)+0.5, float64(bx1)-0.5, float64(by1)-0.5, float64(bh)*0.5, 1.0, argb(115, 255, 255, 255))
		cv.drawText(label, bx0, by0, bx1, by1, fontBadge, colTextWhite, 0, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	}
}
