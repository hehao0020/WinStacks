package main

// 展开面板：苹果可调毛玻璃 + 内部浏览子文件夹(返回上一级) + 苹果风 60fps 图标悬停放大 +
// 惯性平滑滚动 + 直接打字拼音首字母秒搜 + 一键排序切换。

import (
	"fmt"
	"math"
	"os"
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
	popupHwnd          uintptr
	popupSurf          GlassSurface
	popupBackdrop      *BackdropSample // 打开前抓一帧 1/4 降采样背景，关面板即释放(0 后台内存)
	popupStack         *Stack
	popupCurDir        string      // 当前浏览目录
	popupDirStack      []string    // 上一级目录栈
	popupActiveDir     string      // 当前正在右侧分栏展示的文件夹路径
	popupTransitioning bool        // 内部隐藏抓背景/切换叠放/弹出分栏期间阻止 WM_ACTIVATE 误触发 hidePopup
	popupMenuOpen      bool        // 右键菜单弹出期间防止误触发失焦关闭
	popupRawItems      []StackItem // 当前浏览目录内的原始项
	popupItems         []*StackItem
	popupQuery         string
	popupVisible       bool
	popupCaretOn       bool
	popupScroll        float64
	popupTarget        float64
	popupAnimOn        bool
	popupHover         = -1 // >=0 网格项; -2 打开文件夹; -3 排序; -4 清除搜索; -5 搜索框; -6 返回上一级
	popupSelected      = -1
	popupTracking      bool
	popupDown          = -1
	popupDownX         int32
	popupDownY         int32
	popupLinkRect      RECT
	popupSortRect      RECT
	popupSearchRect    RECT
	popupClearRect     RECT
	popupBackRect      RECT
	lastPopupClose     time.Time
	lastPopupClosed    *Stack
)

type popupGeom struct {
	cols, rows, visRows             int32
	cellW, cellH, header, pad, w, h int32
}

func isDirPath(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func popupTitleText() string {
	if len(popupDirStack) > 0 && popupCurDir != "" {
		return filepath.Base(popupCurDir)
	}
	if popupStack != nil {
		return popupStack.Name
	}
	return ""
}

func geometry() popupGeom {
	total := int32(len(popupRawItems))
	if popupStack != nil && len(popupDirStack) == 0 {
		total = int32(len(popupStack.Items))
	}
	shown := int32(len(popupItems))
	g := popupGeom{cellW: sc(108), cellH: sc(122), header: sc(54), pad: sc(16)}
	switch {
	case total > 16:
		g.cols = 5
	default:
		g.cols = 4
	}
	g.rows = max((shown+g.cols-1)/g.cols, 1)
	maxVis := max(min((max(total, 1)+g.cols-1)/g.cols, 4), 1)
	if len(popupDirStack) > 0 {
		// 钻进子文件夹时保持稳重舒展的视口高度，不剧烈跳变
		maxVis = max(min(g.rows, 4), 2)
	}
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
	list := make([]*StackItem, 0, len(popupRawItems))
	for i := range popupRawItems {
		it := &popupRawItems[i]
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
	createSide()
}

func applyPopupTheme() {
	if popupHwnd == 0 {
		return
	}
	applyBackdrop(popupHwnd, accentDisabled, 0, false)
	if popupVisible {
		renderPopup()
	}
	applySideTheme()
}

func calcPopupPos() (int32, int32, popupGeom) {
	g := geometry()
	pr := windowRect(panelHwnd)
	gr := panelGlassRect()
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
		if (gr.Top+gr.Bottom)/2 > (wa.Top+wa.Bottom)/2 {
			y = gr.Top - g.h - sc(12)
		} else {
			y = gr.Bottom + sc(12)
		}
	} else {
		slotCY := pr.Top + (sr.Top+sr.Bottom)/2
		y = slotCY - g.h/2
		if (gr.Left+gr.Right)/2 > (wa.Left+wa.Right)/2 {
			x = gr.Left - g.w - sc(12)
		} else {
			x = gr.Right + sc(12)
		}
	}
	y = max(wa.Top+sc(8), min(y, wa.Bottom-g.h-sc(8)))
	x = max(wa.Left+sc(8), min(x, wa.Right-g.w-sc(8)))
	return x, y, g
}

func positionPopup(recapture bool) {
	x, y, g := calcPopupPos()
	if recapture {
		prev := popupTransitioning
		popupTransitioning = true
		if popupVisible {
			pShowWindow.Call(popupHwnd, SW_HIDE)
		}
		popupBackdrop = captureBackdrop(x, y, g.w, g.h)
		pSetWindowPos.Call(popupHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(g.w), uintptr(g.h), SWP_NOACTIVATE)
		if popupVisible {
			pShowWindow.Call(popupHwnd, SW_SHOWNORMAL)
		}
		popupTransitioning = prev
		return
	}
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
	popupTransitioning = true
	defer func() { popupTransitioning = false }()

	hideSide()
	popupStack = st
	popupCurDir = st.Dir
	popupDirStack = nil
	popupActiveDir = ""
	popupRawItems = st.Items
	popupQuery = ""
	popupScroll, popupTarget = 0, 0
	popupHover, popupSelected, popupDown = -1, -1, -1
	rebuildPopupItems()

	// 在弹窗显示前先抓一帧纯净的背后画面（0 闪烁，~1ms；popupTransitioning 防止 SW_HIDE 重入 hidePopup 清空数据）
	x, y, g := calcPopupPos()
	if !popupVisible {
		popupBackdrop = captureBackdrop(x, y, g.w, g.h)
	} else {
		pShowWindow.Call(popupHwnd, SW_HIDE)
		popupBackdrop = captureBackdrop(x, y, g.w, g.h)
	}
	popupVisible = true
	resetPopupCaret()
	pSetWindowPos.Call(popupHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(g.w), uintptr(g.h), SWP_NOACTIVATE)
	renderPopup()
	pShowWindow.Call(popupHwnd, SW_SHOWNORMAL)
	updatePanel()
	forceForeground(popupHwnd)
	requestVisiblePopupThumbs()
}

// enterSubFolder 在展开面板原地钻入子文件夹，不跳出到系统资源管理器。
func enterSubFolder(dir string) {
	popupDirStack = append(popupDirStack, popupCurDir)
	popupCurDir = dir
	popupRawItems = listItems(dir)
	popupQuery = ""
	popupScroll, popupTarget = 0, 0
	popupHover, popupSelected, popupDown = -1, -1, -1
	stopPopupAnim()
	resetPopupCaret()
	rebuildPopupItems()
	positionPopup(true)
	renderPopup()
	forceForeground(popupHwnd)
	requestVisiblePopupThumbs()
}

// goBackFolder 返回上一级目录。
func goBackFolder() {
	if len(popupDirStack) == 0 {
		return
	}
	prev := popupDirStack[len(popupDirStack)-1]
	popupDirStack = popupDirStack[:len(popupDirStack)-1]
	popupCurDir = prev
	if len(popupDirStack) == 0 && popupStack != nil {
		popupRawItems = popupStack.Items
	} else {
		popupRawItems = listItems(prev)
	}
	popupQuery = ""
	popupScroll, popupTarget = 0, 0
	popupHover, popupSelected, popupDown = -1, -1, -1
	stopPopupAnim()
	resetPopupCaret()
	rebuildPopupItems()
	positionPopup(true)
	renderPopup()
	forceForeground(popupHwnd)
	requestVisiblePopupThumbs()
}

// openPopupItem 点击或回车打开面板内的项目：文件夹在右侧分栏展开内容（保留左侧列表不跳走），其余直接启动/打开。
func openPopupItem(path string) {
	if isDirPath(path) {
		openSideFolder(path)
		return
	}
	hidePopup()
	shellOpen(path, "")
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
		pSetTimer.Call(popupHwnd, timerPopupAnim, 16, 0)
	}
}

func hidePopup() {
	if !popupVisible {
		return
	}
	hideSide()
	stopPopupAnim()
	pKillTimer.Call(popupHwnd, timerPopupCaret)
	popupCaretOn = false
	popupVisible = false
	popupQuery = ""
	popupDirStack = nil
	popupCurDir = ""
	popupRawItems = nil
	popupItems = nil
	popupBackdrop = nil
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
	if len(popupDirStack) == 0 {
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
		popupRawItems = popupStack.Items
	} else {
		if !exists(popupCurDir) {
			goBackFolder()
			return
		}
		popupRawItems = listItems(popupCurDir)
	}
	rebuildPopupItems()
	ms := maxScroll()
	if popupTarget > ms {
		popupTarget = ms
	}
	if popupScroll > ms {
		popupScroll = ms
	}
	positionPopup(false)
	renderPopup()
	requestVisiblePopupThumbs()
	sideRefresh()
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
	if len(popupDirStack) > 0 && inRect(popupBackRect, x, y) {
		return -6
	}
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

func stepPopupAnim() bool {
	// 仅做滚轮惯性平滑滚动；展开面板内图标稳稳不动不缩放
	diff := popupTarget - popupScroll
	if math.Abs(diff) < 0.7 {
		popupScroll = popupTarget
		return false
	}
	popupScroll += diff * 0.30
	return true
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
			// 内部切换叠放/抓背景/打开右侧栏/右键菜单期间不关闭；点击桌面或其他应用时双栏一起关闭
			if !popupTransitioning && !popupMenuOpen && (!sideVisible || lp != sideHwnd) {
				hidePopup()
			}
		}
	case WM_TIMER:
		if wp == timerPopupAnim {
			if !stepPopupAnim() {
				stopPopupAnim()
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
			} else if sideVisible {
				hideSide()
				renderPopup()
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
			} else if len(popupDirStack) > 0 {
				// 搜索框为空时按 Backspace 直接返回上一级文件夹
				goBackFolder()
			}
		case VK_RETURN:
			idx := popupSelected
			if idx < 0 && len(popupItems) > 0 {
				idx = 0
			}
			if idx >= 0 && idx < len(popupItems) {
				openPopupItem(popupItems[idx].Path)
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
		h := popupHit(x, y)
		if h >= 0 {
			popupDown, popupDownX, popupDownY = h, x, y
			pSetCapture.Call(hwnd)
		} else if h == -5 {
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
				openPopupItem(popupItems[d].Path)
			}
		} else if h == -6 {
			goBackFolder()
		} else if h == -2 {
			dir := popupCurDir
			if dir == "" && popupStack != nil {
				dir = popupStack.Dir
			}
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
		popupBackdrop = nil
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
	isDir := isDirPath(path)
	openText := "打开"
	if isDir {
		openText = "在右侧分栏展示内容"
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
		menuItem{ID: 3, Text: "放回桌面（保持不收纳）"},
		menuItem{ID: 4, Text: "删除（移到回收站）"},
	)
	popupMenuOpen = true
	cmd := trackMenu(popupHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		openPopupItem(path)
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
	isDark := cfg.Theme == "frosted"
	cv := popupSurf.prepare(w, h, float64(sc(26)), min(cfg.GlassOpacity+8, 100), cfg.GlassBlur, isDark, false, popupBackdrop)
	if cv == nil {
		return
	}

	// ---------- 标题栏：[‹ 返回] + 标题 + 计数 + 搜索框(带光标) + 排序 + 打开文件夹 ----------
	tx := g.pad + sc(4)
	popupBackRect = RECT{}
	if len(popupDirStack) > 0 {
		backLabel := "‹ 返回"
		bw := textWidth(backLabel, fontSmall) + sc(16)
		popupBackRect = RECT{tx, g.header/2 - sc(12), tx + bw, g.header/2 + sc(12)}
		bbg := argb(34, 255, 255, 255)
		if popupHover == -6 {
			bbg = argb(62, 255, 255, 255)
		}
		cv.fillRound(float64(popupBackRect.Left), float64(popupBackRect.Top), float64(popupBackRect.Right), float64(popupBackRect.Bottom), float64(sc(8)), bbg)
		cv.strokeRound(float64(popupBackRect.Left)+0.5, float64(popupBackRect.Top)+0.5, float64(popupBackRect.Right)-0.5, float64(popupBackRect.Bottom)-0.5, float64(sc(8)), 1.0, colGlassHair)
		cv.drawText(backLabel, popupBackRect.Left, popupBackRect.Top, popupBackRect.Right, popupBackRect.Bottom, fontSmall, colTextWhite, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		tx = popupBackRect.Right + sc(8)
	}

	title := popupTitleText()
	maxTW := sc(120)
	tw := min(textWidth(title, fontTitle), maxTW)
	cv.drawText(title, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

	countStr := fmt.Sprintf("%d 项", len(popupRawItems))
	if popupQuery != "" {
		countStr = fmt.Sprintf("%d / %d", len(popupItems), len(popupRawItems))
	}
	cw := textWidth(countStr, fontSmall)
	cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(12)+cw, g.header, fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	link := "打开文件夹 ›"
	lw := textWidth(link, fontName)
	popupLinkRect = RECT{w - g.pad - lw - sc(12), g.header/2 - sc(13), w - g.pad + sc(2), g.header/2 + sc(13)}
	if popupHover == -2 {
		cv.fillRound(float64(popupLinkRect.Left), float64(popupLinkRect.Top), float64(popupLinkRect.Right), float64(popupLinkRect.Bottom), float64(sc(7)), colGlassHover)
	}
	cv.drawText(link, popupLinkRect.Left, popupLinkRect.Top, popupLinkRect.Right, popupLinkRect.Bottom, fontName, colTextWhite, 135, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	sortLabel := "按时间 ↕"
	if cfg.SortMode == "name" {
		sortLabel = "按名称 ↕"
	}
	sw := textWidth(sortLabel, fontSmall) + sc(16)
	popupSortRect = RECT{popupLinkRect.Left - sw - sc(6), g.header/2 - sc(12), popupLinkRect.Left - sc(6), g.header/2 + sc(12)}
	sortBg := argb(26, 255, 255, 255)
	if popupHover == -3 {
		sortBg = colGlassHover
	}
	cv.fillRound(float64(popupSortRect.Left), float64(popupSortRect.Top), float64(popupSortRect.Right), float64(popupSortRect.Bottom), float64(sc(7)), sortBg)
	cv.strokeRound(float64(popupSortRect.Left)+0.5, float64(popupSortRect.Top)+0.5, float64(popupSortRect.Right)-0.5, float64(popupSortRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
	cv.drawText(sortLabel, popupSortRect.Left, popupSortRect.Top, popupSortRect.Right, popupSortRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	// 搜索框
	sbLeft := tx + tw + sc(16) + cw
	sbRight := popupSortRect.Left - sc(8)
	popupSearchRect = RECT{}
	popupClearRect = RECT{}
	if sbRight-sbLeft >= sc(90) {
		sbTop, sbBot := g.header/2-sc(13), g.header/2+sc(13)
		popupSearchRect = RECT{sbLeft, sbTop, sbRight, sbBot}
		boxBg := argb(36, 255, 255, 255)
		boxBorder := argb(86, 255, 255, 255)
		if popupQuery != "" || popupHover == -5 {
			boxBg = argb(54, 255, 255, 255)
			boxBorder = argb(150, 255, 255, 255)
		}
		cv.fillRound(float64(sbLeft), float64(sbTop), float64(sbRight), float64(sbBot), float64(sc(10)), boxBg)
		cv.strokeRound(float64(sbLeft)+0.5, float64(sbTop)+0.5, float64(sbRight)-0.5, float64(sbBot)-0.5, float64(sc(10)), 1.0, boxBorder)

		cv.drawSearchIcon(float64(sbLeft+sc(13)), float64((sbTop+sbBot)/2-sc(1)), float64(sc(4)), argb(225, 255, 255, 255))
		textL := sbLeft + sc(25)
		textR := sbRight - sc(8)
		if popupQuery != "" {
			popupClearRect = RECT{sbRight - sc(24), sbTop, sbRight, sbBot}
			textR = popupClearRect.Left - sc(2)
			if popupHover == -4 {
				cv.fillRound(float64(popupClearRect.Left+sc(2)), float64(sbTop+sc(2)), float64(sbRight-sc(2)), float64(sbBot-sc(2)), float64(sc(6)), colGlassHover)
			}
			cv.drawText("×", popupClearRect.Left, sbTop, sbRight, sbBot, fontLabel, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			cv.drawText(popupQuery, textL, sbTop, textR, sbBot, fontName, colTextWhite, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
			if popupCaretOn {
				cx := min(textL+textWidth(popupQuery, fontName)+sc(1), textR-sc(2))
				cv.fillRect(cx, sbTop+sc(5), cx+max(sc(1), 2), sbBot-sc(5), argb(248, 255, 255, 255))
			}
		} else {
			if popupCaretOn {
				cv.fillRect(textL, sbTop+sc(5), textL+max(sc(1), 2), sbBot-sc(5), argb(240, 255, 255, 255))
			}
			cv.drawText("输入筛选（支持拼音首字母）", textL+sc(5), sbTop, textR, sbBot, fontSmall, argb(205, 242, 246, 255), 120, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		}
	}
	cv.fillRect(g.pad, g.header-1, w-g.pad, g.header, colGlassHair)

	// ---------- 文件网格（苹果风悬停平滑放大） ----------
	cv.setClip(0, g.header, w, g.header+g.visRows*g.cellH)
	if len(popupItems) == 0 {
		msg := "此文件夹为空"
		if popupQuery != "" {
			msg = "没有找到匹配「" + popupQuery + "」的项目（按 Esc 清除）"
		}
		cv.drawText(msg, g.pad, g.header, w-g.pad, h-g.pad, fontName, colTextSub, 140, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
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
			isActive := popupActiveDir != "" && strings.EqualFold(it.Path, popupActiveDir)
			if i == popupHover || i == popupSelected || isActive {
				bg := colGlassHover
				border := colGlassBorder
				if i == popupSelected {
					bg = colGlassSel
				}
				if isActive {
					bg = argb(76, 255, 255, 255)
					border = argb(195, 255, 255, 255)
				}
				cv.fillRound(float64(x+sc(4)), float64(y+sc(4)), float64(x+g.cellW-sc(4)), float64(y+g.cellH-sc(2)), float64(sc(13)), bg)
				cv.strokeRound(float64(x+sc(4))+0.5, float64(y+sc(4))+0.5, float64(x+g.cellW-sc(4))-0.5, float64(y+g.cellH-sc(2))-0.5, float64(sc(13)), 1.2, border)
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
			cv.drawText(it.Name, x+sc(6), iy+T+sc(5), x+g.cellW-sc(6), y+g.cellH-sc(4), fontName, colTextWhite, 165,
				DT_CENTER|DT_WORDBREAK|DT_EDITCONTROL|DT_END_ELLIPSIS)
		}
	}
	cv.resetClip()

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
