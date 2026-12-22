package main

// 右侧分栏展开面板：
// 1. 左侧点选文件夹时，在右侧弹出匹配的苹果液态毛玻璃面板，支持网格/列表视图、多级子目录钻入、拼音秒搜、拖拽与内联重命名；
// 2. 任意文件按空格键（未装 QuickLook 时）即刻切换到高清快速预览模式（图片原图/文本滚动阅读/大尺寸封面与元数据），关闭即释放全部内存。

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
	timerSideAnim  = 41
	timerSideCaret = 42
)

var (
	sideHwnd          uintptr
	sideSurf          GlassSurface
	sideBackdrop      *BackdropSample
	sideVisible       bool
	sideRootDir       string      // 左侧当前选中的根目录（与 popupActiveDir 同步）
	sideCurDir        string      // 右侧当前展示的目录（支持在右侧继续钻入子文件夹）
	sideDirStack      []string    // 右侧内部子目录返回栈
	sideRawItems      []StackItem // 当前目录原始项
	sideItems         []*StackItem
	sideQuery         string
	sidePreview       *previewData // 非 nil 时右侧分栏处于空格快速预览模式
	sidePreviewFrom   bool         // true 表示从右侧文件夹内进入预览（退出预览时回到文件夹列表）
	sideCaretOn       bool
	sideScroll        float64
	sideTarget        float64
	sideAnimOn        bool
	sideHover         = -1 // >=0 列表/网格项; -2 打开; -3 排序; -4 清空; -5 搜索; -6 返回; -7 关闭; -8 切换视图; -9 确认重命名; -10 取消重命名; -11 预览打开; -12 预览定位
	sideSelected      = -1
	sideTracking      bool
	sideDown          = -1
	sideDownX         int32
	sideDownY         int32
	sideMulti         map[string]bool // 右侧分栏多选路径集合（小写 key）
	sideSelectMode    bool            // 显式「多选模式」开关：单手挑着勾选文件，无需按住 Ctrl
	sideBoxActive     bool            // 正在空白处拖动框选框
	sideBoxX0         int32
	sideBoxY0         int32
	sideBoxX1         int32
	sideBoxY1         int32
	sideBoxBase       map[string]bool
	sideGeomCur       popupGeom
	sideLinkRect      RECT
	sideSortRect      RECT
	sideViewRect      RECT
	sideSelBtnRect    RECT
	sideSelAllRect    RECT
	sideSelCopyRect   RECT
	sideSelDelRect    RECT
	sideSearchRect    RECT
	sideClearRect     RECT
	sideBackRect      RECT
	sideCloseRect     RECT
	sideRenOkRect     RECT
	sideRenCancelRect RECT
	sideRenBoxRect    RECT
	sidePrevOpenRect  RECT
	sidePrevLocRect   RECT
	sideRename        renameEditor
	sideLastClickIdx  = -1
	sideLastClickTime time.Time
)

func createSide() {
	cls := registerClass("WinStacksSide", 0, sideProc)
	sideHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED|WS_EX_ACCEPTFILES,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("文件夹内容"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInstance, 0)
	pDragAcceptFiles.Call(sideHwnd, 1)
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

	// 若主面板停在屏幕偏中导致单侧不够 4 列，但屏幕总宽放得下双栏，轻柔左移主面板腾出黄金视野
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
	if g.w <= 0 || g.h <= 0 {
		return 0
	}
	viewH := float64(g.h - g.header - g.pad)
	if sidePreview != nil {
		if sidePreview.kind != previewText {
			return 0
		}
		lineH := float64(sc(20))
		contentH := float64(len(sidePreview.lines))*lineH + float64(sc(32))
		textViewH := viewH - float64(sc(34))
		if contentH <= textViewH {
			return 0
		}
		return contentH - textViewH
	}
	if g.cols <= 0 {
		return 0
	}
	var contentH float64
	if isListView() {
		contentH = float64(int32(len(sideItems)) * popupListRowH())
	} else {
		contentH = float64(g.rows * g.cellH)
	}
	if contentH <= viewH {
		return 0
	}
	return contentH - viewH
}

func requestVisibleSideThumbs() {
	if !sideVisible || sidePreview != nil || len(sideItems) == 0 || sideGeomCur.cols <= 0 {
		return
	}
	g := sideGeomCur
	T := sc(62)
	var startIdx, endIdx int
	if isListView() {
		rh := popupListRowH()
		vis := (g.h-g.header-g.pad)/rh + 4
		sr := max(int32(sideTarget)/rh-1, 0)
		startIdx = int(sr)
		endIdx = min(int(sr+vis), len(sideItems))
	} else {
		startRow := max(int32(sideTarget)/g.cellH-1, 0)
		endRow := min(startRow+g.visRows+3, g.rows)
		startIdx = int(startRow * g.cols)
		endIdx = min(int(endRow*g.cols), len(sideItems))
	}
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

func showOrUpdateSideWindow() {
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
}

// openSideFolder 在主展开面板旁打开（或原地无闪烁切换）右侧分栏展示目标文件夹内容。
func openSideFolder(dir string) {
	if sideHwnd == 0 || !popupVisible || !isDirPath(dir) {
		return
	}
	popupActiveDir = dir
	sidePreview = nil
	sidePreviewFrom = false
	sideRename.clear()
	sideMulti = nil
	sideSelectMode = false
	sideBoxActive = false
	sideBoxBase = nil
	sideRootDir = dir
	sideCurDir = dir
	sideDirStack = nil
	sideRawItems = listItems(dir)
	sideQuery = ""
	sideScroll, sideTarget = 0, 0
	sideHover, sideSelected, sideDown = -1, -1, -1
	sideLastClickIdx = -1
	stopSideAnim()
	rebuildSideItems()

	showOrUpdateSideWindow()
	renderPopup()
	requestVisibleSideThumbs()
}

// previewFileFromPopup 左侧面板按空格/右键触发快速预览：优先 QuickLook，未装则用内置液态玻璃右侧栏秒看。
func previewFileFromPopup(path string) {
	if path == "" || !exists(path) {
		return
	}
	if sideVisible && sidePreview != nil && strings.EqualFold(sidePreview.path, path) {
		closeSidePreview()
		return
	}
	if tryQuickLook(path) {
		return
	}
	openSidePreview(path, false)
}

func openSidePreview(path string, fromSideFolder bool) {
	if sideHwnd == 0 || !popupVisible {
		return
	}
	pd := buildPreviewData(path)
	if pd == nil {
		return
	}
	sidePreview = pd
	sidePreviewFrom = fromSideFolder && sideCurDir != ""
	if !fromSideFolder {
		popupActiveDir = path
	}
	sideRename.clear()
	sideMulti = nil
	sideSelectMode = false
	sideBoxActive = false
	sideBoxBase = nil
	sideScroll, sideTarget = 0, 0
	sideHover = -1
	stopSideAnim()
	showOrUpdateSideWindow()
	renderPopup()
}

func closeSidePreview() {
	if sidePreview == nil {
		return
	}
	backToFolder := sidePreviewFrom && sideCurDir != ""
	sidePreview = nil
	sidePreviewFrom = false
	sideScroll, sideTarget = 0, 0
	stopSideAnim()
	if backToFolder {
		renderSide()
		requestVisibleSideThumbs()
	} else {
		hideSide()
		if popupVisible {
			renderPopup()
			forceForeground(popupHwnd)
		}
	}
	trimMemory()
}

// enterSideSubFolder 在右侧分栏内部继续钻入下一级子文件夹（左侧目录列表始终保持不动）。
func enterSideSubFolder(dir string) {
	if !sideVisible || !isDirPath(dir) {
		return
	}
	sidePreview = nil
	sidePreviewFrom = false
	sideRename.clear()
	sideMulti = nil
	sideSelectMode = false
	sideBoxActive = false
	sideBoxBase = nil
	sideDirStack = append(sideDirStack, sideCurDir)
	sideCurDir = dir
	sideRawItems = listItems(dir)
	sideQuery = ""
	sideScroll, sideTarget = 0, 0
	sideHover, sideSelected, sideDown = -1, -1, -1
	sideLastClickIdx = -1
	stopSideAnim()
	resetSideCaret()
	rebuildSideItems()
	sideGeomCur.rows = max((int32(len(sideItems))+max(sideGeomCur.cols, 1)-1)/max(sideGeomCur.cols, 1), 1)
	renderSide()
	requestVisibleSideThumbs()
}

// goBackSideFolder 右侧分栏返回上一级目录。
func goBackSideFolder() {
	if !sideVisible {
		return
	}
	if sidePreview != nil {
		closeSidePreview()
		return
	}
	if len(sideDirStack) == 0 {
		return
	}
	prev := sideDirStack[len(sideDirStack)-1]
	sideDirStack = sideDirStack[:len(sideDirStack)-1]
	sideCurDir = prev
	sideRawItems = listItems(prev)
	sideQuery = ""
	sideRename.clear()
	sideMulti = nil
	sideSelectMode = false
	sideBoxActive = false
	sideBoxBase = nil
	sideScroll, sideTarget = 0, 0
	sideHover, sideSelected, sideDown = -1, -1, -1
	sideLastClickIdx = -1
	stopSideAnim()
	resetSideCaret()
	rebuildSideItems()
	sideGeomCur.rows = max((int32(len(sideItems))+max(sideGeomCur.cols, 1)-1)/max(sideGeomCur.cols, 1), 1)
	renderSide()
	requestVisibleSideThumbs()
}

func openSideItem(path string) {
	if isDirPath(path) {
		enterSideSubFolder(path)
		return
	}
	st := popupStack
	hidePopup()
	triggerStackLaunchFeedback(st, path)
	shellOpen(path, "")
}

func hideSide() {
	if !sideVisible {
		popupActiveDir = ""
		sidePreview = nil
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
	sidePreview = nil
	sidePreviewFrom = false
	sideRename.clear()
	sideMulti = nil
	sideSelectMode = false
	sideBoxActive = false
	sideBoxBase = nil
	sideBackdrop = nil
	popupActiveDir = ""
	pShowWindow.Call(sideHwnd, SW_HIDE)
	sideSurf.release()
}

func sideRefresh() {
	if !sideVisible {
		return
	}
	if sidePreview != nil {
		if !exists(sidePreview.path) {
			closeSidePreview()
		} else {
			renderSide()
		}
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
	sideGeomCur.rows = max((int32(len(sideItems))+max(sideGeomCur.cols, 1)-1)/max(sideGeomCur.cols, 1), 1)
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
	if sideSelected < 0 || sideGeomCur.cols <= 0 || sidePreview != nil {
		return
	}
	g := sideGeomCur
	viewH := float64(g.h - g.header - g.pad)
	var top, bot float64
	if isListView() {
		rh := popupListRowH()
		top = float64(int32(sideSelected) * rh)
		bot = top + float64(rh)
	} else {
		row := int32(sideSelected) / g.cols
		top = float64(row * g.cellH)
		bot = top + float64(g.cellH)
	}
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
	if sideRename.active() {
		if inRect(sideRenOkRect, x, y) {
			return -9
		}
		if inRect(sideRenCancelRect, x, y) {
			return -10
		}
		if inRect(sideRenBoxRect, x, y) || y < sideGeomCur.header {
			return -5
		}
	}
	if inRect(sideCloseRect, x, y) {
		return -7
	}
	if inRect(sideSelBtnRect, x, y) {
		return -13
	}
	if inRect(sideSelAllRect, x, y) {
		return -14
	}
	if inRect(sideSelCopyRect, x, y) {
		return -15
	}
	if inRect(sideSelDelRect, x, y) {
		return -16
	}
	if (len(sideDirStack) > 0 || (sidePreview != nil && sidePreviewFrom)) && inRect(sideBackRect, x, y) {
		return -6
	}
	if inRect(sideLinkRect, x, y) {
		return -2
	}
	if sidePreview != nil {
		if inRect(sidePrevOpenRect, x, y) {
			return -11
		}
		if inRect(sidePrevLocRect, x, y) {
			return -12
		}
		return -1
	}
	if inRect(sideSortRect, x, y) {
		return -3
	}
	if inRect(sideViewRect, x, y) {
		return -8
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
	if isListView() {
		if x >= g.w-g.pad {
			return -1
		}
		row := (y - g.header + int32(sideScroll+0.5)) / popupListRowH()
		i := int(row)
		if i >= 0 && i < len(sideItems) {
			return i
		}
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

func commitSideRename() {
	if !sideRename.active() {
		return
	}
	oldP := sideRename.path
	newName := sideRename.resultName()
	sideRename.clear()
	if newName != "" && newName != filepath.Base(oldP) {
		if _, err := renamePath(oldP, newName); err != nil {
			notify("重命名失败", err.Error())
		} else {
			refreshAll()
		}
	}
	renderSide()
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
	defer recoverCrash("sideProc")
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
		if sideRename.active() {
			switch ch {
			case 1: // Ctrl+A 全选
				sideRename.selectAll()
				resetSideCaret()
				renderSide()
			case 3: // Ctrl+C 复制
				if sideRename.text != "" {
					copyTextToClipboard(sideRename.text)
				}
			case 24: // Ctrl+X 剪切
				if sideRename.text != "" {
					copyTextToClipboard(sideRename.text)
					sideRename.text = ""
					sideRename.cursor = 0
					sideRename.selAll = false
					resetSideCaret()
					renderSide()
				}
			case 22: // Ctrl+V 在光标处粘贴
				sideRename.insert(readTextFromClipboard())
				resetSideCaret()
				renderSide()
			default:
				if ch >= 32 && ch != 127 {
					sideRename.insert(string(ch))
					resetSideCaret()
					renderSide()
				}
			}
			return 0
		}
		if ch == 1 && sidePreview == nil { // Ctrl+A 全选当前文件夹
			if len(sideItems) > 0 {
				sideMulti = make(map[string]bool, len(sideItems))
				for _, it := range sideItems {
					sideMulti[strings.ToLower(it.Path)] = true
				}
				renderSide()
			}
			return 0
		}
		if ch == 3 { // Ctrl+C 复制真实文件（支持直接 Ctrl+V 上传 GitHub/微信）
			if sidePreview != nil {
				copySelectionWithNotify([]string{sidePreview.path})
			} else {
				fb := sideSelected
				if fb < 0 && sideHover >= 0 && sideHover < len(sideItems) {
					fb = sideHover
				}
				copySelectionWithNotify(collectSelectedPaths(sideItems, sideMulti, fb))
			}
			return 0
		}
		if ch == 22 { // Ctrl+V 粘贴到筛选框
			clip := strings.ReplaceAll(strings.ReplaceAll(readTextFromClipboard(), "\r", ""), "\n", "")
			if clip != "" && sidePreview == nil {
				rs := append([]rune(sideQuery), []rune(clip)...)
				if len(rs) > 24 {
					rs = rs[:24]
				}
				sideQuery = string(rs)
				sideScroll, sideTarget = 0, 0
				stopSideAnim()
				resetSideCaret()
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+max(sideGeomCur.cols, 1)-1)/max(sideGeomCur.cols, 1), 1)
				if len(sideItems) > 0 {
					sideSelected = 0
				} else {
					sideSelected = -1
				}
				renderSide()
				requestVisibleSideThumbs()
			}
			return 0
		}
		if ch >= 32 && ch != 127 {
			if sidePreview != nil {
				return 0
			}
			if ch == ' ' && sideQuery == "" && (sideSelected >= 0 || (sideHover >= 0 && sideHover < len(sideItems))) {
				return 0
			}
			if len([]rune(sideQuery)) < 24 {
				sideQuery += string(ch)
				sideScroll, sideTarget = 0, 0
				stopSideAnim()
				resetSideCaret()
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+max(sideGeomCur.cols, 1)-1)/max(sideGeomCur.cols, 1), 1)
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
		if sideRename.active() {
			switch wp {
			case VK_ESCAPE:
				sideRename.clear()
				renderSide()
			case VK_RETURN:
				commitSideRename()
			case VK_BACK:
				sideRename.backspace()
				resetSideCaret()
				renderSide()
			case VK_DELETE:
				sideRename.del()
				resetSideCaret()
				renderSide()
			case VK_LEFT:
				sideRename.moveLeft()
				resetSideCaret()
				renderSide()
			case VK_RIGHT:
				sideRename.moveRight()
				resetSideCaret()
				renderSide()
			case VK_HOME:
				sideRename.moveHome()
				resetSideCaret()
				renderSide()
			case VK_END:
				sideRename.moveEnd()
				resetSideCaret()
				renderSide()
			}
			return 0
		}
		switch wp {
		case VK_F2:
			if sidePreview == nil {
				idx := sideSelected
				if idx < 0 && sideHover >= 0 && sideHover < len(sideItems) {
					idx = sideHover
				}
				if idx >= 0 && idx < len(sideItems) {
					sideRename.open(sideItems[idx].Path)
					resetSideCaret()
					renderSide()
					forceForeground(sideHwnd)
				}
			}
		case VK_SPACE:
			if sidePreview != nil {
				closeSidePreview()
				return 0
			}
			if sideQuery == "" {
				idx := sideSelected
				if idx < 0 && sideHover >= 0 && sideHover < len(sideItems) {
					idx = sideHover
				}
				if idx >= 0 && idx < len(sideItems) {
					it := sideItems[idx]
					if it.IsDir || isDirPath(it.Path) {
						enterSideSubFolder(it.Path)
					} else if !tryQuickLook(it.Path) {
						openSidePreview(it.Path, true)
					}
				}
			}
		case VK_DELETE:
			if sidePreview == nil && sideQuery == "" {
				fb := sideSelected
				if fb < 0 && sideHover >= 0 && sideHover < len(sideItems) {
					fb = sideHover
				}
				if paths := collectSelectedPaths(sideItems, sideMulti, fb); len(paths) > 0 {
					sideMulti = nil
					recycleManyWithOwner(sideHwnd, paths)
					refreshAll()
					if sideVisible {
						forceForeground(sideHwnd)
					}
				}
			}
		case VK_ESCAPE:
			if sidePreview != nil {
				closeSidePreview()
			} else if sideSelectMode || len(sideMulti) > 0 {
				sideSelectMode = false
				sideMulti = nil
				renderSide()
			} else if sideQuery != "" {
				sideQuery = ""
				sideSelected = -1
				sideScroll, sideTarget = 0, 0
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+max(g.cols, 1)-1)/max(g.cols, 1), 1)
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
			if sidePreview != nil {
				closeSidePreview()
			} else if sideQuery != "" {
				rs := []rune(sideQuery)
				sideQuery = string(rs[:len(rs)-1])
				sideScroll, sideTarget = 0, 0
				resetSideCaret()
				rebuildSideItems()
				sideGeomCur.rows = max((int32(len(sideItems))+max(g.cols, 1)-1)/max(g.cols, 1), 1)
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
			if sidePreview != nil {
				p := sidePreview.path
				hidePopup()
				shellOpen(p, "")
				return 0
			}
			idx := sideSelected
			if idx < 0 && len(sideItems) > 0 {
				idx = 0
			}
			if idx >= 0 && idx < len(sideItems) {
				openSideItem(sideItems[idx].Path)
			}
		case VK_RIGHT:
			if sidePreview == nil && len(sideItems) > 0 {
				if sideSelected < 0 {
					sideSelected = 0
				} else if sideSelected+1 < len(sideItems) {
					sideSelected++
				}
				sideEnsureSelectedVisible()
				renderSide()
			}
		case VK_LEFT:
			if sidePreview == nil && sideSelected > 0 {
				sideSelected--
				sideEnsureSelectedVisible()
				renderSide()
			}
		case VK_DOWN:
			if sidePreview == nil && len(sideItems) > 0 && g.cols > 0 {
				step := int(g.cols)
				if isListView() {
					step = 1
				}
				if sideSelected < 0 {
					sideSelected = 0
				} else {
					sideSelected = min(sideSelected+step, len(sideItems)-1)
				}
				sideEnsureSelectedVisible()
				renderSide()
			}
		case VK_UP:
			if sidePreview == nil && sideSelected >= 0 && g.cols > 0 {
				step := int(g.cols)
				if isListView() {
					step = 1
				}
				sideSelected = max(sideSelected-step, 0)
				sideEnsureSelectedVisible()
				renderSide()
			}
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if sideBoxActive && sidePreview == nil {
			g := sideGeomCur
			sideBoxX1 = max(g.pad, min(x, g.w-g.pad))
			sideBoxY1 = max(g.header, min(y, g.h-g.pad))
			sideMulti = updateMarqueeSelection(sideItems, g, sideScroll, marqueeRect(sideBoxX0, sideBoxY0, sideBoxX1, sideBoxY1), sideBoxBase)
			renderSide()
			return 0
		}
		if sidePreview == nil && sideDown >= 0 && (abs32(x-sideDownX) > sc(5) || abs32(y-sideDownY) > sc(5)) {
			i := sideDown
			sideDown = -1
			pReleaseCapture.Call()
			if i < len(sideItems) {
				k := strings.ToLower(sideItems[i].Path)
				if len(sideMulti) > 1 && sideMulti[k] {
					startDragFiles(collectSelectedPaths(sideItems, sideMulti, i))
				} else {
					startDrag(sideItems[i].Path)
				}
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
		if sidePreview == nil && h >= 0 {
			sideDown, sideDownX, sideDownY = h, x, y
			pSetCapture.Call(hwnd)
			renderSide() // 按下瞬间立刻亮起触感高亮反馈
		} else if h == -5 {
			if sideRename.active() && inRect(sideRenBoxRect, x, y) {
				sideRename.clickAt(x)
			}
			resetSideCaret()
			renderSide()
		} else if sidePreview == nil && h == -1 && y >= sideGeomCur.header {
			// 空白处按住拖出蓝色半透明框选框
			sideBoxActive = true
			sideBoxX0, sideBoxY0 = x, y
			sideBoxX1, sideBoxY1 = x, y
			if isCtrlDown() {
				sideBoxBase = cloneSelMap(sideMulti)
			} else {
				sideBoxBase = nil
				sideMulti = nil
			}
			pSetCapture.Call(hwnd)
			renderSide()
		}
		return 0
	case WM_LBUTTONUP:
		x, y := lparamXY(lp)
		h := sideHit(x, y)
		if sideBoxActive {
			sideBoxActive = false
			sideBoxBase = nil
			pReleaseCapture.Call()
			renderSide()
			return 0
		}
		if sideDown >= 0 {
			d := sideDown
			sideDown = -1
			pReleaseCapture.Call()
			if h == d && d < len(sideItems) {
				if sideSelectMode || isCtrlDown() {
					k := strings.ToLower(sideItems[d].Path)
					if sideMulti == nil {
						sideMulti = map[string]bool{}
					}
					if sideMulti[k] {
						delete(sideMulti, k)
					} else {
						sideMulti[k] = true
					}
					sideSelected = d
					sideLastClickIdx = -1
					renderSide()
				} else if isDoubleClickOpen() {
					now := time.Now()
					if sideLastClickIdx == d && now.Sub(sideLastClickTime) <= 450*time.Millisecond {
						sideLastClickIdx = -1
						sideMulti = nil
						openSideItem(sideItems[d].Path)
					} else {
						sideLastClickIdx = d
						sideLastClickTime = now
						sideMulti = nil
						sideSelected = d
						renderSide()
					}
				} else {
					sideLastClickIdx = -1
					sideMulti = nil
					openSideItem(sideItems[d].Path)
				}
			}
		} else if h == -13 {
			if sideSelectMode || len(sideMulti) > 0 {
				sideSelectMode = false
				sideMulti = nil
			} else {
				sideSelectMode = true
			}
			renderSide()
		} else if h == -14 {
			if len(sideMulti) == len(sideItems) && len(sideItems) > 0 {
				sideMulti = nil
			} else if len(sideItems) > 0 {
				sideSelectMode = true
				sideMulti = make(map[string]bool, len(sideItems))
				for _, it := range sideItems {
					sideMulti[strings.ToLower(it.Path)] = true
				}
			}
			renderSide()
		} else if h == -15 {
			paths := collectSelectedPaths(sideItems, sideMulti, -1)
			copySelectionWithNotify(paths)
			sideSelectMode = false
			sideMulti = nil
			renderSide()
		} else if h == -16 {
			if paths := collectSelectedPaths(sideItems, sideMulti, -1); len(paths) > 0 {
				sideSelectMode = false
				sideMulti = nil
				recycleManyWithOwner(sideHwnd, paths)
				refreshAll()
				if sideVisible {
					forceForeground(sideHwnd)
				}
			}
		} else if h == -9 {
			commitSideRename()
		} else if h == -10 {
			sideRename.clear()
			renderSide()
		} else if h == -11 && sidePreview != nil {
			p := sidePreview.path
			hidePopup()
			shellOpen(p, "")
		} else if h == -12 && sidePreview != nil {
			p := sidePreview.path
			hidePopup()
			shellOpen("explorer.exe", `/select,"`+p+`"`)
		} else if h == -8 {
			toggleViewMode()
		} else if h == -7 {
			hideSide()
			if popupVisible {
				renderPopup()
				forceForeground(popupHwnd)
			}
		} else if h == -6 {
			goBackSideFolder()
		} else if h == -2 {
			if sidePreview != nil {
				p := sidePreview.path
				hidePopup()
				shellOpen(p, "")
			} else {
				dir := sideCurDir
				hidePopup()
				shellOpen(dir, "")
			}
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
			sideGeomCur.rows = max((int32(len(sideItems))+max(sideGeomCur.cols, 1)-1)/max(sideGeomCur.cols, 1), 1)
			renderSide()
			requestVisibleSideThumbs()
		} else if h == -5 {
			if sideRename.active() && inRect(sideRenBoxRect, x, y) {
				sideRename.clickAt(x)
			}
			resetSideCaret()
			renderSide()
		}
		return 0
	case WM_CAPTURECHANGED:
		if sideBoxActive {
			sideBoxActive = false
			sideBoxBase = nil
			renderSide()
		}
		if sideDown >= 0 {
			sideDown = -1
			renderSide()
		}
		return 0
	case WM_DROPFILES:
		files, _ := droppedFiles(wp)
		if sidePreview == nil && sideCurDir != "" {
			if n := importDroppedFilesToDir(sideCurDir, files); n > 0 {
				refreshAll()
				notify("已移入文件夹", fmt.Sprintf("已将 %d 项移入「%s」。", n, filepath.Base(sideCurDir)))
			}
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		if sidePreview == nil {
			h := sideHit(x, y)
			if h >= 0 && h < len(sideItems) {
				p := sideItems[h].Path
				if len(sideMulti) > 1 && sideMulti[strings.ToLower(p)] {
					sideMultiMenu(collectSelectedPaths(sideItems, sideMulti, h))
				} else {
					sideItemMenu(p)
				}
			} else if h == -1 && y >= sideGeomCur.header {
				sideBlankMenu()
			}
		}
		return 0
	case WM_MOUSEWHEEL:
		g := sideGeomCur
		delta := int32(int16(wp >> 16))
		stepH := float64(g.cellH)
		if sidePreview != nil {
			stepH = float64(sc(72))
		} else if isListView() {
			stepH = float64(popupListRowH() * 3)
		}
		sideTarget -= float64(delta) * stepH / 180.0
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

func sideBlankMenu() {
	if sideCurDir == "" {
		return
	}
	items := []menuItem{
		{ID: 1, Text: "新建文件夹"},
		{ID: 2, Text: "刷新当前列表"},
		{ID: 3, Text: "全选（Ctrl+A）", Disabled: len(sideItems) == 0},
		menuItem{},
		{ID: 4, Text: "在系统资源管理器中打开"},
	}
	popupMenuOpen = true
	cmd := trackMenu(sideHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		if created, err := createNewFolderIn(sideCurDir); err == nil {
			sideRefresh()
			sideRename.open(created)
			resetSideCaret()
			renderSide()
			forceForeground(sideHwnd)
		} else {
			notify("新建文件夹失败", err.Error())
		}
	case 2:
		sideRefresh()
	case 3:
		if len(sideItems) > 0 {
			sideSelectMode = true
			sideMulti = make(map[string]bool, len(sideItems))
			for _, it := range sideItems {
				sideMulti[strings.ToLower(it.Path)] = true
			}
			renderSide()
		}
	case 4:
		dir := sideCurDir
		hidePopup()
		shellOpen(dir, "")
	}
}

func sideMultiMenu(paths []string) {
	if len(paths) == 0 {
		return
	}
	items := []menuItem{
		{ID: 1, Text: fmt.Sprintf("复制已选 %d 个文件（Ctrl+C 可直接粘贴/上传）", len(paths))},
		{ID: 2, Text: fmt.Sprintf("复制全部 %d 条路径", len(paths))},
		menuItem{},
		{ID: 4, Text: fmt.Sprintf("批量删除 %d 项（移到回收站）", len(paths))},
	}
	popupMenuOpen = true
	cmd := trackMenu(sideHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		copySelectionWithNotify(paths)
	case 2:
		if copyTextToClipboard(strings.Join(paths, "\r\n")) {
			notify("已复制路径", fmt.Sprintf("已复制 %d 条文件路径到剪贴板。", len(paths)))
		}
	case 4:
		sideMulti = nil
		recycleManyWithOwner(sideHwnd, paths)
		refreshAll()
		if sideVisible {
			forceForeground(sideHwnd)
		}
	}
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
		{ID: 13, Text: "复制文件（Ctrl+C 可直接粘贴/上传）"},
	}
	if isDir {
		items = append(items, menuItem{ID: 6, Text: "在系统资源管理器中打开"})
		if !isMappedDir(path) {
			items = append(items, menuItem{ID: 11, Text: "映射为独立叠放（不搬文件）"})
		}
	} else {
		items = append(items,
			menuItem{ID: 7, Text: "空格快速预览"},
			menuItem{ID: 8, Text: "打开方式…"},
		)
	}
	items = append(items,
		menuItem{},
		menuItem{ID: 5, Text: pinText},
		menuItem{ID: 21, Text: "设为待办提醒：优先级 1（最急，红标 1 弹跳）"},
		menuItem{ID: 22, Text: "设为待办提醒：优先级 2（重要，橙标 2 弹跳）"},
		menuItem{ID: 23, Text: "设为待办提醒：优先级 3（一般，蓝标 3 弹跳）"},
		menuItem{ID: 9, Text: "复制完整路径"},
		menuItem{ID: 10, Text: "重命名"},
		menuItem{ID: 2, Text: "在资源管理器中定位"},
		menuItem{ID: 12, Text: "属性"},
		menuItem{},
		menuItem{ID: 4, Text: "删除（移到回收站）"},
	)
	popupMenuOpen = true
	cmd := trackMenu(sideHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		openSideItem(path)
	case 13:
		copySelectionWithNotify([]string{path})
	case 6:
		hidePopup()
		shellOpen(path, "")
	case 7:
		if !tryQuickLook(path) {
			openSidePreview(path, true)
		}
	case 8:
		hidePopup()
		openWithDialog(path)
	case 9:
		if copyTextToClipboard(path) {
			notify("已复制路径", path)
		}
	case 10:
		sideRename.open(path)
		resetSideCaret()
		renderSide()
		forceForeground(sideHwnd)
	case 11:
		if addMappedDir(path) {
			notify("已映射为叠放", "「"+baseName(path)+"」已映射到 Dock，原文件位置不变。")
		}
	case 12:
		hidePopup()
		showFileProperties(path)
	case 5:
		if pinned {
			removeQuickLaunch(path)
		} else {
			addQuickLaunch(path)
			notify("已固定到叠放栏", "「"+displayNameFor(baseName(path))+"」已添加到常用快捷区，单击即可直达启动。")
		}
	case 21, 22, 23:
		prio := int(cmd - 20)
		if !pinned {
			addQuickLaunch(path)
		}
		setQuickTodo(path, prio)
		updatePanel()
		notify("已设为待办提醒", fmt.Sprintf("「%s」已固定到 Dock 并以优先级 %d 弹跳提醒。", displayNameFor(baseName(path)), prio))
	case 2:
		hidePopup()
		shellOpen("explorer.exe", `/select,"`+path+`"`)
	case 4:
		recycleWithOwner(sideHwnd, path)
		refreshAll()
		if sideVisible {
			forceForeground(sideHwnd)
		}
	}
}

func renderSide() {
	if sideHwnd == 0 || !sideVisible || (sideCurDir == "" && sidePreview == nil) {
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

	sideBackRect, sideCloseRect, sideLinkRect, sideSortRect, sideViewRect = RECT{}, RECT{}, RECT{}, RECT{}, RECT{}
	sideSelBtnRect, sideSelAllRect, sideSelCopyRect, sideSelDelRect = RECT{}, RECT{}, RECT{}, RECT{}
	sideSearchRect, sideClearRect, sideRenOkRect, sideRenCancelRect, sideRenBoxRect = RECT{}, RECT{}, RECT{}, RECT{}, RECT{}
	sidePrevOpenRect, sidePrevLocRect = RECT{}, RECT{}

	// ---------- 预览模式 ----------
	if sidePreview != nil {
		renderSidePreview(cv, g)
		cv.presentLayered(sideHwnd)
		return
	}

	// ---------- 标题栏：[内联重命名] 或 [‹ 返回] + 标题 + 计数 + 搜索 + 视图 + 排序 + 打开 + × ----------
	if sideRename.active() {
		lbl := "重命名"
		lw := textWidth(lbl, fontLabel) + sc(6)
		cv.drawText(lbl, g.pad+sc(2), 0, g.pad+lw+sc(4), g.header, fontLabel, colTextWhite, 150, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

		btnW := sc(50)
		sideRenCancelRect = RECT{w - g.pad - btnW, g.header/2 - sc(13), w - g.pad, g.header/2 + sc(13)}
		sideRenOkRect = RECT{sideRenCancelRect.Left - btnW - sc(6), g.header/2 - sc(13), sideRenCancelRect.Left - sc(6), g.header/2 + sc(13)}
		okBg := colBlueOn
		if sideHover == -9 {
			okBg = colBlueOnHover
		}
		cv.fillRound(float64(sideRenOkRect.Left), float64(sideRenOkRect.Top), float64(sideRenOkRect.Right), float64(sideRenOkRect.Bottom), float64(sc(8)), okBg)
		cv.drawText("确认", sideRenOkRect.Left, sideRenOkRect.Top, sideRenOkRect.Right, sideRenOkRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		cBg := argb(36, 255, 255, 255)
		if sideHover == -10 {
			cBg = colGlassHover
		}
		cv.fillRound(float64(sideRenCancelRect.Left), float64(sideRenCancelRect.Top), float64(sideRenCancelRect.Right), float64(sideRenCancelRect.Bottom), float64(sc(8)), cBg)
		cv.drawText("取消", sideRenCancelRect.Left, sideRenCancelRect.Top, sideRenCancelRect.Right, sideRenCancelRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		ibL := g.pad + lw + sc(8)
		ibR := sideRenOkRect.Left - sc(8)
		ibT, ibB := g.header/2-sc(13), g.header/2+sc(13)
		sideRenBoxRect = RECT{ibL, ibT, ibR, ibB}
		sideRename.draw(cv, ibL, ibT, ibR, ibB, sideCaretOn)
	} else if sideSelectMode || len(sideMulti) > 0 {
		// 右侧分栏多选操作栏：单手挑着选 + 一键全选 / 复制文件 / 删除 / 完成
		tx := g.pad + sc(4)
		title := filepath.Base(sideCurDir)
		tw := min(textWidth(title, fontTitle), sc(110))
		cv.drawText(title, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

		selCnt := len(sideMulti)
		countStr := fmt.Sprintf("已选 %d 项", selCnt)
		if selCnt == 0 {
			countStr = "多选模式：单击挑着选"
		}
		cw := textWidth(countStr, fontSmall)
		cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(14)+cw, g.header, fontSmall, colLinkAccent, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

		closeSz := sc(24)
		sideCloseRect = RECT{w - g.pad - closeSz + sc(2), g.header/2 - closeSz/2, w - g.pad + sc(2), g.header/2 + closeSz/2}
		cbg := argb(26, 255, 255, 255)
		if sideHover == -7 {
			cbg = argb(68, 255, 255, 255)
		}
		cv.fillRound(float64(sideCloseRect.Left), float64(sideCloseRect.Top), float64(sideCloseRect.Right), float64(sideCloseRect.Bottom), float64(sc(8)), cbg)
		cv.drawText("×", sideCloseRect.Left, sideCloseRect.Top-sc(1), sideCloseRect.Right, sideCloseRect.Bottom, fontLabel, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		doneW := textWidth("完成", fontSmall) + sc(16)
		sideSelBtnRect = RECT{sideCloseRect.Left - doneW - sc(6), g.header/2 - sc(12), sideCloseRect.Left - sc(6), g.header/2 + sc(12)}
		dBg := argb(42, 255, 255, 255)
		if sideHover == -13 {
			dBg = colGlassHover
		}
		cv.fillRound(float64(sideSelBtnRect.Left), float64(sideSelBtnRect.Top), float64(sideSelBtnRect.Right), float64(sideSelBtnRect.Bottom), float64(sc(7)), dBg)
		cv.strokeRound(float64(sideSelBtnRect.Left)+0.5, float64(sideSelBtnRect.Top)+0.5, float64(sideSelBtnRect.Right)-0.5, float64(sideSelBtnRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassBorder)
		cv.drawText("完成", sideSelBtnRect.Left, sideSelBtnRect.Top, sideSelBtnRect.Right, sideSelBtnRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		curRight := sideSelBtnRect.Left - sc(6)
		if selCnt > 0 {
			delW := textWidth("删除", fontSmall) + sc(14)
			sideSelDelRect = RECT{curRight - delW, g.header/2 - sc(12), curRight, g.header/2 + sc(12)}
			delBg := argb(150, 210, 62, 72)
			if sideHover == -16 {
				delBg = argb(210, 232, 72, 82)
			}
			cv.fillRound(float64(sideSelDelRect.Left), float64(sideSelDelRect.Top), float64(sideSelDelRect.Right), float64(sideSelDelRect.Bottom), float64(sc(7)), delBg)
			cv.drawText("删除", sideSelDelRect.Left, sideSelDelRect.Top, sideSelDelRect.Right, sideSelDelRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			curRight = sideSelDelRect.Left - sc(6)

			copyLbl := fmt.Sprintf("复制 (%d)", selCnt)
			copyW := textWidth(copyLbl, fontSmall) + sc(16)
			sideSelCopyRect = RECT{curRight - copyW, g.header/2 - sc(12), curRight, g.header/2 + sc(12)}
			cpBg := colBlueOn
			if sideHover == -15 {
				cpBg = colBlueOnHover
			}
			cv.fillRound(float64(sideSelCopyRect.Left), float64(sideSelCopyRect.Top), float64(sideSelCopyRect.Right), float64(sideSelCopyRect.Bottom), float64(sc(7)), cpBg)
			cv.drawText(copyLbl, sideSelCopyRect.Left, sideSelCopyRect.Top, sideSelCopyRect.Right, sideSelCopyRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			curRight = sideSelCopyRect.Left - sc(6)
		}

		allLbl := "全选"
		if selCnt == len(sideItems) && len(sideItems) > 0 {
			allLbl = "全不选"
		}
		allW := textWidth(allLbl, fontSmall) + sc(14)
		sideSelAllRect = RECT{curRight - allW, g.header/2 - sc(12), curRight, g.header/2 + sc(12)}
		aBg := argb(26, 255, 255, 255)
		if sideHover == -14 {
			aBg = colGlassHover
		}
		cv.fillRound(float64(sideSelAllRect.Left), float64(sideSelAllRect.Top), float64(sideSelAllRect.Right), float64(sideSelAllRect.Bottom), float64(sc(7)), aBg)
		cv.strokeRound(float64(sideSelAllRect.Left)+0.5, float64(sideSelAllRect.Top)+0.5, float64(sideSelAllRect.Right)-0.5, float64(sideSelAllRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(allLbl, sideSelAllRect.Left, sideSelAllRect.Top, sideSelAllRect.Right, sideSelAllRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else {
		tx := g.pad + sc(4)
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

		closeSz := sc(24)
		sideCloseRect = RECT{w - g.pad - closeSz + sc(2), g.header/2 - closeSz/2, w - g.pad + sc(2), g.header/2 + closeSz/2}
		cbg := argb(26, 255, 255, 255)
		if sideHover == -7 {
			cbg = argb(68, 255, 255, 255)
		}
		cv.fillRound(float64(sideCloseRect.Left), float64(sideCloseRect.Top), float64(sideCloseRect.Right), float64(sideCloseRect.Bottom), float64(sc(8)), cbg)
		cv.drawText("×", sideCloseRect.Left, sideCloseRect.Top-sc(1), sideCloseRect.Right, sideCloseRect.Bottom, fontLabel, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		link := "打开 ›"
		lw := textWidth(link, fontSmall) + sc(10)
		sideLinkRect = RECT{sideCloseRect.Left - lw - sc(5), g.header/2 - sc(12), sideCloseRect.Left - sc(5), g.header/2 + sc(12)}
		if sideHover == -2 {
			cv.fillRound(float64(sideLinkRect.Left), float64(sideLinkRect.Top), float64(sideLinkRect.Right), float64(sideLinkRect.Bottom), float64(sc(7)), colGlassHover)
		}
		cv.drawText(link, sideLinkRect.Left, sideLinkRect.Top, sideLinkRect.Right, sideLinkRect.Bottom, fontSmall, colTextWhite, 135, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		sortLabel := "按时间 ↕"
		if cfg.SortMode == "name" {
			sortLabel = "按名称 ↕"
		}
		sw := textWidth(sortLabel, fontSmall) + sc(10)
		sideSortRect = RECT{sideLinkRect.Left - sw - sc(5), g.header/2 - sc(12), sideLinkRect.Left - sc(5), g.header/2 + sc(12)}
		sortBg := argb(26, 255, 255, 255)
		if sideHover == -3 {
			sortBg = colGlassHover
		}
		cv.fillRound(float64(sideSortRect.Left), float64(sideSortRect.Top), float64(sideSortRect.Right), float64(sideSortRect.Bottom), float64(sc(7)), sortBg)
		cv.strokeRound(float64(sideSortRect.Left)+0.5, float64(sideSortRect.Top)+0.5, float64(sideSortRect.Right)-0.5, float64(sideSortRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(sortLabel, sideSortRect.Left, sideSortRect.Top, sideSortRect.Right, sideSortRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		viewLabel := "☰ 列表"
		if isListView() {
			viewLabel = "⊞ 图标"
		}
		vw := textWidth(viewLabel, fontSmall) + sc(10)
		sideViewRect = RECT{sideSortRect.Left - vw - sc(5), g.header/2 - sc(12), sideSortRect.Left - sc(5), g.header/2 + sc(12)}
		vBg := argb(26, 255, 255, 255)
		if sideHover == -8 {
			vBg = colGlassHover
		}
		cv.fillRound(float64(sideViewRect.Left), float64(sideViewRect.Top), float64(sideViewRect.Right), float64(sideViewRect.Bottom), float64(sc(7)), vBg)
		cv.strokeRound(float64(sideViewRect.Left)+0.5, float64(sideViewRect.Top)+0.5, float64(sideViewRect.Right)-0.5, float64(sideViewRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(viewLabel, sideViewRect.Left, sideViewRect.Top, sideViewRect.Right, sideViewRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		selLbl := "☑ 多选"
		selW := textWidth(selLbl, fontSmall) + sc(10)
		sideSelBtnRect = RECT{sideViewRect.Left - selW - sc(5), g.header/2 - sc(12), sideViewRect.Left - sc(5), g.header/2 + sc(12)}
		sBg := argb(26, 255, 255, 255)
		if sideHover == -13 {
			sBg = colGlassHover
		}
		cv.fillRound(float64(sideSelBtnRect.Left), float64(sideSelBtnRect.Top), float64(sideSelBtnRect.Right), float64(sideSelBtnRect.Bottom), float64(sc(7)), sBg)
		cv.strokeRound(float64(sideSelBtnRect.Left)+0.5, float64(sideSelBtnRect.Top)+0.5, float64(sideSelBtnRect.Right)-0.5, float64(sideSelBtnRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(selLbl, sideSelBtnRect.Left, sideSelBtnRect.Top, sideSelBtnRect.Right, sideSelBtnRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		title := filepath.Base(sideCurDir)
		maxTW := min(sc(126), max(sideSelBtnRect.Left-tx-sc(80), sc(64)))
		tw := min(textWidth(title, fontTitle), maxTW)
		cv.drawText(title, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

		countStr := fmt.Sprintf("%d 项", len(sideRawItems))
		if sideQuery != "" {
			countStr = fmt.Sprintf("%d / %d", len(sideItems), len(sideRawItems))
		}
		cw := textWidth(countStr, fontSmall)
		cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(12)+cw, g.header, fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

		sbLeft := tx + tw + sc(12) + cw
		sbRight := sideSelBtnRect.Left - sc(6)
		if sbRight-sbLeft >= sc(68) {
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
				cv.drawText("筛选当前目录", textL+sc(2), sbTop, textR, sbBot, fontSmall, argb(205, 242, 246, 255), 120, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
			}
		}
	}
	cv.fillRect(g.pad, g.header-1, w-g.pad, g.header, colGlassHair)

	// ---------- 内容网格 / 列表 ----------
	viewTop := g.header
	viewBot := h - g.pad
	cv.setClip(0, viewTop, w, viewBot)
	if len(sideItems) == 0 {
		msg := "此文件夹为空"
		if sideQuery != "" {
			msg = "没有找到匹配「" + sideQuery + "」的项目（按 Esc 清除）"
		}
		cv.drawText(msg, g.pad, viewTop, w-g.pad, viewBot, fontName, colTextSub, 140, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else if isListView() {
		T := sc(62)
		rh := popupListRowH()
		iconSz := float64(sc(24))
		scrollI := int32(sideScroll + 0.5)
		for i, it := range sideItems {
			y := g.header + int32(i)*rh - scrollI
			if y+rh < viewTop || y > viewBot {
				continue
			}
			isMulti := sideMulti[strings.ToLower(it.Path)]
			if i == sideHover || i == sideSelected || isMulti || i == sideDown {
				bg := colGlassHover
				border := colGlassBorder
				if i == sideSelected {
					bg = colGlassSel
				}
				if isMulti {
					bg = argb(84, 72, 162, 255)
					border = argb(225, 130, 200, 255)
				}
				if i == sideDown {
					bg = argb(112, 255, 255, 255)
					border = argb(235, 255, 255, 255)
				}
				cv.fillRound(float64(g.pad), float64(y+sc(2)), float64(w-g.pad-sc(4)), float64(y+rh-sc(2)), float64(sc(10)), bg)
				cv.strokeRound(float64(g.pad)+0.5, float64(y+sc(2))+0.5, float64(w-g.pad-sc(4))-0.5, float64(y+rh-sc(2))-0.5, float64(sc(10)), 1.0, border)
			}
			ix := float64(g.pad + sc(8))
			if sideSelectMode || len(sideMulti) > 0 {
				if isMulti {
					drawMultiCheckBadge(cv, float64(g.pad+sc(15)), float64(y+rh/2))
				} else {
					drawUncheckedBadge(cv, float64(g.pad+sc(15)), float64(y+rh/2))
				}
				ix = float64(g.pad + sc(30))
			}
			iy := float64(y) + (float64(rh)-iconSz)*0.5
			if t := getThumbCached(it, T); t != nil {
				rad := float64(0)
				if t.opaque {
					rad = float64(sc(5))
				}
				cv.drawThumbFloat(t, ix, iy, iconSz, rad)
			} else {
				cv.fillRound(ix+2, iy+2, ix+iconSz-2, iy+iconSz-2, float64(sc(5)), argb(42, 255, 255, 255))
			}
			dateStr := formatModTime(it.ModTime)
			sizeStr := formatFileSize(it.Size)
			if it.IsDir {
				sizeStr = "文件夹"
			}
			metaR := w - g.pad - sc(12)
			dateW := sc(86)
			sizeW := sc(64)
			cv.drawText(dateStr, metaR-dateW, y, metaR, y+rh, fontSmall, colTextSub, 120, DT_RIGHT|DT_VCENTER|DT_SINGLELINE)
			cv.drawText(sizeStr, metaR-dateW-sizeW-sc(6), y, metaR-dateW-sc(6), y+rh, fontSmall, colTextSub, 120, DT_RIGHT|DT_VCENTER|DT_SINGLELINE)
			nameL := int32(ix) + sc(32)
			nameR := metaR - dateW - sizeW - sc(14)
			cv.drawText(it.Name, nameL, y, nameR, y+rh, fontName, colTextWhite, 155, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		}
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
			isMulti := sideMulti[strings.ToLower(it.Path)]
			if i == sideHover || i == sideSelected || isMulti || i == sideDown {
				bg := colGlassHover
				border := colGlassBorder
				if i == sideSelected {
					bg = colGlassSel
				}
				if isMulti {
					bg = argb(84, 72, 162, 255)
					border = argb(225, 130, 200, 255)
				}
				if i == sideDown {
					bg = argb(112, 255, 255, 255)
					border = argb(235, 255, 255, 255)
				}
				cv.fillRound(float64(x+sc(4)), float64(y+sc(4)), float64(x+g.cellW-sc(4)), float64(y+g.cellH-sc(2)), float64(sc(13)), bg)
				cv.strokeRound(float64(x+sc(4))+0.5, float64(y+sc(4))+0.5, float64(x+g.cellW-sc(4))-0.5, float64(y+g.cellH-sc(2))-0.5, float64(sc(13)), 1.0, border)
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
			if isMulti {
				drawMultiCheckBadge(cv, float64(x+g.cellW-sc(16)), float64(y+sc(16)))
			} else if sideSelectMode {
				drawUncheckedBadge(cv, float64(x+g.cellW-sc(16)), float64(y+sc(16)))
			}
			cv.drawText(it.Name, x+sc(6), y+sc(78), x+g.cellW-sc(6), y+g.cellH-sc(4),
				fontName, colTextWhite, 155, DT_CENTER|DT_WORDBREAK|DT_EDITCONTROL|DT_END_ELLIPSIS)
		}
	}
	if sideBoxActive {
		drawSelectionBox(cv, sideBoxX0, sideBoxY0, sideBoxX1, sideBoxY1)
	}
	cv.resetClip()

	if ms := sideMaxScroll(); ms > 0 {
		trackT := float64(viewTop + sc(6))
		trackH := float64(viewBot - viewTop - sc(12))
		totalH := trackH + ms
		thumbH := math.Max(float64(sc(34)), trackH*trackH/totalH)
		thumbY := trackT + (trackH-thumbH)*(sideScroll/ms)
		bx := float64(w - sc(8))
		cv.fillRound(bx, thumbY, bx+float64(sc(4)), thumbY+thumbH, float64(sc(2)), colScrollBar)
	}
	cv.presentLayered(sideHwnd)
}

// renderSidePreview 在右侧液态毛玻璃分栏中绘制空格快速预览界面（图片/文本/高清封面卡）。
func renderSidePreview(cv *Canvas, g popupGeom) {
	pd := sidePreview
	w, h := g.w, g.h

	tx := g.pad + sc(4)
	if sidePreviewFrom {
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

	cv.drawText(pd.name, tx, 0, sideLinkRect.Left-sc(8), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
	cv.fillRect(g.pad, g.header-1, w-g.pad, g.header, colGlassHair)

	bodyT := g.header + sc(12)
	bodyB := h - g.pad - sc(26)
	bodyL := g.pad + sc(4)
	bodyR := w - g.pad - sc(4)

	switch pd.kind {
	case previewImage:
		if pd.img != nil && pd.img.w > 0 && pd.img.h > 0 {
			availW := float64(bodyR - bodyL)
			availH := float64(bodyB - bodyT)
			scaleFit := math.Min(availW/float64(pd.img.w), availH/float64(pd.img.h))
			if scaleFit > 1.0 {
				scaleFit = 1.0
			}
			dw := float64(pd.img.w) * scaleFit
			dh := float64(pd.img.h) * scaleFit
			ix := float64(bodyL) + (availW-dw)*0.5
			iy := float64(bodyT) + (availH-dh)*0.5
			rad := float64(sc(12))
			cv.drawSoftShadow(ix, iy+float64(sc(3)), ix+dw, iy+dh+float64(sc(4)), rad, float64(sc(8)), 78)
			box := math.Max(dw, dh)
			// drawThumbFloat 按方形框内居中保持纵横比绘制
			cv.drawThumbFloat(pd.img, ix+(dw-box)*0.5, iy+(dh-box)*0.5, box, rad)
			cv.strokeRound(ix+0.5, iy+0.5, ix+dw-0.5, iy+dh-0.5, rad, 1.0, argb(120, 255, 255, 255))
		}
	case previewText:
		// 护眼暗透玻璃阅读区，60fps 惯性滚动
		cv.fillRound(float64(bodyL), float64(bodyT), float64(bodyR), float64(bodyB), float64(sc(14)), argb(115, 16, 22, 34))
		cv.strokeRound(float64(bodyL)+0.5, float64(bodyT)+0.5, float64(bodyR)-0.5, float64(bodyB)-0.5, float64(sc(14)), 1.0, colGlassHair)
		cv.setClip(bodyL+sc(8), bodyT+sc(8), bodyR-sc(12), bodyB-sc(8))
		lineH := sc(20)
		scrollI := int32(sideScroll + 0.5)
		for i, ln := range pd.lines {
			ly := bodyT + sc(10) + int32(i)*lineH - scrollI
			if ly+lineH < bodyT || ly > bodyB {
				continue
			}
			if ln != "" {
				cv.drawText(ln, bodyL+sc(14), ly, bodyR-sc(16), ly+lineH, fontName, colTextWhite, 110, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_NOPREFIX)
			}
		}
		cv.resetClip()
		if ms := sideMaxScroll(); ms > 0 {
			trackT := float64(bodyT + sc(10))
			trackH := float64(bodyB - bodyT - sc(20))
			thumbH := math.Max(float64(sc(32)), trackH*trackH/(trackH+ms))
			thumbY := trackT + (trackH-thumbH)*(sideScroll/ms)
			bx := float64(bodyR - sc(7))
			cv.fillRound(bx, thumbY, bx+float64(sc(3)), thumbY+thumbH, float64(sc(2)), colScrollBar)
		}
	default:
		// 高清大封面 + 文件详情卡 + 一键打开/定位
		coverSz := sc(168)
		cx := (bodyL + bodyR) / 2
		cy := bodyT + sc(18)
		t := getThumbCached(&pd.thumbItem, sc(200))
		if t == nil {
			t = getThumbCached(&pd.thumbItem, sc(62))
		}
		if t != nil {
			rad := float64(0)
			if t.opaque {
				rad = float64(sc(14))
				cv.drawSoftShadow(float64(cx-coverSz/2), float64(cy+sc(4)), float64(cx+coverSz/2), float64(cy+coverSz+sc(4)), rad, float64(sc(10)), 72)
			}
			cv.drawThumbFloat(t, float64(cx-coverSz/2), float64(cy), float64(coverSz), rad)
		} else {
			cv.fillRound(float64(cx-coverSz/2), float64(cy), float64(cx+coverSz/2), float64(cy+coverSz), float64(sc(18)), argb(42, 255, 255, 255))
		}
		infoY := cy + coverSz + sc(18)
		cv.drawText(pd.name, bodyL+sc(16), infoY, bodyR-sc(16), infoY+sc(26), fontTitle, colTextWhite, 150, DT_CENTER|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		cv.drawText(previewSubtitle(pd), bodyL+sc(16), infoY+sc(28), bodyR-sc(16), infoY+sc(48), fontName, colTextSub, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		cv.drawText(pd.path, bodyL+sc(20), infoY+sc(52), bodyR-sc(20), infoY+sc(72), fontSmall, argb(175, 225, 232, 245), 115, DT_CENTER|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

		btnY := infoY + sc(86)
		btnH := sc(34)
		btnW := sc(124)
		gap := sc(12)
		sidePrevOpenRect = RECT{cx - btnW - gap/2, btnY, cx - gap/2, btnY + btnH}
		sidePrevLocRect = RECT{cx + gap/2, btnY, cx + gap/2 + btnW, btnY + btnH}
		obg := colBlueOn
		if sideHover == -11 {
			obg = colBlueOnHover
		}
		cv.fillRound(float64(sidePrevOpenRect.Left), float64(sidePrevOpenRect.Top), float64(sidePrevOpenRect.Right), float64(sidePrevOpenRect.Bottom), float64(sc(10)), obg)
		cv.drawText("打开文件", sidePrevOpenRect.Left, sidePrevOpenRect.Top, sidePrevOpenRect.Right, sidePrevOpenRect.Bottom, fontLabel, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		lbg := argb(38, 255, 255, 255)
		if sideHover == -12 {
			lbg = colGlassHover
		}
		cv.fillRound(float64(sidePrevLocRect.Left), float64(sidePrevLocRect.Top), float64(sidePrevLocRect.Right), float64(sidePrevLocRect.Bottom), float64(sc(10)), lbg)
		cv.strokeRound(float64(sidePrevLocRect.Left)+0.5, float64(sidePrevLocRect.Top)+0.5, float64(sidePrevLocRect.Right)-0.5, float64(sidePrevLocRect.Bottom)-0.5, float64(sc(10)), 1.0, colGlassBorder)
		cv.drawText("定位文件夹", sidePrevLocRect.Left, sidePrevLocRect.Top, sidePrevLocRect.Right, sidePrevLocRect.Bottom, fontLabel, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	}

	// 底部状态提示条
	foot := previewSubtitle(pd) + "   ·   按 Space / Esc 关闭预览"
	if pd.truncated {
		foot = previewSubtitle(pd) + "（仅展示前 64KB）  ·  按 Space / Esc 关闭"
	}
	cv.drawText(foot, bodyL, bodyB+sc(4), bodyR, h-g.pad+sc(2), fontSmall, colTextSub, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
}
