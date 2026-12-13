package main

// 展开面板：60fps 缓存渲染 + 异步短命缩略图（零卡顿）+ 惯性平滑滚动 +
// 直接打字拼音首字母秒搜 + 一键排序切换 + 方向键/回车导航。

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unsafe"
)

const (
	timerPopupAnim  = 31
	timerPopupCaret = 32
)

var (
	popupHwnd       uintptr
	popupSurf       GlassSurface
	popupStack      *Stack
	popupItems      []*StackItem // 经过搜索过滤与排序后的展示列表
	popupQuery      string
	popupVisible    bool
	popupCaretOn    bool // 搜索框输入光标闪烁状态
	popupScroll     float64
	popupTarget     float64
	popupAnimOn     bool
	popupHover      = -1 // >=0 网格项; -2 打开文件夹; -3 排序按钮; -4 清除搜索; -5 搜索框
	popupSelected   = -1 // 键盘方向键选中项
	popupTracking   bool
	popupDown       = -1
	popupDownX      int32
	popupDownY      int32
	popupLinkRect   RECT
	popupSortRect   RECT
	popupSearchRect RECT
	popupClearRect  RECT
	lastPopupClose  time.Time
	lastPopupClosed *Stack
)

type popupGeom struct {
	cols, rows, visRows             int32
	cellW, cellH, header, pad, w, h int32
}

func geometry() popupGeom {
	// 列数按整个分类总项数固定，搜索过滤时窗口不忽大忽小跳动
	total := int32(len(popupStack.Items))
	shown := int32(len(popupItems))
	g := popupGeom{cellW: sc(108), cellH: sc(122), header: sc(54), pad: sc(16)}
	switch {
	case total > 16:
		g.cols = 5
	case total < 4:
		g.cols = max(total, 4) // 保证顶栏搜索胶囊+排序按钮有充足宽度
	default:
		g.cols = 4
	}
	g.rows = max((shown+g.cols-1)/g.cols, 1)
	maxVis := max(min((total+g.cols-1)/g.cols, 4), 1)
	g.visRows = maxVis
	g.w = g.pad*2 + g.cols*g.cellW + sc(8)
	g.h = g.header + g.visRows*g.cellH + g.pad
	return g
}

func rebuildPopupItems() {
	if popupStack == nil {
		popupItems = nil
		return
	}
	q := strings.ToLower(strings.TrimSpace(popupQuery))
	list := make([]*StackItem, 0, len(popupStack.Items))
	for i := range popupStack.Items {
		it := &popupStack.Items[i]
		if q == "" || strings.Contains(it.SearchKey, q) {
			list = append(list, it)
		}
	}
	if cfg.SortMode == "name" {
		sort.Slice(list, func(i, j int) bool {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		})
	} else {
		sort.Slice(list, func(i, j int) bool {
			return list[i].ModTime.After(list[j].ModTime)
		})
	}
	popupItems = list
	if popupSelected >= len(popupItems) {
		popupSelected = len(popupItems) - 1
	}
}

func maxScroll() float64 {
	g := geometry()
	if g.rows <= g.visRows {
		return 0
	}
	return float64((g.rows - g.visRows) * g.cellH)
}

func requestVisiblePopupThumbs() {
	if !popupVisible || len(popupItems) == 0 {
		return
	}
	g := geometry()
	T := sc(62)
	startRow := max(int32(popupTarget)/g.cellH-1, 0)
	endRow := min(startRow+g.visRows+3, g.rows)
	startIdx := int(startRow * g.cols)
	endIdx := min(int(endRow*g.cols), len(popupItems))
	// 优先加载当前视口与临近行，顺便预热剩余项（上限 80）存入本地磁盘缓存，滚轮滚动全程秒显
	reqs := make([]thumbReq, 0, min(len(popupItems), 80))
	for i := startIdx; i < endIdx; i++ {
		it := popupItems[i]
		reqs = append(reqs, thumbReq{key: thumbKey(it, T), path: it.Path, size: T})
	}
	for i := 0; i < len(popupItems) && len(reqs) < 80; i++ {
		if i >= startIdx && i < endIdx {
			continue
		}
		it := popupItems[i]
		reqs = append(reqs, thumbReq{key: thumbKey(it, T), path: it.Path, size: T})
	}
	requestThumbs(reqs)
}

func createPopup() {
	cls := registerClass("WinStacksPopup", 0, popupProc)
	popupHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("叠放"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInstance, 0)
	applyPopupTheme()
}

func applyPopupTheme() {
	if popupHwnd == 0 {
		return
	}
	// 关闭发灰虚化，采用苹果大圆角清透液态玻璃
	applyBackdrop(popupHwnd, accentDisabled, 0, false)
	if popupVisible {
		renderPopup()
	}
}

func positionPopup() {
	g := geometry()
	pr := windowRect(panelHwnd)
	idx := 0
	for i, s := range visible {
		if s == popupStack {
			idx = i
		}
	}
	sr := slotRect(idx)
	wa := workAreaFor(panelHwnd)
	var x, y int32
	if isHorizontal() {
		slotCX := pr.Left + (sr.Left+sr.Right)/2
		x = slotCX - g.w/2
		if (pr.Top+pr.Bottom)/2 > (wa.Top+wa.Bottom)/2 {
			y = pr.Top - g.h - sc(10)
		} else {
			y = pr.Bottom + sc(10)
		}
	} else {
		slotCY := pr.Top + (sr.Top+sr.Bottom)/2
		y = slotCY - g.h/2
		if (pr.Left+pr.Right)/2 > (wa.Left+wa.Right)/2 {
			x = pr.Left - g.w - sc(10)
		} else {
			x = pr.Right + sc(10)
		}
	}
	y = max(wa.Top+sc(8), min(y, wa.Bottom-g.h-sc(8)))
	x = max(wa.Left+sc(8), min(x, wa.Right-g.w-sc(8)))
	pSetWindowPos.Call(popupHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(g.w), uintptr(g.h), SWP_NOACTIVATE)
}

func togglePopup(i int) {
	st := visible[i]
	if popupVisible && popupStack == st {
		hidePopup()
		return
	}
	if !popupVisible && lastPopupClosed == st && time.Since(lastPopupClose) < 300*time.Millisecond {
		return
	}
	showPopup(st)
}

func resetPopupCaret() {
	popupCaretOn = true
	if popupHwnd != 0 && popupVisible {
		pKillTimer.Call(popupHwnd, timerPopupCaret)
		pSetTimer.Call(popupHwnd, timerPopupCaret, 530, 0)
	}
}

func showPopup(st *Stack) {
	popupStack = st
	popupQuery = ""
	popupScroll, popupTarget = 0, 0
	popupHover, popupSelected, popupDown = -1, -1, -1
	rebuildPopupItems()
	popupVisible = true
	resetPopupCaret()
	positionPopup()
	renderPopup()
	pShowWindow.Call(popupHwnd, SW_SHOWNORMAL)
	updatePanel()
	forceForeground(popupHwnd)
	requestVisiblePopupThumbs()
}

func stopPopupAnim() {
	if popupAnimOn {
		popupAnimOn = false
		pKillTimer.Call(popupHwnd, timerPopupAnim)
	}
}

func startPopupAnim() {
	if !popupAnimOn && popupHwnd != 0 {
		popupAnimOn = true
		pSetTimer.Call(popupHwnd, timerPopupAnim, 16, 0) // ~60fps 丝滑缓动
	}
}

func hidePopup() {
	if !popupVisible {
		return
	}
	stopPopupAnim()
	pKillTimer.Call(popupHwnd, timerPopupCaret)
	popupCaretOn = false
	popupVisible = false
	popupQuery = ""
	popupItems = nil
	pShowWindow.Call(popupHwnd, SW_HIDE)
	lastPopupClose, lastPopupClosed = time.Now(), popupStack
	panelOpen = -1
	popupSurf.release()
	renderPanel()
	if panelRaised {
		lowerPanel()
	} else if cfg.AutoHide && !panelTracking {
		pSetTimer.Call(panelHwnd, timerPanelHide, 350, 0)
	}
	trimThumbCache(160)
	releaseTextSurf()
	trimMemory()
}

func popupRefresh() {
	if !popupVisible {
		return
	}
	found := false
	for _, s := range visible {
		if s == popupStack {
			found = true
		}
	}
	if !found || len(popupStack.Items) == 0 {
		hidePopup()
		return
	}
	rebuildPopupItems()
	ms := maxScroll()
	if popupTarget > ms {
		popupTarget = ms
	}
	if popupScroll > ms {
		popupScroll = ms
	}
	positionPopup()
	renderPopup()
	requestVisiblePopupThumbs()
}

func ensureSelectedVisible() {
	if popupSelected < 0 {
		return
	}
	g := geometry()
	row := int32(popupSelected) / g.cols
	top := float64(row * g.cellH)
	bot := top + float64(g.cellH)
	viewH := float64(g.visRows * g.cellH)
	if top < popupTarget {
		popupTarget = top
		startPopupAnim()
	} else if bot > popupTarget+viewH {
		popupTarget = bot - viewH
		startPopupAnim()
	}
	requestVisiblePopupThumbs()
}

func inRect(r RECT, x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

func popupHit(x, y int32) int {
	if inRect(popupLinkRect, x, y) {
		return -2
	}
	if inRect(popupSortRect, x, y) {
		return -3
	}
	if popupQuery != "" && inRect(popupClearRect, x, y) {
		return -4
	}
	if inRect(popupSearchRect, x, y) {
		return -5
	}
	g := geometry()
	if y < g.header || x < g.pad || y >= g.header+g.visRows*g.cellH {
		return -1
	}
	col := (x - g.pad) / g.cellW
	if col >= g.cols {
		return -1
	}
	row := (y - g.header + int32(popupScroll+0.5)) / g.cellH
	i := int(row*g.cols + col)
	if i >= 0 && i < len(popupItems) {
		return i
	}
	return -1
}

func popupProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case WM_PAINT:
		var ps PAINTSTRUCT
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_ACTIVATE:
		if wp&0xFFFF == 0 {
			hidePopup()
		}
	case WM_TIMER:
		if wp == timerPopupAnim {
			diff := popupTarget - popupScroll
			if math.Abs(diff) < 0.8 {
				popupScroll = popupTarget
				stopPopupAnim()
			} else {
				popupScroll += diff * 0.30
			}
			renderPopup()
			return 0
		}
		if wp == timerPopupCaret {
			popupCaretOn = !popupCaretOn
			renderPopup()
			return 0
		}
	case WM_CHAR:
		ch := rune(wp)
		if ch >= 32 && ch != 127 {
			if len([]rune(popupQuery)) < 24 {
				popupQuery += string(ch)
				popupScroll, popupTarget = 0, 0
				stopPopupAnim()
				resetPopupCaret()
				rebuildPopupItems()
				if len(popupItems) > 0 {
					popupSelected = 0
				} else {
					popupSelected = -1
				}
				renderPopup()
				requestVisiblePopupThumbs()
			}
		}
		return 0
	case WM_KEYDOWN:
		g := geometry()
		switch wp {
		case VK_ESCAPE:
			if popupQuery != "" {
				popupQuery = ""
				popupSelected = -1
				popupScroll, popupTarget = 0, 0
				rebuildPopupItems()
				renderPopup()
				requestVisiblePopupThumbs()
			} else {
				hidePopup()
			}
		case VK_BACK:
			if popupQuery != "" {
				rs := []rune(popupQuery)
				popupQuery = string(rs[:len(rs)-1])
				popupScroll, popupTarget = 0, 0
				resetPopupCaret()
				rebuildPopupItems()
				if popupQuery == "" {
					popupSelected = -1
				} else if len(popupItems) > 0 {
					popupSelected = 0
				}
				renderPopup()
				requestVisiblePopupThumbs()
			}
		case VK_RETURN:
			idx := popupSelected
			if idx < 0 && len(popupItems) > 0 {
				idx = 0
			}
			if idx >= 0 && idx < len(popupItems) {
				p := popupItems[idx].Path
				hidePopup()
				shellOpen(p, "")
			}
		case VK_RIGHT:
			if len(popupItems) > 0 {
				if popupSelected < 0 {
					popupSelected = 0
				} else if popupSelected+1 < len(popupItems) {
					popupSelected++
				}
				ensureSelectedVisible()
				renderPopup()
			}
		case VK_LEFT:
			if popupSelected > 0 {
				popupSelected--
				ensureSelectedVisible()
				renderPopup()
			}
		case VK_DOWN:
			if len(popupItems) > 0 {
				if popupSelected < 0 {
					popupSelected = 0
				} else {
					popupSelected = min(popupSelected+int(g.cols), len(popupItems)-1)
				}
				ensureSelectedVisible()
				renderPopup()
			}
		case VK_UP:
			if popupSelected >= 0 {
				popupSelected = max(popupSelected-int(g.cols), 0)
				ensureSelectedVisible()
				renderPopup()
			}
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if popupDown >= 0 && (abs32(x-popupDownX) > sc(5) || abs32(y-popupDownY) > sc(5)) {
			i := popupDown
			popupDown = -1
			pReleaseCapture.Call()
			if i < len(popupItems) {
				startDrag(popupItems[i].Path)
			}
			return 0
		}
		if !popupTracking {
			tme := TRACKMOUSEEVENT{DwFlags: TME_LEAVE, HwndTrack: hwnd}
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			popupTracking = true
		}
		if h := popupHit(x, y); h != popupHover {
			popupHover = h
			renderPopup()
		}
		return 0
	case WM_MOUSELEAVE:
		popupTracking = false
		if popupHover != -1 {
			popupHover = -1
			renderPopup()
		}
		return 0
	case WM_LBUTTONDOWN:
		x, y := lparamXY(lp)
		forceForeground(hwnd)
		if h := popupHit(x, y); h >= 0 {
			popupDown, popupDownX, popupDownY = h, x, y
			pSetCapture.Call(hwnd)
		} else if popupHit(x, y) == -5 {
			resetPopupCaret()
			renderPopup()
		}
		return 0
	case WM_LBUTTONUP:
		x, y := lparamXY(lp)
		h := popupHit(x, y)
		if popupDown >= 0 {
			d := popupDown
			popupDown = -1
			pReleaseCapture.Call()
			if h == d && d < len(popupItems) {
				p := popupItems[d].Path
				hidePopup()
				shellOpen(p, "")
			}
		} else if h == -2 {
			dir := popupStack.Dir
			hidePopup()
			shellOpen(dir, "")
		} else if h == -3 {
			if cfg.SortMode == "name" {
				cfg.SortMode = "time"
			} else {
				cfg.SortMode = "name"
			}
			saveConfig()
			popupScroll, popupTarget = 0, 0
			rebuildPopupItems()
			renderPopup()
			requestVisiblePopupThumbs()
		} else if h == -4 {
			popupQuery = ""
			popupSelected = -1
			popupScroll, popupTarget = 0, 0
			resetPopupCaret()
			rebuildPopupItems()
			renderPopup()
			requestVisiblePopupThumbs()
		} else if h == -5 {
			// 点击搜索框立即聚焦并常亮光标
			resetPopupCaret()
			renderPopup()
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		if h := popupHit(x, y); h >= 0 && h < len(popupItems) {
			itemMenu(popupItems[h].Path)
		}
		return 0
	case WM_MOUSEWHEEL:
		g := geometry()
		delta := int32(int16(wp >> 16))
		popupTarget -= float64(delta) * float64(g.cellH) / 180.0
		ms := maxScroll()
		if popupTarget < 0 {
			popupTarget = 0
		} else if popupTarget > ms {
			popupTarget = ms
		}
		startPopupAnim()
		requestVisiblePopupThumbs()
		return 0
	case WM_DESTROY:
		popupSurf.release()
	}
	return defProc(hwnd, msg, wp, lp)
}

func isQuickPinned(path string) bool {
	for _, q := range cfg.QuickLaunch {
		if strings.EqualFold(q, path) {
			return true
		}
	}
	return false
}

func itemMenu(path string) {
	pinned := isQuickPinned(path)
	pinText := "固定到叠放栏（一键启动）"
	if pinned {
		pinText = "从叠放栏快捷区移除"
	}
	cmd := trackMenu(popupHwnd, []menuItem{
		{ID: 1, Text: "打开"},
		{ID: 5, Text: pinText},
		{ID: 2, Text: "在资源管理器中显示"},
		{},
		{ID: 3, Text: "放回桌面（保持不收纳）"},
		{ID: 4, Text: "删除（移到回收站）"},
	})
	switch cmd {
	case 1:
		hidePopup()
		shellOpen(path, "")
	case 5:
		if pinned {
			removeQuickLaunch(path)
		} else {
			addQuickLaunch(path)
			notify("已固定到叠放栏", "「"+displayNameFor(baseName(path))+"」已添加到常用快捷区，单击即可直达启动。")
		}
	case 2:
		hidePopup()
		shellOpen("explorer.exe", `/select,"`+path+`"`)
	case 3:
		moveBackToDesktop(path)
		refreshAll()
	case 4:
		recycle(path)
		refreshAll()
	}
}

func renderPopup() {
	if popupHwnd == 0 || popupStack == nil {
		return
	}
	g := geometry()
	w, h := g.w, g.h
	// 苹果 Liquid Glass 大圆角清透玻璃（无脏灰虚化）
	isDark := cfg.Theme == "frosted"
	cv := popupSurf.prepare(w, h, float64(sc(26)), min(cfg.GlassOpacity+8, 100), isDark, false)
	if cv == nil {
		return
	}

	// ---------- 标题栏：分类名 + 计数 + 搜索胶囊 + 排序 + 打开文件夹 ----------
	tx := g.pad + sc(4)
	tw := textWidth(popupStack.Name, fontTitle)
	cv.drawText(popupStack.Name, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 150, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	countStr := fmt.Sprintf("%d 项", len(popupStack.Items))
	if popupQuery != "" {
		countStr = fmt.Sprintf("%d / %d", len(popupItems), len(popupStack.Items))
	}
	cw := textWidth(countStr, fontSmall)
	cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(12)+cw, g.header, fontSmall, colTextSub, 130, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	// 右侧按钮：打开文件夹 + 排序切换
	link := "打开文件夹 ›"
	lw := textWidth(link, fontName)
	popupLinkRect = RECT{w - g.pad - lw - sc(12), g.header/2 - sc(13), w - g.pad + sc(2), g.header/2 + sc(13)}
	if popupHover == -2 {
		cv.fillRound(float64(popupLinkRect.Left), float64(popupLinkRect.Top), float64(popupLinkRect.Right), float64(popupLinkRect.Bottom), float64(sc(7)), colGlassHover)
	}
	cv.drawText(link, popupLinkRect.Left, popupLinkRect.Top, popupLinkRect.Right, popupLinkRect.Bottom, fontName, colTextWhite, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	sortLabel := "按时间 ↕"
	if cfg.SortMode == "name" {
		sortLabel = "按名称 ↕"
	}
	sw := textWidth(sortLabel, fontSmall) + sc(16)
	popupSortRect = RECT{popupLinkRect.Left - sw - sc(6), g.header/2 - sc(12), popupLinkRect.Left - sc(6), g.header/2 + sc(12)}
	sortBg := argb(24, 255, 255, 255)
	if popupHover == -3 {
		sortBg = colGlassHover
	}
	cv.fillRound(float64(popupSortRect.Left), float64(popupSortRect.Top), float64(popupSortRect.Right), float64(popupSortRect.Bottom), float64(sc(7)), sortBg)
	cv.strokeRound(float64(popupSortRect.Left)+0.5, float64(popupSortRect.Top)+0.5, float64(popupSortRect.Right)-0.5, float64(popupSortRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
	cv.drawText(sortLabel, popupSortRect.Left, popupSortRect.Top, popupSortRect.Right, popupSortRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	// 中间搜索胶囊（带小放大镜 + 闪烁竖线输入光标）
	sbLeft := tx + tw + sc(18) + cw
	sbRight := popupSortRect.Left - sc(10)
	popupSearchRect = RECT{}
	popupClearRect = RECT{}
	if sbRight-sbLeft >= sc(110) {
		sbTop, sbBot := g.header/2-sc(13), g.header/2+sc(13)
		popupSearchRect = RECT{sbLeft, sbTop, sbRight, sbBot}
		boxBg := argb(34, 255, 255, 255)
		boxBorder := argb(82, 255, 255, 255)
		if popupQuery != "" || popupHover == -5 {
			boxBg = argb(52, 255, 255, 255)
			boxBorder = argb(145, 255, 255, 255)
		}
		cv.fillRound(float64(sbLeft), float64(sbTop), float64(sbRight), float64(sbBot), float64(sc(10)), boxBg)
		cv.strokeRound(float64(sbLeft)+0.5, float64(sbTop)+0.5, float64(sbRight)-0.5, float64(sbBot)-0.5, float64(sc(10)), 1.0, boxBorder)

		// 左侧小放大镜
		cv.drawSearchIcon(float64(sbLeft+sc(13)), float64((sbTop+sbBot)/2-sc(1)), float64(sc(4)), argb(215, 255, 255, 255))
		textL := sbLeft + sc(25)
		textR := sbRight - sc(8)
		if popupQuery != "" {
			popupClearRect = RECT{sbRight - sc(24), sbTop, sbRight, sbBot}
			textR = popupClearRect.Left - sc(2)
			if popupHover == -4 {
				cv.fillRound(float64(popupClearRect.Left+sc(2)), float64(sbTop+sc(2)), float64(sbRight-sc(2)), float64(sbBot-sc(2)), float64(sc(6)), colGlassHover)
			}
			cv.drawText("×", popupClearRect.Left, sbTop, sbRight, sbBot, fontLabel, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			cv.drawText(popupQuery, textL, sbTop, textR, sbBot, fontName, colTextWhite, 140, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
			// 紧跟文字末尾的闪烁光标
			if popupCaretOn {
				cx := min(textL+textWidth(popupQuery, fontName)+sc(1), textR-sc(2))
				cv.fillRect(cx, sbTop+sc(5), cx+max(sc(1), 2), sbBot-sc(5), argb(245, 255, 255, 255))
			}
		} else {
			// 空输入时：光标在最左侧闪烁，后面紧跟浅色提示词
			if popupCaretOn {
				cv.fillRect(textL, sbTop+sc(5), textL+max(sc(1), 2), sbBot-sc(5), argb(235, 255, 255, 255))
			}
			cv.drawText("输入筛选（支持拼音首字母）", textL+sc(5), sbTop, textR, sbBot, fontSmall, argb(195, 242, 246, 255), 115, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		}
	}
	cv.fillRect(g.pad, g.header-1, w-g.pad, g.header, colGlassHair)

	// ---------- 文件网格 ----------
	cv.setClip(0, g.header, w, g.header+g.visRows*g.cellH)
	if len(popupItems) == 0 {
		cv.drawText("没有找到匹配「"+popupQuery+"」的项目（按 Esc 清除）", g.pad, g.header, w-g.pad, h-g.pad, fontName, colTextSub, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else {
		T := sc(62)
		scrollI := int32(popupScroll + 0.5)
		for i, it := range popupItems {
			row, col := int32(i)/g.cols, int32(i)%g.cols
			x := g.pad + col*g.cellW
			y := g.header + row*g.cellH - scrollI
			if y+g.cellH < g.header || y > h {
				continue
			}
			isHover := i == popupHover
			isSel := i == popupSelected
			lift := int32(0)
			if isHover || isSel {
				bg := colGlassHover
				if isSel {
					bg = colGlassSel
				}
				cv.fillRound(float64(x+sc(4)), float64(y+sc(4)), float64(x+g.cellW-sc(4)), float64(y+g.cellH-sc(2)), float64(sc(12)), bg)
				cv.strokeRound(float64(x+sc(4))+0.5, float64(y+sc(4))+0.5, float64(x+g.cellW-sc(4))-0.5, float64(y+g.cellH-sc(2))-0.5, float64(sc(12)), 1.0, colGlassBorder)
				lift = -sc(2)
			}
			ix := x + (g.cellW-T)/2
			iy := y + sc(11) + lift
			if t := getThumbCached(it, T); t != nil {
				if t.opaque {
					dx, dy, dw, dh := thumbRect(t, ix, iy, T)
					cv.drawSoftShadow(float64(dx), float64(dy+sc(2)), float64(dx+dw), float64(dy+dh+sc(2)), float64(sc(7)), float64(sc(5)), 48)
					cv.drawThumb(t, ix, iy, T, float64(sc(7)))
					cv.strokeRound(float64(dx)+0.5, float64(dy)+0.5, float64(dx+dw)-0.5, float64(dy+dh)-0.5, float64(sc(7)), 1.0, argb(120, 255, 255, 255))
				} else {
					cv.drawThumb(t, ix, iy, T, 0)
				}
			} else {
				// 异步加载中的轻盈磨砂玻璃占位卡（几十毫秒即平滑替换成真图标）
				cv.fillRound(float64(ix+sc(7)), float64(iy+sc(7)), float64(ix+T-sc(7)), float64(iy+T-sc(7)), float64(sc(10)), argb(36, 255, 255, 255))
				cv.strokeRound(float64(ix+sc(7))+0.5, float64(iy+sc(7))+0.5, float64(ix+T-sc(7))-0.5, float64(iy+T-sc(7))-0.5, float64(sc(10)), 1.0, colGlassHair)
			}
			cv.drawText(it.Name, x+sc(6), y+sc(11)+T+sc(5), x+g.cellW-sc(6), y+g.cellH-sc(4), fontName, colTextWhite, 155,
				DT_CENTER|DT_WORDBREAK|DT_EDITCONTROL|DT_END_ELLIPSIS)
		}
	}
	cv.resetClip()

	// 半透明圆角滚动条
	if g.rows > g.visRows {
		total, view := float64(g.rows*g.cellH), float64(g.visRows*g.cellH)
		track := view - float64(sc(20))
		th := math.Max(track*view/total, float64(sc(32)))
		ty := float64(g.header+sc(10)) + (track-th)*popupScroll/(total-view)
		cv.fillRound(float64(w-sc(9)), ty, float64(w-sc(5)), ty+th, float64(sc(2)), colScrollBar)
	}
	cv.presentLayered(popupHwnd)
}

func openArchive() {
	dir := archiveDir()
	if !exists(dir) {
		dir = filepath.Dir(dir)
	}
	shellOpen(dir, "")
}
