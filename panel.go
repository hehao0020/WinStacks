package main

// 桌面叠放栏：正宗 MacBook / MyDockFinder 连续余弦波浪放大物理引擎（零抖动）
// + 苹果 Liquid Glass 可调毛玻璃 + 常用软件拖拽固定直达启动 + 自动贴边收起 + 全局快捷键呼出。

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"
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
	gx0, gy0, gx1, gy1 float64   // 动态伸缩的玻璃底座矩形（在窗口坐标系内）
	sepPositions       []float64 // 各分区间的分隔线位置（0~2 条）
	todoStart, todoEnd int       // 待办区在 items 中的 [start, end) 范围（仅给待办区显示独立高亮框）
	items              []dockItemPos
}

var (
	panelHwnd         uintptr
	panelOwnerHwnd    uintptr
	panelCls          *uint16
	panelCanvas       *Canvas
	panelBackdrop     *BackdropSample // 覆盖整个固定外框的 1/4 降采样背景，玻璃伸缩时像素严格对齐零漂移
	panelBackdropX    int32           // 当前 panelBackdrop 对应的展开窗口坐标与尺寸（自动隐藏收起/滑出时直接复用，0ms 无闪现！）
	panelBackdropY    int32
	panelBackdropW    int32
	panelBackdropH    int32
	panelHover        = slotHit{index: -1}
	panelOpen         = -1
	panelScales       []float64 // 连续平滑放大系数 (1.0 ~ 1.54)
	panelAnimOn       bool
	panelMouseIn      bool
	panelMouseX       float64
	panelMouseY       float64
	panelDown         bool
	panelDragging     bool
	panelTracking     bool
	panelCollapsed    bool
	panelRaised       bool
	panelMenuOpen     bool
	panelHideWatch    bool
	panelLeaveSince   time.Time
	panelPosX         int32
	panelPosY         int32
	panelPrevHeadroom int32 // 记录上次展开时的透明 headroom，切换高度档位时锚定玻璃底边纹丝不动！
	panelPrevEH       int32
	panelPrevEW       int32
	panelEdgeSide     int // 自动隐藏贴边方向：横排 0=底边 1=顶边；竖排 0=右边 1=左边
	dragStartCur      POINT
	dragStartRect     RECT
	panelDownLocal    POINT
	panelPressed      = slotHit{index: -1} // 按下瞬间微缩按压反馈
	panelDownQuick    = -1                 // 按下时命中的快捷启动应用索引
	quickReorderIdx   = -1                 // >=0 表示已进入长按拖动重排模式，当前正在拖动的快捷应用索引
	quickDragAxis     float64              // 长按拖动中图标跟随鼠标的实时主轴位置
	quickDragOffset   float64              // 按下点到图标中心的偏移量
	quickReordered    bool                 // 本次按下是否触发了长按重排（避免松手误启动应用）
	// MacBook 风格启动弹跳 + 正在启动状态胶囊反馈（1.25 秒后自动停机，0 后台残留）
	launchIdx   = -1
	launchText  string
	launchStart time.Time
	// 玻璃底座像素缓存：静止/弹跳/切换气泡等底座未伸缩的帧直接 0.05ms memcpy，极大降低办公电脑 CPU 占用
	panelGlassBuf []uint32
	panelGlassKey panelGlassState
)

type panelGlassState struct {
	w, h     int32
	gx0, gy0 int32
	gx1, gy1 int32
	opacity  int
	blur     int
	dark     bool
	isClear  bool
	dragging bool
	backdrop *BackdropSample
}

func isHorizontal() bool { return cfg != nil && cfg.Layout == "horizontal" }
func labelMode() string {
	if cfg != nil && (cfg.LabelMode == "hover" || cfg.LabelMode == "always" || cfg.LabelMode == "never") {
		return cfg.LabelMode
	}
	return "hover"
}
func pW() int32     { return sc(82) }
func pItemW() int32 { return sc(70) }
func pItemH() int32 {
	if labelMode() == "always" {
		return sc(68)
	}
	if isHorizontal() {
		return sc(52) // 悬停/无字模式隐藏底部文字，玻璃底座更精致紧凑（正宗 MacBook 比例）
	}
	return sc(54)
}
func pPad() int32 { return sc(8) }
func pSep() int32 { return sc(14) }
func pHeadroom() int32 {
	h := int32(46)
	if labelMode() == "hover" {
		h = 68 // 横排悬停模式预留透明跃出+悬浮气泡空间，完整文件名绝不裁切
	}
	if hasActiveTodoBounce() {
		extra := int32(todoMaxBouncePx(todoBounceHeightMode()) * 1.80)
		if hasTodoStyleActive("vine") {
			vineH := int32(todoVineMaxPx()/float64(sc(100))*100.0) + 38
			if vineH > extra {
				extra = vineH
			}
		} else if hasTodoStyleActive("coin") {
			extra += 68 // 预留清晰间距(16) + 大问号方块(20~22) + 最高临界金币(27) 空间
		}
		if extra > h-12 {
			h = extra + 18
		}
	}
	return sc(int(h))
}
func pSideBuf() int32 { return sc(46) } // 沿主轴两端透明伸展余量（窗口不动，玻璃居中伸展零抖动）
func pVertPop() int32 { // 竖排左右透明跃出余量（日常紧凑省内存，仅主动演示绕屏时扩大）
	if !isHorizontal() && hasActiveTodoBounce() {
		if hasTodoStyleActive("vine") && todoGrowSeconds() > 0 {
			return sc(180)
		}
		return sc(108)
	}
	return sc(26)
}

func hasPanelItems() bool  { return len(visible) > 0 || len(quickItems) > 0 }
func totalPanelCount() int { return len(visible) + len(quickItems) }

// baseDockDims 返回静止状态（所有图标 scale=1.0）下玻璃底座自身的逻辑宽高。
func baseDockDims() (int32, int32) {
	nv := len(visible)
	nt := todoQuickCount()
	na := len(quickItems) - nt
	sepCount := int32(0)
	if nv > 0 && (nt > 0 || na > 0) {
		sepCount++
	}
	if nt > 0 && na > 0 {
		sepCount++
	}
	n := int32(nv + nt + na)
	sep := sepCount * pSep()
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
		dw, dh := baseDockDims()
		if isHorizontal() {
			// 宽裕隐形触发热区（视觉上仍仅画贴边 156x6 细光条），鼠标滑向边缘 0ms 瞬时呼出
			return max(sc(220), min(dw, sc(420))), sc(22)
		}
		return sc(22), max(sc(180), min(dh, sc(360)))
	}
	return panelExpandedSize()
}

// panelKeepAliveRect 计算自动隐藏展开时的慷慨悬停保活热区：
// 覆盖完整玻璃底座、放大跃出图标、悬浮名称气泡，并与贴边任务栏/屏幕边缘之间完全连通，鼠标在周边移动绝不会误隐。
func panelKeepAliveRect(glass, wa RECT, horiz bool) RECT {
	if horiz {
		r := RECT{
			Left:   glass.Left - sc(56),
			Top:    glass.Top - sc(96),
			Right:  glass.Right + sc(56),
			Bottom: glass.Bottom + sc(72),
		}
		if (glass.Top+glass.Bottom)/2 >= (wa.Top+wa.Bottom)/2 {
			if wa.Bottom > r.Bottom {
				r.Bottom = wa.Bottom
			}
		} else {
			if wa.Top < r.Top {
				r.Top = wa.Top
			}
		}
		return r
	}
	r := RECT{
		Left:   glass.Left - sc(88),
		Top:    glass.Top - sc(56),
		Right:  glass.Right + sc(88),
		Bottom: glass.Bottom + sc(56),
	}
	if (glass.Left+glass.Right)/2 >= (wa.Left+wa.Right)/2 {
		if wa.Right > r.Right {
			r.Right = wa.Right
		}
	} else {
		if wa.Left < r.Left {
			r.Left = wa.Left
		}
	}
	return r
}

func startAutoHideWatch() {
	if panelHwnd == 0 || !cfg.AutoHide || panelCollapsed {
		return
	}
	if !panelHideWatch {
		panelHideWatch = true
		pSetTimer.Call(panelHwnd, timerPanelHide, 150, 0)
	}
}

func stopAutoHideWatch() {
	if panelHideWatch {
		panelHideWatch = false
		if panelHwnd != 0 {
			pKillTimer.Call(panelHwnd, timerPanelHide)
		}
	}
	panelLeaveSince = time.Time{}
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

func slotRect(stackIdx int) RECT {
	f := computeDockFrame()
	slots, _, _, _ := dockOrderedSlots()
	sIdx := dockSlotIndex(slots, false, stackIdx)
	if sIdx < 0 || sIdx >= len(f.items) {
		return RECT{}
	}
	it := f.items[sIdx]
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
	slots, sepBreaks, _, _ := dockOrderedSlots()
	n := len(slots)
	out := make([]float64, n)
	sep := float64(pSep())
	isBreak := func(idx int) bool {
		for _, b := range sepBreaks {
			if b == idx {
				return true
			}
		}
		return false
	}
	if isHorizontal() {
		slot := float64(pItemW())
		cur := float64(pSideBuf()+pPad()) + slot*0.5
		for i := 0; i < n; i++ {
			if isBreak(i) {
				cur += sep
			}
			out[i] = cur
			cur += slot
		}
	} else {
		slot := float64(pItemH())
		cur := float64(pSideBuf()+pPad()) + slot*0.5
		for i := 0; i < n; i++ {
			if isBreak(i) {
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
	slots, sepBreaks, todoStart, todoEnd := dockOrderedSlots()
	n := len(slots)
	sep := float64(pSep())
	totalSep := float64(len(sepBreaks)) * sep
	isBreak := func(idx int) bool {
		for _, b := range sepBreaks {
			if b == idx {
				return true
			}
		}
		return false
	}
	w, h := panelExpandedSize()
	f := dockFrame{
		sepPositions: make([]float64, 0, len(sepBreaks)),
		todoStart:    todoStart,
		todoEnd:      todoEnd,
		items:        make([]dockItemPos, n),
	}

	if isHorizontal() {
		baseSlot := float64(pItemW())
		push := float64(sc(38)) // 图标放大时自然推开邻居的宽度系数，绝不互相挤压
		total := float64(pPad()*2) + totalSep
		for i := 0; i < n; i++ {
			sp := baseSlot + (panelScales[i]-1.0)*push
			f.items[i].span = sp
			f.items[i].scale = panelScales[i]
			total += sp
		}
		// 夹在固定窗口宽度内防越界
		maxW := float64(w - sc(4))
		if total > maxW {
			denom := total - float64(pPad()*2) - totalSep
			if denom > 1 {
				ratio := math.Max(0.1, (maxW-float64(pPad()*2)-totalSep)/denom)
				total = maxW
				for i := range f.items {
					f.items[i].span *= ratio
				}
			}
		}
		f.gx0 = (float64(w) - total) * 0.5
		f.gx1 = f.gx0 + total
		f.gy0 = float64(pHeadroom())
		f.gy1 = float64(h)

		cur := f.gx0 + float64(pPad())
		for i := 0; i < n; i++ {
			if isBreak(i) {
				f.sepPositions = append(f.sepPositions, cur+sep*0.5)
				cur += sep
			}
			f.items[i].cx = cur + f.items[i].span*0.5
			f.items[i].cy = (f.gy0 + f.gy1) * 0.5
			cur += f.items[i].span
		}
	} else {
		baseSlot := float64(pItemH())
		push := float64(sc(28))
		total := float64(pPad()*2) + totalSep
		for i := 0; i < n; i++ {
			sp := baseSlot + (panelScales[i]-1.0)*push
			f.items[i].span = sp
			f.items[i].scale = panelScales[i]
			total += sp
		}
		maxH := float64(h - sc(4))
		if total > maxH {
			denom := total - float64(pPad()*2) - totalSep
			if denom > 1 {
				ratio := math.Max(0.1, (maxH-float64(pPad()*2)-totalSep)/denom)
				total = maxH
				for i := range f.items {
					f.items[i].span *= ratio
				}
			}
		}
		f.gx0 = float64(pVertPop())
		f.gx1 = float64(w - pVertPop())
		f.gy0 = (float64(h) - total) * 0.5
		f.gy1 = f.gy0 + total

		cur := f.gy0 + float64(pPad())
		for i := 0; i < n; i++ {
			if isBreak(i) {
				f.sepPositions = append(f.sepPositions, cur+sep*0.5)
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
	panelOwnerHwnd = desktopIconHost()
	panelHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_LAYERED|WS_EX_ACCEPTFILES,
		uintptr(unsafe.Pointer(panelCls)), uintptr(unsafe.Pointer(u16("桌面叠放"))),
		WS_POPUP, 0, 0, 10, 10, panelOwnerHwnd, 0, hInstance, 0)
	pDragAcceptFiles.Call(panelHwnd, 1)
	applyPanelTheme()
}

// syncPanelDesktopOwner 在动态壁纸启动/重启或显示器变更后，重新把叠放栏绑定到最新的桌面图标层宿主窗口，防止被壁纸盖住。
func syncPanelDesktopOwner() {
	if panelHwnd == 0 {
		return
	}
	host := desktopIconHost()
	if host != 0 && host != panelOwnerHwnd {
		safeCall(pSetWindowLongPtrW, panelHwnd, gwlHwndParent, host)
		panelOwnerHwnd = host
	}
}

func applyPanelTheme() {
	if panelHwnd == 0 {
		return
	}
	panelGlassBuf = nil
	applyBackdrop(panelHwnd, accentDisabled, 0, false)
	renderPanel()
}

func setTheme(theme string) {
	cfg.Theme = theme
	saveConfig()
	panelGlassBuf = nil
	if theme == "clear" {
		panelBackdrop = nil
	} else {
		// 每次切回液态玻璃/深色磨砂时强制重采背后壁纸，避免旧/空背景导致需要挪一下才显示
		recapturePanelBackdrop()
	}
	applyPanelTheme()
	applyPopupTheme()
	applySearchTheme()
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
	panelGlassBuf = nil
	renderPanel()
	if popupVisible {
		renderPopup()
	}
	if sideVisible {
		renderSide()
	}
	if searchVisible {
		renderSearch()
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
	panelGlassBuf = nil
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
	if searchVisible {
		renderSearch()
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

func setLabelMode(mode string) {
	if mode != "hover" && mode != "always" && mode != "never" || labelMode() == mode {
		return
	}
	// 切换名称显示模式时锚定玻璃底座底边（横排）或中心（竖排），防止 Dock 上下跳动
	oldW, oldH := panelExpandedSize()
	cfg.LabelMode = mode
	newW, newH := panelExpandedSize()
	if cfg.PanelPosSet {
		if isHorizontal() {
			cfg.PanelY += oldH - newH
		} else {
			cfg.PanelX += (oldW - newW) / 2
			cfg.PanelY += (oldH - newH) / 2
		}
		saveCurrentDisplayPos(cfg.PanelX, cfg.PanelY)
	}
	panelBackdrop = nil
	saveConfig()
	updatePanel()
	if settingsVisible {
		renderSettings()
	}
}

func setAutoHide(on bool) {
	cfg.AutoHide = on
	saveConfig()
	if !on {
		stopAutoHideWatch()
		if panelCollapsed {
			panelCollapsed = false
			updatePanel()
		}
	} else if !popupVisible && !panelRaised {
		// 开启自动隐藏前若展开态背景还未缓存，先保留现有缓存方便下次 0ms 秒出
		stopAutoHideWatch()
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
	stopAutoHideWatch()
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
		stopAutoHideWatch()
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
	panelBackdropX, panelBackdropY, panelBackdropW, panelBackdropH = panelPosX, panelPosY, w, h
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
			damp := 0.28 * animSpeedFactor()
			if damp > 0.62 {
				damp = 0.62
			}
			panelScales[i] += ds * damp // 随动画速度档位丝滑追踪
			moving = true
		}
	}
	// MacBook 启动弹跳 + 正在启动状态胶囊（1.25 秒后自动结束，零后台占用）
	if launchIdx >= 0 || launchText != "" {
		if time.Since(launchStart) >= 1250*time.Millisecond {
			launchIdx = -1
			launchText = ""
		} else {
			moving = true
		}
	}
	// 有未完成的待办文件时保持弹跳提醒动画；但若电脑进入睡眠或无鼠键操作超过 90 秒，
	// 自动暂停 60fps 定时器（0% CPU），彻底杜绝阻止笔记本熄屏或待机！
	if !systemSleeping && !panelDragging && !panelCollapsed && quickReorderIdx < 0 && hasActiveTodoBounce() {
		if panelMouseIn || systemIdleMs() < 90_000 {
			moving = true
			if hasTodoStyleActive("vine") {
				syncVineBorder()
			}
		}
	} else if vineBorderActive {
		hideVineBorder()
	}
	return moving
}

// triggerLaunchFeedback 触发 MacBook 风格双段弹跳 + 发光启动点 +「正在启动…」悬浮气泡。
func triggerLaunchFeedback(itemIdx int, text string) {
	if panelHwnd == 0 || !cfg.ShowPanel || panelCollapsed {
		return
	}
	launchIdx = itemIdx
	launchText = text
	launchStart = time.Now()
	startPanelAnim()
	renderPanel()
}

// triggerStackLaunchFeedback 从展开面板/右侧分栏/全局秒搜启动文件或软件时，在对应 Dock 图标上给出清晰弹跳与启动提示。
func triggerStackLaunchFeedback(st *Stack, path string) {
	name := displayNameFor(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(path))
	verb := "正在打开 "
	if appExts[ext] || ext == ".exe" {
		verb = "正在启动 "
	}
	slots, _, _, _ := dockOrderedSlots()
	idx := -1
	for j, q := range quickItems {
		if strings.EqualFold(q.Path, path) {
			idx = dockSlotIndex(slots, true, j)
			break
		}
	}
	if idx < 0 && st != nil {
		for i, s := range visible {
			if s == st {
				idx = dockSlotIndex(slots, false, i)
				break
			}
		}
	}
	if idx < 0 && len(visible) > 0 {
		// 从全局搜索打开且不在快捷区时，反查所属叠放
		dir := strings.ToLower(filepath.Dir(path))
		for i, s := range visible {
			if strings.HasPrefix(dir, strings.ToLower(s.Dir)) {
				idx = dockSlotIndex(slots, false, i)
				break
			}
		}
	}
	triggerLaunchFeedback(idx, verb+name+"…")
}

// launchBounceOffset 计算正宗 MacBook 双跳衰减弹跳高度（0~380ms 第一跳 16px，380~720ms 第二跳 8px）。
func launchBounceOffset(idx int) float64 {
	if idx < 0 || idx != launchIdx {
		return 0
	}
	ms := float64(time.Since(launchStart).Milliseconds())
	switch {
	case ms >= 0 && ms < 380:
		return math.Sin(math.Pi*ms/380.0) * float64(sc(16))
	case ms >= 380 && ms < 720:
		return math.Sin(math.Pi*(ms-380.0)/340.0) * float64(sc(8))
	default:
		return 0
	}
}

func updatePanel() {
	if panelHwnd == 0 {
		return
	}
	syncPanelDesktopOwner()
	if !cfg.ShowPanel || !hasPanelItems() {
		pShowWindow.Call(panelHwnd, SW_HIDE)
		panelBackdrop = nil
		panelGlassBuf = nil
		return
	}
	ew, eh := panelExpandedSize()
	var ex, ey int32
	if sx, sy, ok := loadCurrentDisplayPos(); ok {
		ex, ey = sx, sy
		// 若仅因切换待办高度档位导致透明跃出缓冲区大小变化，锚定玻璃底座底边/中心位置纹丝不动！
		if panelPrevEH > 0 && panelPrevEW > 0 && (panelPrevEH != eh || panelPrevEW != ew) {
			if isHorizontal() && panelPrevHeadroom > 0 && panelPrevEH != eh {
				ey += panelPrevEH - eh
				ex += (panelPrevEW - ew) / 2
			} else if !isHorizontal() && panelPrevEW != ew {
				ex += (panelPrevEW - ew) / 2
			}
			saveCurrentDisplayPos(ex, ey)
		}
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
	panelPrevEW, panelPrevEH = ew, eh
	panelPrevHeadroom = pHeadroom()
	panelGlassBuf = nil

	w, h := panelSize()
	x, y := ex, ey
	if panelCollapsed {
		if isHorizontal() {
			x = ex + (ew-w)/2
			x = max(wa.Left+sc(8), min(x, wa.Right-w-sc(8)))
			if (ey + eh/2) > (wa.Top+wa.Bottom)/2 {
				panelEdgeSide = 0
				y = wa.Bottom - h
			} else {
				panelEdgeSide = 1
				y = wa.Top
			}
		} else {
			y = ey + (eh-h)/2
			y = max(wa.Top+sc(8), min(y, wa.Bottom-h-sc(8)))
			if (ex + ew/2) > (wa.Left+wa.Right)/2 {
				panelEdgeSide = 0
				x = wa.Right - w
			} else {
				panelEdgeSide = 1
				x = wa.Left
			}
		}
	}

	panelPosX, panelPosY = x, y

	if !panelCollapsed && cfg.Theme != "clear" && cfg.GlassBlur > 0 {
		cacheValid := panelBackdrop != nil && panelBackdropX == x && panelBackdropY == y && panelBackdropW == w && panelBackdropH == h
		if !cacheValid {
			pShowWindow.Call(panelHwnd, SW_HIDE)
			panelBackdrop = captureBackdrop(x, y, w, h)
			panelBackdropX, panelBackdropY, panelBackdropW, panelBackdropH = x, y, w, h
		}
	} else if cfg.Theme == "clear" || cfg.GlassBlur <= 0 {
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
	syncTodoTimer()
	renderPanel()
	if cfg.AutoHide && !panelCollapsed {
		startAutoHideWatch()
	} else {
		stopAutoHideWatch()
	}
}

func panelHitSlot(x, y int32) slotHit {
	if panelCollapsed {
		return slotHit{index: -1}
	}
	f := computeDockFrame()
	slots, _, _, _ := dockOrderedSlots()
	fx, fy := float64(x), float64(y)
	for i, it := range f.items {
		var hit bool
		if isHorizontal() {
			hit = fx >= it.cx-it.span*0.5 && fx < it.cx+it.span*0.5 && fy >= f.gy0-float64(sc(34)) && fy <= f.gy1
		} else {
			hit = fy >= it.cy-it.span*0.5 && fy < it.cy+it.span*0.5 && fx >= f.gx0-float64(sc(22)) && fx <= f.gx1+float64(sc(22))
		}
		if hit && i < len(slots) {
			return slots[i]
		}
	}
	return slotHit{index: -1}
}

// dockSlotIndex 在统一槽位映射中查找指定叠放/快捷项的真实下标（兼容待办区左/中/右任意位置）。
func dockSlotIndex(slots []slotHit, isQuick bool, idx int) int {
	for i, sl := range slots {
		if sl.isQuick == isQuick && sl.index == idx {
			return i
		}
	}
	return -1
}

// quickInsertIndex 根据外部拖放落点 (x, y)，计算应插入到快捷启动区的精确位置（兼容待办区左/中/右布局）。
func quickInsertIndex(x, y int32) int {
	nq := len(quickItems)
	if nq == 0 {
		return 0
	}
	f := computeDockFrame()
	slots, _, _, _ := dockOrderedSlots()
	axis := float64(y)
	if isHorizontal() {
		axis = float64(x)
	}
	for j := 0; j < nq; j++ {
		sIdx := dockSlotIndex(slots, true, j)
		if sIdx < 0 || sIdx >= len(f.items) {
			continue
		}
		it := f.items[sIdx]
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
	pSetWindowPos.Call(panelHwnd, panelZOrder(), uintptr(nx), uintptr(ny), 0, 0, SWP_NOSIZE|SWP_NOACTIVATE)
	saveCurrentDisplayPos(nx, ny)
	saveConfig()
	if cfg.Theme != "clear" && cfg.GlassBlur > 0 {
		recapturePanelBackdrop()
	}
	renderPanel()
	if cfg.AutoHide && !panelCollapsed {
		panelLeaveSince = time.Time{}
		startAutoHideWatch()
	}
}

func panelProc(hwnd, msg, wp, lp uintptr) uintptr {
	defer recoverCrash("panelProc")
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
		// 拖动期间禁止反复强插 HWND_BOTTOM，彻底杜绝 DWM Z 序重排引起的拖动爆闪；松手 finishDrag 后统一归位。
		if !panelRaised && !panelDragging {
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
			if !cfg.AutoHide || panelCollapsed {
				stopAutoHideWatch()
				return 0
			}
			// 展开弹窗/拖动/重排/右键菜单/启动动画期间，或鼠标仍处于宽裕保活热区内，绝不收起
			if popupVisible || sideVisible || panelDragging || quickReorderIdx >= 0 || panelRaised || panelMenuOpen || launchText != "" {
				panelLeaveSince = time.Time{}
				return 0
			}
			cur := cursorPos()
			gr := panelGlassRect()
			wa := workAreaAt((gr.Left+gr.Right)/2, (gr.Top+gr.Bottom)/2)
			keep := panelKeepAliveRect(gr, wa, isHorizontal())
			if inRect(keep, cur.X, cur.Y) {
				panelLeaveSince = time.Time{}
				return 0
			}
			if panelLeaveSince.IsZero() {
				panelLeaveSince = time.Now()
				return 0
			}
			// 鼠标真正持续离开宽裕安全区 3 秒后才从容收起，彻底告别误隐和爆闪
			if time.Since(panelLeaveSince) >= 3000*time.Millisecond {
				stopAutoHideWatch()
				panelMouseIn = false
				panelHover = slotHit{index: -1}
				stopPanelAnim()
				for i := range panelScales {
					panelScales[i] = 1.0
				}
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
				slots, _, _, _ := dockOrderedSlots()
				if sIdx := dockSlotIndex(slots, true, quickReorderIdx); sIdx >= 0 && sIdx < len(f.items) {
					it := f.items[sIdx]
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
		panelLeaveSince = time.Time{}
		if panelCollapsed {
			panelCollapsed = false
			updatePanel()
			startAutoHideWatch()
			return 0
		}
		if quickReorderIdx >= 0 && quickReorderIdx < len(quickItems) {
			f := computeDockFrame()
			slots, _, _, _ := dockOrderedSlots()
			nq := len(quickItems)
			axis := float64(y) + quickDragOffset
			if isHorizontal() {
				axis = float64(x) + quickDragOffset
			}
			// 限制在当前 Dock 可视主轴范围内顺滑跟随（兼容待办区左/中/右布局）
			firstC, lastC := axis, axis
			if len(f.items) > 0 {
				if isHorizontal() {
					firstC = f.items[0].cx - float64(sc(18))
					lastC = f.items[len(f.items)-1].cx + float64(sc(18))
				} else {
					firstC = f.items[0].cy - float64(sc(18))
					lastC = f.items[len(f.items)-1].cy + float64(sc(18))
				}
			}
			quickDragAxis = math.Max(firstC, math.Min(lastC, axis))
			// 跨过左右/上下邻居中心即实时丝滑换位（按真实槽位下标查找）
			curIdx := quickReorderIdx
			for curIdx > 0 {
				pSlot := dockSlotIndex(slots, true, curIdx-1)
				if pSlot < 0 || pSlot >= len(f.items) {
					break
				}
				nc := f.items[pSlot].cy
				if isHorizontal() {
					nc = f.items[pSlot].cx
				}
				if quickDragAxis < nc+float64(sc(6)) {
					quickItems[curIdx], quickItems[curIdx-1] = quickItems[curIdx-1], quickItems[curIdx]
					curIdx--
				} else {
					break
				}
			}
			for curIdx < nq-1 {
				nSlot := dockSlotIndex(slots, true, curIdx+1)
				if nSlot < 0 || nSlot >= len(f.items) {
					break
				}
				nc := f.items[nSlot].cy
				if isHorizontal() {
					nc = f.items[nSlot].cx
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
				if nx != panelPosX || ny != panelPosY {
					panelPosX, panelPosY = nx, ny
					moveLayeredWindow(hwnd, nx, ny)
				}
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
		newHover := panelHitSlot(x, y)
		hoverChanged := newHover != panelHover
		panelHover = newHover
		wasAnim := panelAnimOn
		startPanelAnim()
		if hoverChanged && !wasAnim {
			renderPanel()
		}
		return 0
	case WM_MOUSELEAVE:
		panelTracking = false
		if quickReorderIdx >= 0 {
			return 0
		}
		panelMouseIn = false
		panelHover = slotHit{index: -1}
		startPanelAnim() // 平滑回落至 1.0 后自动停掉定时器
		if cfg.AutoHide && !panelCollapsed {
			startAutoHideWatch()
		}
		return 0
	case WM_LBUTTONDOWN:
		if panelCollapsed {
			panelCollapsed = false
			panelLeaveSince = time.Time{}
			updatePanel()
			startAutoHideWatch()
			return 0
		}
		x, y := lparamXY(lp)
		hit := panelHitSlot(x, y)
		panelDown = true
		panelPressed = hit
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
		if hit.index >= 0 {
			renderPanel() // 按下瞬间立刻给出微缩触感反馈
		}
		return 0
	case WM_LBUTTONUP:
		pKillTimer.Call(hwnd, timerQuickHold)
		if panelDown {
			wasDrag := panelDragging
			wasReorder := quickReorderIdx >= 0 || quickReordered
			panelDown = false
			panelPressed = slotHit{index: -1}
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
					if h.isQuick && h.index < len(quickItems) {
						qi := quickItems[h.index]
						if panelRaised {
							lowerPanel()
						}
						// 立即启动 MacBook 弹跳 +「正在启动…」提示气泡，同时异步启动软件不卡界面！
						slots, _, _, _ := dockOrderedSlots()
						triggerLaunchFeedback(dockSlotIndex(slots, true, h.index), "正在启动 "+qi.Name+"…")
						shellOpen(qi.Path, "")
					} else if !h.isQuick && h.index < len(visible) {
						renderPanel()
						togglePopup(h.index)
					}
				} else {
					renderPanel()
				}
			}
		}
		return 0
	case WM_CAPTURECHANGED:
		pKillTimer.Call(hwnd, timerQuickHold)
		if panelDown {
			panelDown = false
			panelPressed = slotHit{index: -1}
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
		stopAutoHideWatch()
		stopPanelAnim()
		if panelCanvas != nil {
			panelCanvas.close()
			panelCanvas = nil
		}
		panelBackdrop = nil
		panelGlassBuf = nil
		if hwnd == panelHwnd {
			panelHwnd = 0
		}
	}
	return defProc(hwnd, msg, wp, lp)
}

func panelMenu(hit slotHit) {
	items := []menuItem{}
	var targetStack *Stack
	var targetQuick string
	if hit.index >= 0 && hit.isQuick && hit.index < len(quickItems) {
		it := quickItems[hit.index]
		targetQuick = it.Path
		prevLabel, nextLabel := "向前移动", "向后移动"
		if isHorizontal() {
			prevLabel, nextLabel = "向左移动", "向右移动"
		}
		td := getTodo(it.Path)
		doneText := "标记待办已完成 ✓"
		if td != nil && td.Done {
			doneText = "恢复待办提醒（继续弹跳）"
		}
		items = append(items,
			menuItem{ID: 31, Text: "打开「" + it.Name + "」"},
			menuItem{},
			menuItem{ID: 51, Text: "待办提醒：优先级 1（最急，红标 1）", Checked: td != nil && !td.Done && td.Priority == 1},
			menuItem{ID: 52, Text: "待办提醒：优先级 2（重要，橙标 2）", Checked: td != nil && !td.Done && td.Priority == 2},
			menuItem{ID: 53, Text: "待办提醒：优先级 3（一般，蓝标 3）", Checked: td != nil && !td.Done && td.Priority == 3},
		)
		if td != nil && td.Priority > 0 {
			st := itemTodoStyle(td)
			items = append(items,
				menuItem{ID: 57, Text: "提醒样式：撞方块蹦金币", Checked: st == "coin"},
				menuItem{ID: 58, Text: "提醒样式：攀天藤", Checked: st == "vine"},
				menuItem{ID: 54, Text: doneText},
				menuItem{ID: 55, Text: "此项未完成越弹越高", Checked: isTodoEscalateOn(td)},
				menuItem{ID: 56, Text: "取消待办标记"},
			)
		}
		items = append(items,
			menuItem{},
			menuItem{ID: 32, Text: prevLabel, Disabled: hit.index == 0},
			menuItem{ID: 33, Text: nextLabel, Disabled: hit.index == len(quickItems)-1},
			menuItem{ID: 34, Text: "从快捷栏移除"},
			menuItem{},
		)
	}
	items = append(items,
		menuItem{ID: 60, Text: "屏幕截图（" + activeShotHotkeyLabel + "）"},
		menuItem{ID: 24, Text: "全局秒搜（" + activeSearchHotkeyLabel + "）"},
		menuItem{ID: 25, Text: "映射硬盘文件夹到叠放栏…（不搬文件）"},
		menuItem{ID: 1, Text: "立即整理桌面"},
		menuItem{ID: 2, Text: "打开收纳文件夹"},
	)
	if hit.index >= 0 && !hit.isQuick && hit.index < len(visible) {
		targetStack = visible[hit.index]
		if targetStack.Mapped {
			items = append(items,
				menuItem{},
				menuItem{ID: 26, Text: fmt.Sprintf("取消映射「%s」（不删除原文件）", targetStack.Name)},
			)
		} else {
			items = append(items,
				menuItem{},
				menuItem{ID: 14, Text: fmt.Sprintf("解散「%s」叠放（全部放回桌面）", targetStack.Name)},
			)
		}
	}
	curLM := labelMode()
	items = append(items,
		menuItem{},
		menuItem{ID: 15, Text: "排布：竖排（侧边叠放栏）", Checked: !isHorizontal()},
		menuItem{ID: 16, Text: "排布：横排（Dock 样式）", Checked: isHorizontal()},
		menuItem{ID: 17, Text: "自动贴边收起（鼠标滑过浮出）", Checked: cfg.AutoHide},
		menuItem{},
		menuItem{ID: 21, Text: "名称：悬停时显示（MacBook 风格）", Checked: curLM == "hover"},
		menuItem{ID: 22, Text: "名称：始终显示", Checked: curLM == "always"},
		menuItem{ID: 23, Text: "名称：不显示（极简纯图标）", Checked: curLM == "never"},
		menuItem{},
		menuItem{ID: 11, Text: "外观：苹果液态毛玻璃", Checked: cfg.Theme == "glass"},
		menuItem{ID: 12, Text: "外观：纯透明（无底框）", Checked: cfg.Theme == "clear"},
		menuItem{ID: 13, Text: "外观：深色磨砂玻璃", Checked: cfg.Theme == "frosted"},
		menuItem{},
		menuItem{ID: 40, Text: "任务栏：系统默认", Checked: taskbarMode() == "off"},
		menuItem{ID: 41, Text: "任务栏：全透明", Checked: taskbarMode() == "clear"},
		menuItem{ID: 42, Text: "任务栏：磨砂玻璃", Checked: taskbarMode() == "blur"},
		menuItem{ID: 43, Text: "任务栏：沉浸隐藏（滑底呼出）", Checked: taskbarMode() == "autohide"},
	)
	if hasWinWallCompanion() {
		items = append(items, menuItem{ID: 45, Text: "动态壁纸（WinWall 联动）…"})
	}
	items = append(items,
		menuItem{},
		menuItem{ID: 3, Text: "叠放栏回到默认位置"},
		menuItem{ID: 4, Text: "隐藏叠放栏（可在托盘重新打开）"},
		menuItem{},
		menuItem{ID: 10, Text: "收纳设置…（模糊度/透明度/类型）"},
	)
	panelMenuOpen = true
	cmd := trackMenu(mainHwnd, items)
	panelMenuOpen = false
	switch cmd {
	case 31:
		if targetQuick != "" {
			shellOpen(targetQuick, "")
		}
	case 60:
		startScreenshot()
	case 51:
		setQuickTodo(targetQuick, 1)
		updatePanel()
	case 52:
		setQuickTodo(targetQuick, 2)
		updatePanel()
	case 53:
		setQuickTodo(targetQuick, 3)
		updatePanel()
	case 54:
		toggleQuickTodoDone(targetQuick)
		updatePanel()
	case 55:
		toggleQuickTodoEscalate(targetQuick)
	case 56:
		clearQuickTodo(targetQuick)
		updatePanel()
	case 57:
		setQuickTodoStyle(targetQuick, "coin")
	case 58:
		setQuickTodoStyle(targetQuick, "vine")
	case 32:
		moveQuickLaunch(targetQuick, -1)
	case 33:
		moveQuickLaunch(targetQuick, 1)
	case 34:
		removeQuickLaunch(targetQuick)
	case 24:
		showSearch()
	case 25:
		if dir := pickFolderDialog(panelHwnd, "选择要映射到叠放栏的文件夹（不会搬动里面的文件）"); dir != "" {
			if addMappedDir(dir) {
				notify("已映射文件夹", "「"+baseName(dir)+"」已作为独立叠放加入 Dock，原文件位置不变。")
			}
		}
	case 26:
		if targetStack != nil && targetStack.Mapped {
			if popupVisible && popupStack == targetStack {
				hidePopup()
			}
			name := targetStack.Name
			removeMappedDir(targetStack.Dir)
			notify("已取消映射", "已从叠放栏移除「"+name+"」，硬盘原文件完好保留。")
		}
	case 10:
		showSettings()
	case 1:
		runCycle(true)
	case 2:
		openArchive()
	case 14:
		if targetStack != nil && !targetStack.Mapped {
			hidePopup()
			n := releaseStack(targetStack.Name)
			refreshAll()
			if settingsVisible {
				renderSettings()
			}
			notify("已解散叠放", fmt.Sprintf("「%s」中的 %d 项已全部放回桌面，并已关闭该类自动收纳。", targetStack.Name, n))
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
	case 21:
		setLabelMode("hover")
	case 22:
		setLabelMode("always")
	case 23:
		setLabelMode("never")
	case 11:
		setTheme("glass")
	case 12:
		setTheme("clear")
	case 13:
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
	case 3:
		cfg.PanelPosSet = false
		if cfg.DisplayPos != nil {
			delete(cfg.DisplayPos, displayTopologyKey())
		}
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
		// 铺满一层 Alpha=1 隐形触发热区（鼠标滑到边缘 0ms 瞬时命中），视觉上仍仅画贴边的精致细光条
		cv.fillRect(0, 0, w, h, argb(1, 0, 0, 0))
		if isHorizontal() {
			barW := float64(min(sc(156), w-sc(16)))
			barH := float64(sc(6))
			bx0 := (float64(w) - barW) * 0.5
			by0 := float64(h) - barH - float64(sc(2))
			if panelEdgeSide == 1 {
				by0 = float64(sc(2))
			}
			cr := barH * 0.5
			cv.fillRound(bx0, by0, bx0+barW, by0+barH, cr, argb(165, 245, 248, 255))
			cv.strokeRound(bx0+0.5, by0+0.5, bx0+barW-0.5, by0+barH-0.5, cr, 1.0, argb(220, 255, 255, 255))
		} else {
			barW := float64(sc(6))
			barH := float64(min(sc(136), h-sc(16)))
			by0 := (float64(h) - barH) * 0.5
			bx0 := float64(w) - barW - float64(sc(2))
			if panelEdgeSide == 1 {
				bx0 = float64(sc(2))
			}
			cr := barW * 0.5
			cv.fillRound(bx0, by0, bx0+barW, by0+barH, cr, argb(165, 245, 248, 255))
			cv.strokeRound(bx0+0.5, by0+0.5, bx0+barW-0.5, by0+barH-0.5, cr, 1.0, argb(220, 255, 255, 255))
		}
		cv.presentLayered(panelHwnd)
		return
	}

	f := computeDockFrame()
	isClear := cfg.Theme == "clear"
	isDark := cfg.Theme == "frosted"
	rad := float64(sc(22))

	// 1. 绘制动态居中伸展的苹果液态毛玻璃底座（静态/弹跳帧直接 0.05ms 复用底座像素缓存，彻底流畅不卡）
	blur := cfg.GlassBlur
	bd := panelBackdrop
	if panelDragging {
		blur = 0
		bd = nil
	}
	gk := panelGlassState{
		w: w, h: h,
		gx0: int32(math.Round(f.gx0)), gy0: int32(math.Round(f.gy0)),
		gx1: int32(math.Round(f.gx1)), gy1: int32(math.Round(f.gy1)),
		opacity: cfg.GlassOpacity, blur: blur, dark: isDark, isClear: isClear, dragging: panelDragging, backdrop: bd,
	}
	if len(panelGlassBuf) == len(cv.bits) && panelGlassKey == gk {
		copy(cv.bits, panelGlassBuf)
	} else {
		if isClear {
			if panelDragging {
				cv.fillRound(f.gx0, f.gy0, f.gx1, f.gy1, rad, argb(32, 255, 255, 255))
				cv.strokeRound(f.gx0+0.5, f.gy0+0.5, f.gx1-0.5, f.gy1-0.5, rad, 1.2, argb(150, 255, 255, 255))
			} else {
				// 纯透明模式下给底座放 Alpha=1 隐形接收层，鼠标滑过任意位置都能丝滑触发波浪放大
				cv.fillRound(f.gx0, f.gy0, f.gx1, f.gy1, rad, argb(1, 0, 0, 0))
			}
		} else {
			cv.drawLiquidGlassRect(f.gx0, f.gy0, f.gx1, f.gy1, rad, cfg.GlassOpacity, blur, isDark, bd)
		}
		if cap(panelGlassBuf) < len(cv.bits) {
			panelGlassBuf = make([]uint32, len(cv.bits))
		} else {
			panelGlassBuf = panelGlassBuf[:len(cv.bits)]
		}
		copy(panelGlassBuf, cv.bits)
		panelGlassKey = gk
	}

	// 2. 分隔线（简洁留白，不再绘制多余的待办外框与胶囊标签）
	for _, pos := range f.sepPositions {
		if isHorizontal() {
			sx := int32(math.Round(pos))
			cv.fillRect(sx, int32(f.gy0)+sc(14), sx+1, int32(f.gy1)-sc(14), argb(115, 255, 255, 255))
		} else {
			sy := int32(math.Round(pos))
			cv.fillRect(int32(f.gx0)+sc(14), sy, int32(f.gx1)-sc(14), sy+1, argb(115, 255, 255, 255))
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

	// 3. 逐项绘制（按用户自定义待办区位置 left/center/right 的统一槽位顺序渲染）
	slots, _, _, _ := dockOrderedSlots()
	lm := labelMode()
	showAlways := lm == "always"
	dragItemIdx := -1
	if quickReorderIdx >= 0 && quickReorderIdx < len(quickItems) {
		for sIdx, sl := range slots {
			if sl.isQuick && sl.index == quickReorderIdx {
				dragItemIdx = sIdx
				break
			}
		}
	}
	for _, i := range order {
		if i >= len(slots) {
			continue
		}
		sl := slots[i]
		itPos := f.items[i]
		scVal := itPos.scale
		// 按下瞬间微缩 0.91x，给出真实按键触感反馈
		isPressed := panelDown && !panelDragging && quickReorderIdx < 0 &&
			panelPressed.isQuick == sl.isQuick && panelPressed.index == sl.index
		if isPressed {
			scVal *= 0.91
		}
		cs := baseCS * scVal
		bounce := launchBounceOffset(i)
		baseBotOffset := 0.0
		baseXOffset := 0.0
		if sl.isQuick && sl.index < len(quickItems) && !panelDragging && quickReorderIdx < 0 {
			if jb := todoIconJumpOffset(quickItems[sl.index].Path, time.Now()); jb > 0 {
				if isHorizontal() {
					if jb > bounce {
						baseBotOffset = jb - bounce
						bounce = jb
					}
				} else {
					baseXOffset = vertTodoDir() * jb
				}
			}
		}

		var iconBotY, cx float64
		var labelY0, labelY1 int32
		if isHorizontal() {
			cx = itPos.cx
			if showAlways {
				// 有常驻底字时锚在文字上方基线
				iconBotY = f.gy0 + float64(sc(54)) - (scVal-1.0)*float64(sc(10)) - bounce
				labelY0 = int32(f.gy0) + sc(57)
				labelY1 = int32(f.gy0) + sc(74)
			} else {
				// 悬停/无字模式：图标在紧凑玻璃底座里垂直完美居中，放大时优雅跃出顶边
				iconBotY = f.gy0 + float64(sc(53)) - (scVal-1.0)*float64(sc(10)) - bounce
			}
		} else {
			cx = itPos.cx + baseXOffset
			if showAlways {
				iconBotY = itPos.cy + float64(sc(14)) - bounce*0.6
				labelY0 = int32(math.Round(itPos.cy)) + sc(16)
				labelY1 = labelY0 + sc(16)
			} else {
				iconBotY = itPos.cy + baseCS*0.5 - bounce*0.6
			}
		}

		if i == dragItemIdx {
			// 在落位槽绘制柔和玻璃占位提示框，清晰指示松手后会落在这里
			px0, py0 := cx-baseCS*0.52, iconBotY-baseCS*1.04
			px1, py1 := cx+baseCS*0.52, iconBotY+baseCS*0.04
			cv.fillRound(px0, py0, px1, py1, float64(sc(11)), argb(34, 255, 255, 255))
			cv.strokeRound(px0+0.5, py0+0.5, px1-0.5, py1-0.5, float64(sc(11)), 1.2, argb(135, 255, 255, 255))
			continue
		}

		// 启动中脉动发光指示点（MacBook 风格，确认已点中正在启动！）
		if i == launchIdx && isHorizontal() {
			pulse := 0.65 + 0.35*math.Sin(float64(time.Since(launchStart).Milliseconds())*0.014)
			cv.fillCircle(cx, f.gy1-float64(sc(5)), float64(sc(3)), argb(byte(250*pulse), 120, 210, 255))
		}

		if !sl.isQuick && sl.index < nv {
			st := visible[sl.index]
			// 仅当前已点开的叠放显示柔和选中态指示点（MacBook 风格小亮白圆点！）
			if sl.index == panelOpen && isHorizontal() {
				cv.fillCircle(cx, f.gy1-float64(sc(5)), float64(sc(2)), argb(235, 255, 255, 255))
			}
			drawStackIconAnchored(cv, st, cx, iconBotY, cs, scVal, thumbSz)
			if showAlways {
				half := int32(math.Round(itPos.span * 0.5))
				cxi := int32(math.Round(cx))
				cv.drawText(st.Name, cxi-half+sc(2), labelY0, cxi+half-sc(2), labelY1, fontLabel, colTextWhite, shadowA, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			}
		} else if sl.isQuick && sl.index < len(quickItems) {
			qi := &quickItems[sl.index]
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
			if isPressed {
				cv.fillRound(ix, iy, ix+cs, iy+cs, float64(sc(9))*scVal, argb(52, 0, 0, 0))
			}
			// 传入图标静止基准左上角 (baseIX, baseIY)，横排方块悬在正上方，竖排方块悬在左/右侧！
			baseIX := ix - baseXOffset
			baseIY := iy + baseBotOffset
			drawTodoBadge(cv, qi.Path, baseIX, baseIY, cs)
			if showAlways {
				half := int32(math.Round(itPos.span * 0.5))
				cxi := int32(math.Round(cx))
				cv.drawText(qi.Name, cxi-half+sc(2), labelY0, cxi+half-sc(2), labelY1, fontLabel, colTextWhite, shadowA, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			}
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
		if showAlways {
			half := int32(math.Round(float64(pItemW()) * 0.55))
			cxi := int32(math.Round(cx))
			cv.drawText(qi.Name, cxi-half, labelY0, cxi+half, labelY1, fontLabel, colTextWhite, 210, DT_CENTER|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
	}

	// 5. 启动反馈气泡（最高优先级，明确告诉用户「正在启动 XXX…」）或悬停显示模式气泡
	if launchText != "" && !panelDragging && quickReorderIdx < 0 {
		anchorX := float64(w) * 0.5
		topY := f.gy0 - float64(sc(6))
		if launchIdx >= 0 && launchIdx < len(f.items) {
			itPos := f.items[launchIdx]
			scVal := itPos.scale
			cs := baseCS * scVal
			anchorX = itPos.cx
			bounce := launchBounceOffset(launchIdx)
			if isHorizontal() {
				baseY := float64(sc(53))
				if showAlways {
					baseY = float64(sc(54))
				}
				topY = f.gy0 + baseY - (scVal-1.0)*float64(sc(10)) - bounce - cs
			} else {
				topY = itPos.cy - cs*0.5 - bounce*0.6
			}
		}
		drawDockTooltip(cv, launchText, anchorX, topY, w, h)
	} else if lm == "hover" && panelMouseIn && !panelDragging && quickReorderIdx < 0 && panelHover.index >= 0 {
		hIdx := dockSlotIndex(slots, panelHover.isQuick, panelHover.index)
		var tipName string
		extraLift := 0.0
		if panelHover.isQuick {
			if panelHover.index < len(quickItems) {
				tipName = quickItems[panelHover.index].Name
				if isHorizontal() {
					if td := getTodo(quickItems[panelHover.index].Path); td != nil && td.Priority > 0 {
						extraLift = float64(sc(42)) // 避开正上方的问号方块/攀天藤，不互相遮挡
					}
				}
			}
		} else if panelHover.index < len(visible) {
			st := visible[panelHover.index]
			tipName = st.Name
			if n := min(len(st.Items), 3); n >= 2 {
				extraLift = float64(n-1) * float64(sc(3))
			}
		}
		if tipName != "" && hIdx >= 0 && hIdx < len(f.items) {
			itPos := f.items[hIdx]
			scVal := itPos.scale
			cs := baseCS * scVal
			var topY float64
			if isHorizontal() {
				iconBotY := f.gy0 + float64(sc(53)) - (scVal-1.0)*float64(sc(10))
				topY = iconBotY - cs - extraLift*scVal
			} else {
				iconBotY := itPos.cy + baseCS*0.5
				topY = iconBotY - cs - extraLift*scVal
			}
			drawDockTooltip(cv, tipName, itPos.cx, topY, w, h)
		}
	}
	cv.presentLayered(panelHwnd)
}

// drawDockTooltip 绘制 MacBook Dock 风格悬浮毛玻璃名称胶囊气泡（复用主画布，零额外窗口与内存开销）。
func drawDockTooltip(cv *Canvas, text string, anchorX, iconTopY float64, w, h int32) {
	padX := float64(sc(11))
	tipH := float64(sc(24))
	maxW := float64(w) - float64(sc(12))
	tw := float64(textWidth(text, fontLabel)) + padX*2
	tipW := math.Max(float64(sc(42)), math.Min(tw, maxW))

	x0 := anchorX - tipW*0.5
	if x0 < float64(sc(6)) {
		x0 = float64(sc(6))
	}
	if x0+tipW > float64(w-sc(6)) {
		x0 = float64(w-sc(6)) - tipW
	}
	x1 := x0 + tipW

	y1 := iconTopY - float64(sc(8))
	y0 := y1 - tipH
	if y0 < float64(sc(4)) {
		y0 = float64(sc(4))
		y1 = y0 + tipH
	}
	if y1 > float64(h-sc(4)) {
		y1 = float64(h - sc(4))
		y0 = y1 - tipH
	}

	rad := tipH * 0.5
	cv.drawSoftShadow(x0, y0+float64(sc(2)), x1, y1+float64(sc(2)), rad, float64(sc(6)), 88)
	cv.fillRound(x0, y0, x1, y1, rad, argb(214, 24, 30, 42))
	cv.strokeRound(x0+0.5, y0+0.5, x1-0.5, y1-0.5, rad, 1.0, argb(132, 255, 255, 255))
	// 胶囊底部小指向圆点，柔和指向当前图标
	px := math.Max(x0+rad, math.Min(anchorX, x1-rad))
	if y1+float64(sc(3)) < iconTopY {
		cv.fillCircle(px, y1+float64(sc(2)), float64(sc(2)), argb(190, 240, 246, 255))
	}
	cv.drawText(text, int32(math.Round(x0))+sc(6), int32(math.Round(y0)), int32(math.Round(x1))-sc(6), int32(math.Round(y1)),
		fontLabel, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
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

	cover := stackCoverItem(st)
	t := getThumbCached(&cover, thumbSz)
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
	if st.Mapped {
		// 外部映射目录左下角精致天蓝小圆点标记，一眼区分托管收纳与硬盘映射目录
		cv.fillCircle(x0+float64(sc(6))*scaleFactor, y0+cs-float64(sc(6))*scaleFactor, float64(sc(3))*scaleFactor, argb(235, 64, 178, 255))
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
