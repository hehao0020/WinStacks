package main

// 右侧分栏展开面板：左侧点选文件夹时，在右侧（靠近屏幕边缘自动贴左侧）弹出匹配的苹果液态毛玻璃面板，
// 实时展示文件夹内所有内容，支持多级子目录钻入/返回、拼音首字母秒搜、排序、拖拽传出、右键菜单与零残留内存释放。

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"
)

const (
	timerSideAnim  = 41
	timerSideCaret = 42
)

var (
	sideHwnd       uintptr
	sideSurf       GlassSurface
	sideBackdrop   *BackdropSample
	sideVisible    bool
	sideRootDir    string      // 左侧当前选中的根目录（与 popupActiveDir 同步）
	sideCurDir     string      // 右侧当前展示的目录（支持在右侧继续钻入子文件夹）
	sideDirStack   []string    // 右侧内部子目录返回栈
	sideRawItems   []StackItem // 当前目录原始项
	sideItems      []*StackItem
	sideQuery      string
	sideCaretOn    bool
	sideScroll     float64
	sideTarget     float64
	sideAnimOn     bool
	sideHover      = -1 // >=0 网格项; -2 打开文件夹; -3 排序; -4 清除搜索; -5 搜索框; -6 返回; -7 关闭右侧栏
	sideSelected   = -1
	sideTracking   bool
	sideDown       = -1
	sideDownX      int32
	sideDownY      int32
	sideGeomCur    popupGeom
	sideLinkRect   RECT
	sideSortRect   RECT
	sideSearchRect RECT
	sideClearRect  RECT
	sideBackRect   RECT
	sideCloseRect  RECT
)

func createSide() {
	cls := registerClass("WinStacksSide", 0, sideProc)
	sideHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("文件夹内容"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInstance, 0)
	applySideTheme()
}

func applySideTheme() {
	if sideHwnd == 0 {
		return
	}
	applyBackdrop(sideHwnd, accentDisabled, 0, false)
	if sideVisible {
		renderSide()
	}
}

func calcSidePosAndGeom() (int32, int32, popupGeom) {
	pr := windowRect(popupHwnd)
	wa := workAreaFor(popupHwnd)
	gap := sc(12)
	cellW, cellH, header, pad := sc(108), sc(122), sc(54), sc(16)

	rightRoom := wa.Right - sc(8) - (pr.Right + gap)
	leftRoom := (pr.Left - gap) - (wa.Left + sc(8))

	w5 := pad*2 + 5*cellW + sc(8)
	w4 := pad*2 + 4*cellW + sc(8)
	w3 := pad*2 + 3*cellW + sc(8)

	// 若主面板正好停在屏幕偏中位置导致单侧空间不够 4 列，但整体屏幕放得下左右双栏，则轻柔左移主面板腾出右侧黄金视野
	leftW := pr.Right - pr.Left
	waW := wa.Right - wa.Left - sc(16)
	if rightRoom < w4 && leftRoom < w4 && leftW+gap+w4 <= waW {
		wantSide := w5
		if leftW+gap+w5 > waW {
			wantSide = w4
		}
		nx := max(wa.Left+sc(8), wa.Right-sc(8)-wantSide-gap-leftW)
		if nx != pr.Left {
			pShowWindow.Call(popupHwnd, SW_HIDE)
			popupBackdrop = captureBackdrop(nx, pr.Top, leftW, pr.Bottom-pr.Top)
			pSetWindowPos.Call(popupHwnd, HWND_TOPMOST, uintptr(nx), uintptr(pr.Top), uintptr(leftW), uintptr(pr.Bottom-pr.Top), SWP_NOACTIVATE)
			renderPopup()
			pShowWindow.Call(popupHwnd, SW_SHOWNORMAL)
			pr = windowRect(popupHwnd)
			rightRoom = wa.Right - sc(8) - (pr.Right + gap)
			leftRoom = (pr.Left - gap) - (wa.Left + sc(8))
		}
	}

	onRight := rightRoom >= w3 || rightRoom >= leftRoom
	availW := rightRoom
	if !onRight {
		availW = leftRoom
	}

	cols := int32(5)
	for cols > 3 && pad*2+cols*cellW+sc(8) > availW {
		cols--
	}
	w := pad*2 + cols*cellW + sc(8)

	// 高度尽量与左侧主面板齐平，视觉上形成舒展的双栏一体玻璃卡片
	leftH := pr.Bottom - pr.Top
	maxH := wa.Bottom - wa.Top - sc(16)
	targetH := max(leftH, header+3*cellH+pad)
	if targetH > maxH {
		targetH = maxH
	}
	visRows := max((targetH-header-pad)/cellH, 2)
	h := header + visRows*cellH + pad
	if leftH >= h && leftH <= maxH {
		h = leftH
	}

	shown := int32(len(sideItems))
	rows := max((shown+cols-1)/cols, 1)
	g := popupGeom{
		cols:    cols,
		rows:    rows,
		visRows: visRows,
		cellW:   cellW,
		cellH:   cellH,
		header:  header,
		pad:     pad,
		w:       w,
		h:       h,
	}

	var x int32
	if onRight {
		x = pr.Right + gap
		if x+w > wa.Right-sc(8) {
			x = wa.Right - w - sc(8)
		}
	} else {
		x = pr.Left - gap - w
		if x < wa.Left+sc(8) {
			x = wa.Left + sc(8)
		}
	}
	y := max(wa.Top+sc(8), min(pr.Top, wa.Bottom-h-sc(8)))
	return x, y, g
}

func rebuildSideItems() {
	q := strings.ToLower(strings.TrimSpace(sideQuery))
	list := make([]*StackItem, 0, len(sideRawItems))
	for i := range sideRawItems {
		it := &sideRawItems[i]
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
	sideItems = list
	if sideSelected >= len(sideItems) {
		sideSelected = len(sideItems) - 1
	}
}

func sideMaxScroll() float64 {
	g := sideGeomCur
	if g.cols <= 0 {
		return 0
	}
	viewH := float64(g.h - g.header - g.pad)
	contentH := float64(g.rows * g.cellH)
	if contentH <= viewH {
		return 0
	}
	return contentH - viewH
}

func requestVisibleSideThumbs() {
	if !sideVisible || len(sideItems) == 0 || sideGeomCur.cols <= 0 {
		return
	}
	g := sideGeomCur
	T := sc(62)
	startRow := max(int32(sideTarget)/g.cellH-1, 0)
	endRow := min(startRow+g.visRows+3, g.rows)
	startIdx := int(startRow * g.cols)
	endIdx := min(int(endRow*g.cols), len(sideItems))
	reqs := make([]thumbReq, 0, min(len(sideItems), 80))
	for i := startIdx; i < endIdx; i++ {
		it := sideItems[i]
		reqs = append(reqs, thumbReq{key: thumbKey(it, T), path: it.Path, size: T})
	}
	for i := 0; i < len(sideItems) && len(reqs) < 80; i++ {
		if i >= startIdx && i < endIdx {
			continue
		}
		it := sideItems[i]
		reqs = append(reqs, thumbReq{key: thumbKey(it, T), path: it.Path, size: T})
	}
	requestThumbs(reqs)
}

func resetSideCaret() {
	sideCaretOn = true
	if sideHwnd != 0 && sideVisible {
		pKillTimer.Call(sideHwnd, timerSideCaret)
		pSetTimer.Call(sideHwnd, timerSideCaret, 530, 0)
	}
}

func stopSideAnim() {
	if sideAnimOn {
		sideAnimOn = false
		pKillTimer.Call(sideHwnd, timerSideAnim)
	}
}

func startSideAnim() {
	if !sideAnimOn && sideHwnd != 0 {
		sideAnimOn = true
		pSetTimer.Call(sideHwnd, timerSideAnim, 16, 0)
	}
}

// openSideFolder 在主展开面板旁打开（或原地无闪烁切换）右侧分栏展示目标文件夹内容。
func openSideFolder(dir string) {
	if sideHwnd == 0 || !popupVisible || !isDirPath(dir) {
		return
	}
	popupActiveDir = dir
	sideRootDir = dir
	sideCurDir = dir
	sideDirStack = nil
	sideRawItems = listItems(dir)
	sideQuery = ""
	sideScroll, sideTarget = 0, 0
	sideHover, sideSelected, sideDown = -1, -1, -1
	stopSideAnim()
	rebuildSideItems()

	prevTrans := popupTransitioning
	popupTransitioning = true
	x, y, g := calcSidePosAndGeom()
	oldRect := windowRect(sideHwnd)
	movedOrResized := !sideVisible || oldRect.Left != x || oldRect.Top != y || (oldRect.Right-oldRect.Left) != g.w || (oldRect.Bottom-oldRect.Top) != g.h
	sideGeomCur = g

	if movedOrResized {
		if sideVisible {
			pShowWindow.Call(sideHwnd, SW_HIDE)
		}
		sideBackdrop = captureBackdrop(x, y, g.w, g.h)
	}
	sideVisible = true
	resetSideCaret()
	pSetWindowPos.Call(sideHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(g.w), uintptr(g.h), SWP_NOACTIVATE)
	renderSide()
	if movedOrResized {
		pShowWindow.Call(sideHwnd, SW_SHOWNOACTIVATE)
	}
	popupTransitioning = prevTrans

	renderPopup() // 更新左侧选中高亮态
	requestVisibleSideThumbs()
}

// enterSideSubFolder 在右侧分栏内部继续钻入下一级子文件夹（左侧目录列表始终保持不动）。
func enterSideSubFolder(dir string) {
	if !sideVisible || !isDirPath(dir) {
		return
	}
	sideDirStack = append(sideDirStack, sideCurDir)
	sideCurDir = dir
	sideRawItems = listItems(dir)
	sideQuery = ""
	sideScroll, sideTarget = 0, 0
	sideHover, sideSelected, sideDown = -1, -1, -1
	stopSideAnim()
	resetSideCaret()
	rebuildSideItems()
	sideGeomCur.rows = max((int32(len(sideItems))+sideGeomCur.cols-1)/sideGeomCur.cols, 1)
	renderSide()
	requestVisibleSideThumbs()
}

// goBackSideFolder 右侧分栏返回上一级目录。
func goBackSideFolder() {
	if !sideVisible || len(sideDirStack) == 0 {
		return
	}
	prev := sideDirStack[len(sideDirStack)-1]
	sideDirStack = sideDirStack[:len(sideDirStack)-1]
	sideCurDir = prev
	sideRawItems = listItems(prev)
	sideQuery = ""
	sideScroll, sideTarget = 0, 0
	sideHover, sideSelected, sideDown = -1, -1, -1
	stopSideAnim()
	resetSideCaret()
	rebuildSideItems()
	sideGeomCur.rows = max((int32(len(sideItems))+sideGeomCur.cols-1)/sideGeomCur.cols, 1)
	renderSide()
	requestVisibleSideThumbs()
}

func openSideItem(path string) {
	if isDirPath(path) {
		enterSideSubFolder(path)
		return
	}
	hidePopup()
	shellOpen(path, "")
}

func hideSide() {
	if !sideVisible {
		popupActiveDir = ""
		return
	}
	stopSideAnim()
	pKillTimer.Call(sideHwnd, timerSideCaret)
	sideCaretOn = false
	sideVisible = false
	sideRootDir = ""
	sideCurDir = ""
	sideDirStack = nil
	sideRawItems = nil
	sideItems = nil
	sideQuery = ""
	sideBackdrop = nil
	popupActiveDir = ""
	pShowWindow.Call(sideHwnd, SW_HIDE)
	sideSurf.release()
}

func sideRefresh() {
	if !sideVisible {
		return
	}
	if !exists(sideCurDir) {
		if len(sideDirStack) > 0 {
			goBackSideFolder()
			return
		}
		hideSide()
		if popupVisible {
			renderPopup()
		}
		return
	}
	sideRawItems = listItems(sideCurDir)
	rebuildSideItems()
	sideGeomCur.rows = max((int32(len(sideItems))+sideGeomCur.cols-1)/sideGeomCur.cols, 1)
	ms := sideMaxScroll()
	if sideTarget > ms {
		sideTarget = ms
	}
	if sideScroll > ms {
		sideScroll = ms
	}
	renderSide()
	requestVisibleSideThumbs()
}

func sideEnsureSelectedVisible() {
	if sideSelected < 0 || sideGeomCur.cols <= 0 {
		return
	}
	g := sideGeomCur
	row := int32(sideSelected) / g.cols
	top := float64(row * g.cellH)
	bot := top + float64(g.cellH)
	viewH := float64(g.h - g.header - g.pad)
	if top < sideTarget {
		sideTarget = top
		startSideAnim()
	} else if bot > sideTarget+viewH {
		sideTarget = bot - viewH
		startSideAnim()
	}
	requestVisibleSideThumbs()
}

func sideHit(x, y int32) int {
	if inRect(sideCloseRect, x, y) {
		return -7
	}
	if len(sideDirStack) > 0 && inRect(sideBackRect, x, y) {
		return -6
	}
	if inRect(sideLinkRect, x, y) {
		return -2
	}
	if inRect(sideSortRect, x, y) {
		return -3
	}
	if sideQuery != "" && inRect(sideClearRect, x, y) {
		return -4
	}
	if inRect(sideSearchRect, x, y) {
		return -5
	}
	g := sideGeomCur
	if g.cols <= 0 || y < g.header || x < g.pad || y >= g.h-g.pad {
		return -1
	}
	col := (x - g.pad) / g.cellW
	if col >= g.cols {
		return -1
	}
	row := (y - g.header + int32(sideScroll+0.5)) / g.cellH
	i := int(row*g.cols + col)
	if i >= 0 && i < len(sideItems) {
		return i
	}
	return -1
}

func stepSideAnim() bool {
	diff := sideTarget - sideScroll
	if math.Abs(diff) < 0.7 {
		sideScroll = sideTarget
		return false
	}
	sideScroll += diff * 0.30
	return true
}

func sideProc(hwnd, msg, wp, lp uintptr) uintptr {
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
			// 点击回到左侧主面板、内部切换或右键菜单弹出期间不关闭；点桌面或其他应用时联动关闭双栏
			if !popupTransitioning && !popupMenuOpen && (!popupVisible || lp != popupHwnd) {
				hidePopup()
			}
		}
	case WM_TIMER:
		if wp == timerSideAnim {
			if !stepSideAnim() {
				stopSideAnim()
			}
			renderSide()
			return 0
		}
		if wp == timerSideCaret {
			sideCaretOn = !sideCaretOn
			renderSide()
			return 0
		}
	case WM_CHAR:
		ch := rune(wp)
		if ch >= 32 && ch != 127 {
			if len([]rune(sideQuery)) < 24 {
				sideQuery += string(ch)
				sideScroll, sideTarget = 0, 0
				stopSideAnim()
				resetSideCaret()
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+sideGeomCur.cols-1)/sideGeomCur.cols, 1)
				if len(sideItems) > 0 {
					sideSelected = 0
				} else {
					sideSelected = -1
				}
				renderSide()
				requestVisibleSideThumbs()
			}
		}
		return 0
	case WM_KEYDOWN:
		g := sideGeomCur
		switch wp {
		case VK_ESCAPE:
			if sideQuery != "" {
				sideQuery = ""
				sideSelected = -1
				sideScroll, sideTarget = 0, 0
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+g.cols-1)/g.cols, 1)
				renderSide()
				requestVisibleSideThumbs()
			} else {
				hideSide()
				if popupVisible {
					renderPopup()
					forceForeground(popupHwnd)
				}
			}
		case VK_BACK:
			if sideQuery != "" {
				rs := []rune(sideQuery)
				sideQuery = string(rs[:len(rs)-1])
				sideScroll, sideTarget = 0, 0
				resetSideCaret()
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+g.cols-1)/g.cols, 1)
				if sideQuery == "" {
					sideSelected = -1
				} else if len(sideItems) > 0 {
					sideSelected = 0
				}
				renderSide()
				requestVisibleSideThumbs()
			} else if len(sideDirStack) > 0 {
				goBackSideFolder()
			}
		case VK_RETURN:
			idx := sideSelected
			if idx < 0 && len(sideItems) > 0 {
				idx = 0
			}
			if idx >= 0 && idx < len(sideItems) {
				openSideItem(sideItems[idx].Path)
			}
		case VK_RIGHT:
			if len(sideItems) > 0 {
				if sideSelected < 0 {
					sideSelected = 0
				} else if sideSelected+1 < len(sideItems) {
					sideSelected++
				}
				sideEnsureSelectedVisible()
				renderSide()
			}
		case VK_LEFT:
			if sideSelected > 0 {
				sideSelected--
				sideEnsureSelectedVisible()
				renderSide()
			}
		case VK_DOWN:
			if len(sideItems) > 0 && g.cols > 0 {
				if sideSelected < 0 {
					sideSelected = 0
				} else {
					sideSelected = min(sideSelected+int(g.cols), len(sideItems)-1)
				}
				sideEnsureSelectedVisible()
				renderSide()
			}
		case VK_UP:
			if sideSelected >= 0 && g.cols > 0 {
				sideSelected = max(sideSelected-int(g.cols), 0)
				sideEnsureSelectedVisible()
				renderSide()
			}
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if sideDown >= 0 && (abs32(x-sideDownX) > sc(5) || abs32(y-sideDownY) > sc(5)) {
			i := sideDown
			sideDown = -1
			pReleaseCapture.Call()
			if i < len(sideItems) {
				startDrag(sideItems[i].Path)
			}
			return 0
		}
		if !sideTracking {
			tme := TRACKMOUSEEVENT{DwFlags: TME_LEAVE, HwndTrack: hwnd}
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			sideTracking = true
		}
		if h := sideHit(x, y); h != sideHover {
			sideHover = h
			renderSide()
		}
		return 0
	case WM_MOUSELEAVE:
		sideTracking = false
		if sideHover != -1 {
			sideHover = -1
			renderSide()
		}
		return 0
	case WM_LBUTTONDOWN:
		x, y := lparamXY(lp)
		forceForeground(hwnd)
		h := sideHit(x, y)
		if h >= 0 {
			sideDown, sideDownX, sideDownY = h, x, y
			pSetCapture.Call(hwnd)
		} else if h == -5 {
			resetSideCaret()
			renderSide()
		}
		return 0
	case WM_LBUTTONUP:
		x, y := lparamXY(lp)
		h := sideHit(x, y)
		if sideDown >= 0 {
			d := sideDown
			sideDown = -1
			pReleaseCapture.Call()
			if h == d && d < len(sideItems) {
				openSideItem(sideItems[d].Path)
			}
		} else if h == -7 {
			hideSide()
			if popupVisible {
				renderPopup()
				forceForeground(popupHwnd)
			}
		} else if h == -6 {
			goBackSideFolder()
		} else if h == -2 {
			dir := sideCurDir
			hidePopup()
			shellOpen(dir, "")
		} else if h == -3 {
			if cfg.SortMode == "name" {
				cfg.SortMode = "time"
			} else {
				cfg.SortMode = "name"
			}
			saveConfig()
			sideScroll, sideTarget = 0, 0
			rebuildSideItems()
			renderSide()
			requestVisibleSideThumbs()
			if popupVisible {
				popupScroll, popupTarget = 0, 0
				rebuildPopupItems()
				renderPopup()
				requestVisiblePopupThumbs()
			}
		} else if h == -4 {
			sideQuery = ""
			sideSelected = -1
			sideScroll, sideTarget = 0, 0
			resetSideCaret()
			rebuildSideItems()
			sideGeomCur.rows = max((int32(len(sideItems))+sideGeomCur.cols-1)/sideGeomCur.cols, 1)
			renderSide()
			requestVisibleSideThumbs()
		} else if h == -5 {
			resetSideCaret()
			renderSide()
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		if h := sideHit(x, y); h >= 0 && h < len(sideItems) {
			sideItemMenu(sideItems[h].Path)
		}
		return 0
	case WM_MOUSEWHEEL:
		g := sideGeomCur
		delta := int32(int16(wp >> 16))
		sideTarget -= float64(delta) * float64(g.cellH) / 180.0
		ms := sideMaxScroll()
		if sideTarget < 0 {
			sideTarget = 0
		} else if sideTarget > ms {
			sideTarget = ms
		}
		startSideAnim()
		requestVisibleSideThumbs()
		return 0
	case WM_DESTROY:
		sideSurf.release()
		sideBackdrop = nil
	}
	return defProc(hwnd, msg, wp, lp)
}

func sideItemMenu(path string) {
	pinned := isQuickPinned(path)
	pinText := "固定到叠放栏（一键启动）"
	if pinned {
		pinText = "从叠放栏快捷区移除"
	}
	isDir := isDirPath(path)
	openText := "打开"
	if isDir {
		openText = "在右侧栏中进入文件夹"
	}
	items := []menuItem{
		{ID: 1, Text: openText},
	}
	if isDir {
		items = append(items, menuItem{ID: 6, Text: "在系统资源管理器中打开"})
	}
	items = append(items,
		menuItem{ID: 5, Text: pinText},
		menuItem{ID: 2, Text: "在资源管理器中定位"},
		menuItem{},
		menuItem{ID: 4, Text: "删除（移到回收站）"},
	)
	popupMenuOpen = true
	cmd := trackMenu(sideHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		openSideItem(path)
	case 6:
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
	case 4:
		recycle(path)
		refreshAll()
	}
}

func renderSide() {
	if sideHwnd == 0 || !sideVisible || sideCurDir == "" {
		return
	}
	g := sideGeomCur
	w, h := g.w, g.h
	if w <= 0 || h <= 0 {
		return
	}
	isDark := cfg.Theme == "frosted"
	cv := sideSurf.prepare(w, h, float64(sc(26)), min(cfg.GlassOpacity+8, 100), cfg.GlassBlur, isDark, false, sideBackdrop)
	if cv == nil {
		return
	}

	// ---------- 标题栏：[‹ 返回] + 文件夹名 + 计数 + 搜索框 + 排序 + 打开 + × ----------
	tx := g.pad + sc(4)
	sideBackRect = RECT{}
	if len(sideDirStack) > 0 {
		backLabel := "‹ 返回"
		bw := textWidth(backLabel, fontSmall) + sc(16)
		sideBackRect = RECT{tx, g.header/2 - sc(12), tx + bw, g.header/2 + sc(12)}
		bbg := argb(34, 255, 255, 255)
		if sideHover == -6 {
			bbg = argb(62, 255, 255, 255)
		}
		cv.fillRound(float64(sideBackRect.Left), float64(sideBackRect.Top), float64(sideBackRect.Right), float64(sideBackRect.Bottom), float64(sc(8)), bbg)
		cv.strokeRound(float64(sideBackRect.Left)+0.5, float64(sideBackRect.Top)+0.5, float64(sideBackRect.Right)-0.5, float64(sideBackRect.Bottom)-0.5, float64(sc(8)), 1.0, colGlassHair)
		cv.drawText(backLabel, sideBackRect.Left, sideBackRect.Top, sideBackRect.Right, sideBackRect.Bottom, fontSmall, colTextWhite, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		tx = sideBackRect.Right + sc(8)
	}

	// 右侧按钮：× 关闭 + 打开 › + 排序
	closeSz := sc(24)
	sideCloseRect = RECT{w - g.pad - closeSz + sc(2), g.header/2 - closeSz/2, w - g.pad + sc(2), g.header/2 + closeSz/2}
	cbg := argb(26, 255, 255, 255)
	if sideHover == -7 {
		cbg = argb(68, 255, 255, 255)
	}
	cv.fillRound(float64(sideCloseRect.Left), float64(sideCloseRect.Top), float64(sideCloseRect.Right), float64(sideCloseRect.Bottom), float64(sc(8)), cbg)
	cv.drawText("×", sideCloseRect.Left, sideCloseRect.Top-sc(1), sideCloseRect.Right, sideCloseRect.Bottom, fontLabel, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	link := "打开 ›"
	lw := textWidth(link, fontSmall) + sc(14)
	sideLinkRect = RECT{sideCloseRect.Left - lw - sc(6), g.header/2 - sc(12), sideCloseRect.Left - sc(6), g.header/2 + sc(12)}
	if sideHover == -2 {
		cv.fillRound(float64(sideLinkRect.Left), float64(sideLinkRect.Top), float64(sideLinkRect.Right), float64(sideLinkRect.Bottom), float64(sc(7)), colGlassHover)
	}
	cv.drawText(link, sideLinkRect.Left, sideLinkRect.Top, sideLinkRect.Right, sideLinkRect.Bottom, fontSmall, colTextWhite, 135, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	sortLabel := "按时间 ↕"
	if cfg.SortMode == "name" {
		sortLabel = "按名称 ↕"
	}
	sw := textWidth(sortLabel, fontSmall) + sc(14)
	sideSortRect = RECT{sideLinkRect.Left - sw - sc(6), g.header/2 - sc(12), sideLinkRect.Left - sc(6), g.header/2 + sc(12)}
	sortBg := argb(26, 255, 255, 255)
	if sideHover == -3 {
		sortBg = colGlassHover
	}
	cv.fillRound(float64(sideSortRect.Left), float64(sideSortRect.Top), float64(sideSortRect.Right), float64(sideSortRect.Bottom), float64(sc(7)), sortBg)
	cv.strokeRound(float64(sideSortRect.Left)+0.5, float64(sideSortRect.Top)+0.5, float64(sideSortRect.Right)-0.5, float64(sideSortRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
	cv.drawText(sortLabel, sideSortRect.Left, sideSortRect.Top, sideSortRect.Right, sideSortRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	title := filepath.Base(sideCurDir)
	maxTW := min(sc(160), max(sideSortRect.Left-tx-sc(100), sc(76)))
	tw := min(textWidth(title, fontTitle), maxTW)
	cv.drawText(title, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

	countStr := fmt.Sprintf("%d 项", len(sideRawItems))
	if sideQuery != "" {
		countStr = fmt.Sprintf("%d / %d", len(sideItems), len(sideRawItems))
	}
	cw := textWidth(countStr, fontSmall)
	cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(12)+cw, g.header, fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	// 搜索框
	sbLeft := tx + tw + sc(16) + cw
	sbRight := sideSortRect.Left - sc(8)
	sideSearchRect = RECT{}
	sideClearRect = RECT{}
	if sbRight-sbLeft >= sc(84) {
		sbTop, sbBot := g.header/2-sc(13), g.header/2+sc(13)
		sideSearchRect = RECT{sbLeft, sbTop, sbRight, sbBot}
		boxBg := argb(36, 255, 255, 255)
		boxBorder := argb(86, 255, 255, 255)
		if sideQuery != "" || sideHover == -5 {
			boxBg = argb(54, 255, 255, 255)
			boxBorder = argb(150, 255, 255, 255)
		}
		cv.fillRound(float64(sbLeft), float64(sbTop), float64(sbRight), float64(sbBot), float64(sc(10)), boxBg)
		cv.strokeRound(float64(sbLeft)+0.5, float64(sbTop)+0.5, float64(sbRight)-0.5, float64(sbBot)-0.5, float64(sc(10)), 1.0, boxBorder)
		cv.drawSearchIcon(float64(sbLeft+sc(13)), float64((sbTop+sbBot)/2-sc(1)), float64(sc(4)), argb(225, 255, 255, 255))
		textL := sbLeft + sc(25)
		textR := sbRight - sc(8)
		if sideQuery != "" {
			sideClearRect = RECT{sbRight - sc(24), sbTop, sbRight, sbBot}
			textR = sideClearRect.Left - sc(2)
			if sideHover == -4 {
				cv.fillRound(float64(sideClearRect.Left+sc(2)), float64(sbTop+sc(2)), float64(sbRight-sc(2)), float64(sbBot-sc(2)), float64(sc(6)), colGlassHover)
			}
			cv.drawText("×", sideClearRect.Left, sbTop, sbRight, sbBot, fontLabel, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			cv.drawText(sideQuery, textL, sbTop, textR, sbBot, fontName, colTextWhite, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
			if sideCaretOn {
				cx := min(textL+textWidth(sideQuery, fontName)+sc(1), textR-sc(2))
				cv.fillRect(cx, sbTop+sc(5), cx+max(sc(1), 2), sbBot-sc(5), argb(248, 255, 255, 255))
			}
		} else {
			cv.drawText("筛选当前文件夹", textL+sc(2), sbTop, textR, sbBot, fontSmall, argb(205, 242, 246, 255), 120, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		}
	}
	cv.fillRect(g.pad, g.header-1, w-g.pad, g.header, colGlassHair)

	// ---------- 内容网格（保持稳重静止无缩放，丝滑惯性滚动） ----------
	viewTop := g.header
	viewBot := h - g.pad
	cv.setClip(0, viewTop, w, viewBot)
	if len(sideItems) == 0 {
		msg := "此文件夹为空"
		if sideQuery != "" {
			msg = "没有找到匹配「" + sideQuery + "」的项目（按 Esc 清除）"
		}
		cv.drawText(msg, g.pad, viewTop, w-g.pad, viewBot, fontName, colTextSub, 140, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else {
		T := sc(62)
		scrollI := int32(sideScroll + 0.5)
		for i, it := range sideItems {
			row, col := int32(i)/g.cols, int32(i)%g.cols
			x := g.pad + col*g.cellW
			y := g.header + row*g.cellH - scrollI
			if y+g.cellH < viewTop || y > viewBot {
				continue
			}
			if i == sideHover || i == sideSelected {
				bg := colGlassHover
				if i == sideSelected {
					bg = colGlassSel
				}
				cv.fillRound(float64(x+sc(4)), float64(y+sc(4)), float64(x+g.cellW-sc(4)), float64(y+g.cellH-sc(2)), float64(sc(13)), bg)
				cv.strokeRound(float64(x+sc(4))+0.5, float64(y+sc(4))+0.5, float64(x+g.cellW-sc(4))-0.5, float64(y+g.cellH-sc(2))-0.5, float64(sc(13)), 1.0, colGlassBorder)
			}
			ix := x + (g.cellW-T)/2
			iy := y + sc(11)
			if t := getThumbCached(it, T); t != nil {
				if t.opaque {
					dx, dy, dw, dh := thumbRect(t, ix, iy, T)
					cv.drawSoftShadow(float64(dx), float64(dy+sc(2)), float64(dx+dw), float64(dy+dh+sc(2)), float64(sc(7)), float64(sc(5)), 48)
					cv.drawThumb(t, ix, iy, T, float64(sc(7)))
					cv.strokeRound(float64(dx)+0.5, float64(dy)+0.5, float64(dx+dw)-0.5, float64(dy+dh)-0.5, float64(sc(7)), 1.0, argb(125, 255, 255, 255))
				} else {
					cv.drawThumb(t, ix, iy, T, 0)
				}
			} else {
				cv.fillRound(float64(ix+sc(7)), float64(iy+sc(7)), float64(ix+T-sc(7)), float64(iy+T-sc(7)), float64(sc(10)), argb(36, 255, 255, 255))
				cv.strokeRound(float64(ix+sc(7))+0.5, float64(iy+sc(7))+0.5, float64(ix+T-sc(7))-0.5, float64(iy+T-sc(7))-0.5, float64(sc(10)), 1.0, colGlassHair)
			}
			cv.drawText(it.Name, x+sc(6), y+sc(78), x+g.cellW-sc(6), y+g.cellH-sc(4),
				fontName, colTextWhite, 155, DT_CENTER|DT_WORDBREAK|DT_EDITCONTROL|DT_END_ELLIPSIS)
		}
	}
	cv.resetClip()

	// 右侧极简圆角滚动条
	if ms := sideMaxScroll(); ms > 0 {
		trackT := float64(viewTop + sc(6))
		trackH := float64(viewBot - viewTop - sc(12))
		contentH := float64(g.rows * g.cellH)
		thumbH := math.Max(float64(sc(34)), trackH*trackH/contentH)
		thumbY := trackT + (trackH-thumbH)*(sideScroll/ms)
		bx := float64(w - sc(8))
		cv.fillRound(bx, thumbY, bx+float64(sc(4)), thumbY+thumbH, float64(sc(2)), colScrollBar)
	}
	cv.presentLayered(sideHwnd)
}
