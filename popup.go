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
	popupHover         = -1 // >=0 网格/列表项; -2 打开文件夹; -3 排序; -4 清除搜索; -5 搜索框; -7 切换视图; -8 重命名确认; -9 重命名取消
	popupSelected      = -1
	popupTracking      bool
	popupDown          = -1
	popupDownX         int32
	popupDownY         int32
	popupMulti         map[string]bool // 多选路径集合（小写 key）
	popupSelectMode    bool            // 显式「多选模式」开关：单手点选挑文件，无需按住 Ctrl
	popupBoxActive     bool            // 正在空白处拖动蓝色半透明框选框
	popupBoxX0         int32
	popupBoxY0         int32
	popupBoxX1         int32
	popupBoxY1         int32
	popupBoxBase       map[string]bool
	popupLinkRect      RECT
	popupSortRect      RECT
	popupViewRect      RECT
	popupSelBtnRect    RECT
	popupSelAllRect    RECT
	popupSelCopyRect   RECT
	popupSelDelRect    RECT
	popupSearchRect    RECT
	popupClearRect     RECT
	popupRenOkRect     RECT
	popupRenCancelRect RECT
	popupRenBoxRect    RECT
	popupRename        renameEditor
	popupLastClickIdx  = -1
	popupLastClickTime time.Time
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
	if popupStack != nil {
		return popupStack.Name
	}
	return ""
}

func geometry() popupGeom {
	total := int32(len(popupRawItems))
	if popupStack != nil {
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
	g.visRows = max(min((max(total, 1)+g.cols-1)/g.cols, 4), 1)
	g.w = g.pad*2 + g.cols*g.cellW + sc(8)
	g.h = g.header + g.visRows*g.cellH + g.pad
	return g
}

// ---------- 共享内联重命名编辑器（自动保护后缀 + 完整光标/鼠标点选定位/全选/Ctrl+C/V/X） ----------

type renameEditor struct {
	path    string
	text    string // 仅主文件名（文件会自动分离并锁定尾缀，文件夹编辑全名）
	ext     string // 锁定的扩展名（如 .lnk / .docx；文件夹或无后缀为空）
	cursor  int    // rune 光标下标 0..len(runes)
	selAll  bool   // 打开时默认全选，直接打字可一键替换，按方向键或鼠标点击即精确定位光标
	scrollX int32  // 超长文件名水平滚动偏移
	textL   int32  // 最近一次绘制的文本可见区左边界
	textR   int32  // 最近一次绘制的文本可见区右边界
}

func splitRenameStemExt(base string, isDir bool) (stem, ext string) {
	if isDir || base == "" {
		return base, ""
	}
	ext = filepath.Ext(base)
	if ext == "" || ext == base {
		return base, ""
	}
	stem = strings.TrimSuffix(base, ext)
	if stem == "" {
		return base, ""
	}
	return stem, ext
}

func combineRenameResult(stem, ext string) string {
	s := strings.TrimSpace(stem)
	if s == "" {
		return ""
	}
	if ext == "" {
		return s
	}
	if len(s) > len(ext) && strings.HasSuffix(strings.ToLower(s), strings.ToLower(ext)) {
		return s
	}
	return s + ext
}

func (e *renameEditor) active() bool { return e.path != "" }

func (e *renameEditor) open(path string) {
	stem, ext := splitRenameStemExt(filepath.Base(path), isDirPath(path))
	e.path = path
	e.text = stem
	e.ext = ext
	e.cursor = len([]rune(stem))
	e.selAll = true
	e.scrollX = 0
}

func (e *renameEditor) clear() {
	*e = renameEditor{}
}

func (e *renameEditor) clampCursor() {
	n := len([]rune(e.text))
	if e.cursor < 0 {
		e.cursor = 0
	} else if e.cursor > n {
		e.cursor = n
	}
}

func (e *renameEditor) insert(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
	if s == "" {
		return
	}
	if e.selAll {
		e.text = ""
		e.cursor = 0
		e.selAll = false
	}
	e.clampCursor()
	rs := []rune(e.text)
	ins := []rune(s)
	if len(rs)+len(ins) > 120 {
		avail := 120 - len(rs)
		if avail <= 0 {
			return
		}
		ins = ins[:avail]
	}
	out := make([]rune, 0, len(rs)+len(ins))
	out = append(out, rs[:e.cursor]...)
	out = append(out, ins...)
	out = append(out, rs[e.cursor:]...)
	e.text = string(out)
	e.cursor += len(ins)
}

func (e *renameEditor) backspace() {
	if e.selAll {
		e.text = ""
		e.cursor = 0
		e.selAll = false
		return
	}
	e.clampCursor()
	if e.cursor <= 0 {
		return
	}
	rs := []rune(e.text)
	e.text = string(append(rs[:e.cursor-1], rs[e.cursor:]...))
	e.cursor--
}

func (e *renameEditor) del() {
	if e.selAll {
		e.text = ""
		e.cursor = 0
		e.selAll = false
		return
	}
	e.clampCursor()
	rs := []rune(e.text)
	if e.cursor >= len(rs) {
		return
	}
	e.text = string(append(rs[:e.cursor], rs[e.cursor+1:]...))
}

func (e *renameEditor) moveLeft() {
	if e.selAll {
		e.selAll = false
		e.cursor = 0
		return
	}
	e.clampCursor()
	if e.cursor > 0 {
		e.cursor--
	}
}

func (e *renameEditor) moveRight() {
	n := len([]rune(e.text))
	if e.selAll {
		e.selAll = false
		e.cursor = n
		return
	}
	e.clampCursor()
	if e.cursor < n {
		e.cursor++
	}
}

func (e *renameEditor) moveHome() {
	e.selAll = false
	e.cursor = 0
}

func (e *renameEditor) moveEnd() {
	e.selAll = false
	e.cursor = len([]rune(e.text))
}

func (e *renameEditor) selectAll() {
	e.selAll = true
	e.cursor = len([]rune(e.text))
}

func (e *renameEditor) clickAt(x int32) {
	e.selAll = false
	rs := []rune(e.text)
	if len(rs) == 0 || e.textR <= e.textL {
		e.cursor = 0
		return
	}
	target := (x - e.textL) + e.scrollX
	if target <= 0 {
		e.cursor = 0
		return
	}
	bestIdx := len(rs)
	bestDist := int32(1 << 30)
	for i := 0; i <= len(rs); i++ {
		w := textWidth(string(rs[:i]), fontName)
		d := abs32(w - target)
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	e.cursor = bestIdx
}

func (e *renameEditor) resultName() string {
	return combineRenameResult(e.text, e.ext)
}

func (e *renameEditor) draw(cv *Canvas, ibL, ibT, ibR, ibB int32, caretOn bool) {
	cv.fillRound(float64(ibL), float64(ibT), float64(ibR), float64(ibB), float64(sc(9)), argb(58, 255, 255, 255))
	cv.strokeRound(float64(ibL)+0.5, float64(ibT)+0.5, float64(ibR)-0.5, float64(ibB)-0.5, float64(sc(9)), 1.2, argb(195, 255, 255, 255))

	textL := ibL + sc(8)
	textR := ibR - sc(8)
	if e.ext != "" {
		ew := min(textWidth(e.ext, fontSmall)+sc(12), max((ibR-ibL)/3, sc(36)))
		ebR := ibR - sc(4)
		ebL := ebR - ew
		ebT := ibT + sc(3)
		ebB := ibB - sc(3)
		if ebL > textL+sc(28) {
			cv.fillRound(float64(ebL), float64(ebT), float64(ebR), float64(ebB), float64(sc(6)), argb(42, 0, 0, 0))
			cv.strokeRound(float64(ebL)+0.5, float64(ebT)+0.5, float64(ebR)-0.5, float64(ebB)-0.5, float64(sc(6)), 1.0, argb(72, 255, 255, 255))
			cv.drawText(e.ext, ebL+sc(3), ebT, ebR-sc(3), ebB, fontSmall, colTextSub, 90, DT_CENTER|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
			textR = ebL - sc(6)
		}
	}
	e.textL, e.textR = textL, textR
	visW := max(textR-textL, sc(16))

	e.clampCursor()
	rs := []rune(e.text)
	caretRel := textWidth(string(rs[:e.cursor]), fontName)
	fullW := textWidth(e.text, fontName)
	if caretRel-e.scrollX > visW-sc(4) {
		e.scrollX = caretRel - (visW - sc(4))
	}
	if caretRel-e.scrollX < 0 {
		e.scrollX = caretRel
	}
	maxScr := max(fullW-visW+sc(4), 0)
	if e.scrollX > maxScr {
		e.scrollX = maxScr
	}
	if e.scrollX < 0 {
		e.scrollX = 0
	}

	cv.setClip(textL, ibT+sc(1), textR, ibB-sc(1))
	drawX := textL - e.scrollX
	if e.selAll && fullW > 0 {
		selR := min(drawX+fullW+sc(2), textR)
		selL := max(drawX-sc(1), textL)
		if selR > selL {
			cv.fillRound(float64(selL), float64(ibT+sc(4)), float64(selR), float64(ibB-sc(4)), float64(sc(4)), argb(132, 52, 142, 255))
		}
	}
	if e.text != "" {
		cv.drawText(e.text, drawX, ibT, drawX+fullW+sc(8), ibB, fontName, colTextWhite, 145, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
	}
	if caretOn && !e.selAll {
		cx := drawX + caretRel
		if cx >= textL && cx <= textR-sc(1) {
			cv.fillRect(cx, ibT+sc(5), cx+max(sc(1), 2), ibB-sc(5), argb(250, 255, 255, 255))
		}
	}
	cv.resetClip()
}

// ---------- 框选多选与真实文件复制通用工具（左侧主面板与右侧分栏共享） ----------

func rectsIntersect(a, b RECT) bool {
	return a.Left < b.Right && a.Right > b.Left && a.Top < b.Bottom && a.Bottom > b.Top
}

func marqueeRect(x0, y0, x1, y1 int32) RECT {
	return RECT{min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)}
}

func cloneSelMap(m map[string]bool) map[string]bool {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]bool, len(m))
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

func itemScreenRect(i int, g popupGeom, scroll float64) RECT {
	scrollI := int32(scroll + 0.5)
	if isListView() {
		rh := popupListRowH()
		y := g.header + int32(i)*rh - scrollI
		return RECT{g.pad, y + sc(2), g.w - g.pad - sc(4), y + rh - sc(2)}
	}
	row, col := int32(i)/g.cols, int32(i)%g.cols
	x := g.pad + col*g.cellW
	y := g.header + row*g.cellH - scrollI
	return RECT{x + sc(4), y + sc(4), x + g.cellW - sc(4), y + g.cellH - sc(2)}
}

func updateMarqueeSelection(items []*StackItem, g popupGeom, scroll float64, box RECT, base map[string]bool) map[string]bool {
	sel := cloneSelMap(base)
	for i, it := range items {
		r := itemScreenRect(i, g, scroll)
		if rectsIntersect(box, r) {
			if sel == nil {
				sel = map[string]bool{}
			}
			sel[strings.ToLower(it.Path)] = true
		}
	}
	return sel
}

func collectSelectedPaths(items []*StackItem, multi map[string]bool, fallbackIdx int) []string {
	if len(multi) > 0 {
		out := make([]string, 0, len(multi))
		for _, it := range items {
			if multi[strings.ToLower(it.Path)] {
				out = append(out, it.Path)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if fallbackIdx >= 0 && fallbackIdx < len(items) {
		return []string{items[fallbackIdx].Path}
	}
	return nil
}

func copySelectionWithNotify(paths []string) {
	if len(paths) == 0 {
		return
	}
	if copyFilesToClipboard(paths) {
		if len(paths) == 1 {
			notify("已复制文件", "「"+filepath.Base(paths[0])+"」已复制到剪贴板，可直接 Ctrl+V 粘贴/上传到 GitHub 或微信。")
		} else {
			notify("已批量复制文件", fmt.Sprintf("已复制 %d 个文件到剪贴板，可直接 Ctrl+V 粘贴/上传到 GitHub 或微信。", len(paths)))
		}
	}
}

func drawSelectionBox(cv *Canvas, x0, y0, x1, y1 int32) {
	r := marqueeRect(x0, y0, x1, y1)
	if r.Right-r.Left < 2 && r.Bottom-r.Top < 2 {
		return
	}
	rad := float64(sc(6))
	cv.fillRound(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom), rad, argb(48, 72, 162, 255))
	cv.strokeRound(float64(r.Left)+0.5, float64(r.Top)+0.5, float64(r.Right)-0.5, float64(r.Bottom)-0.5, rad, 1.2, argb(215, 118, 195, 255))
}

func drawMultiCheckBadge(cv *Canvas, cx, cy float64) {
	r := float64(sc(8))
	cv.fillCircle(cx, cy, r, colBlueOn)
	cv.strokeRound(cx-r+0.5, cy-r+0.5, cx+r-0.5, cy+r-0.5, r, 1.0, argb(220, 255, 255, 255))
	cv.drawCheckmark(cx, cy, float64(sc(9)), 1.6, colTextWhite)
}

func drawUncheckedBadge(cv *Canvas, cx, cy float64) {
	r := float64(sc(8))
	cv.fillCircle(cx, cy, r, argb(48, 20, 26, 36))
	cv.strokeRound(cx-r+0.5, cy-r+0.5, cx+r-0.5, cy+r-0.5, r, 1.2, argb(165, 255, 255, 255))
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

func popupListRowH() int32 { return sc(38) }

func maxScroll() float64 {
	g := geometry()
	viewH := float64(g.visRows * g.cellH)
	var contentH float64
	if isListView() {
		contentH = float64(int32(len(popupItems)) * popupListRowH())
	} else {
		contentH = float64(g.rows * g.cellH)
	}
	if contentH <= viewH {
		return 0
	}
	return contentH - viewH
}

func requestVisiblePopupThumbs() {
	if !popupVisible || len(popupItems) == 0 {
		return
	}
	g := geometry()
	T := sc(62)
	var startIdx, endIdx int
	if isListView() {
		rh := popupListRowH()
		vis := (g.visRows*g.cellH)/rh + 4
		sr := max(int32(popupTarget)/rh-1, 0)
		startIdx = int(sr)
		endIdx = min(int(sr+vis), len(popupItems))
	} else {
		startRow := max(int32(popupTarget)/g.cellH-1, 0)
		endRow := min(startRow+g.visRows+3, g.rows)
		startIdx = int(startRow * g.cols)
		endIdx = min(int(endRow*g.cols), len(popupItems))
	}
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
	popupHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED|WS_EX_ACCEPTFILES,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("叠放"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInstance, 0)
	pDragAcceptFiles.Call(popupHwnd, 1)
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
	if i < 0 || i >= len(visible) {
		return
	}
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
	// 外部映射目录点开时实时扫盘（<0.5ms），确保刚下载进目录的新文件 0 延迟出现
	if st.Mapped && exists(st.Dir) {
		st.Items = listItems(st.Dir)
	}
	popupStack = st
	popupCurDir = st.Dir
	popupActiveDir = ""
	popupRename.clear()
	popupMulti = nil
	popupSelectMode = false
	popupBoxActive = false
	popupBoxBase = nil
	popupRawItems = st.Items
	popupQuery = ""
	popupScroll, popupTarget = 0, 0
	popupHover, popupSelected, popupDown = -1, -1, -1
	popupLastClickIdx = -1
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

// openPopupItem 点击或回车打开面板内的项目：文件夹在右侧分栏展开内容（保留左侧列表不跳走），其余直接启动并给出 Dock 启动反馈。
func openPopupItem(path string) {
	if isDirPath(path) {
		openSideFolder(path)
		return
	}
	st := popupStack
	hidePopup()
	triggerStackLaunchFeedback(st, path)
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
	popupRename.clear()
	popupMulti = nil
	popupSelectMode = false
	popupBoxActive = false
	popupBoxBase = nil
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
	} else if cfg.AutoHide && !panelCollapsed {
		startAutoHideWatch()
	}
	trimThumbCache(160)
	releaseTextSurf()
	trimMemory()
}

func popupRefresh() {
	if !popupVisible {
		return
	}
	if popupStack == nil {
		hidePopup()
		return
	}
	found := false
	for _, s := range visible {
		if s == popupStack {
			found = true
		}
	}
	if !found && (popupStack.Dir == "" || !exists(popupStack.Dir)) {
		hidePopup()
		return
	}
	if found {
		popupRawItems = popupStack.Items
	} else {
		// 删除掉本分类最后一项时保留展开窗口并展示「此文件夹为空」，不突然关窗打断用户
		popupRawItems = listItems(popupStack.Dir)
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
	viewH := float64(g.visRows * g.cellH)
	var top, bot float64
	if isListView() {
		rh := popupListRowH()
		top = float64(int32(popupSelected) * rh)
		bot = top + float64(rh)
	} else {
		row := int32(popupSelected) / g.cols
		top = float64(row * g.cellH)
		bot = top + float64(g.cellH)
	}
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
	if popupRename.active() {
		if inRect(popupRenOkRect, x, y) {
			return -8
		}
		if inRect(popupRenCancelRect, x, y) {
			return -9
		}
		if inRect(popupRenBoxRect, x, y) || y < geometry().header {
			return -5
		}
	}
	if inRect(popupSelBtnRect, x, y) {
		return -10
	}
	if inRect(popupSelAllRect, x, y) {
		return -11
	}
	if inRect(popupSelCopyRect, x, y) {
		return -12
	}
	if inRect(popupSelDelRect, x, y) {
		return -13
	}
	if inRect(popupLinkRect, x, y) {
		return -2
	}
	if inRect(popupSortRect, x, y) {
		return -3
	}
	if inRect(popupViewRect, x, y) {
		return -7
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
	if isListView() {
		if x >= g.w-g.pad {
			return -1
		}
		row := (y - g.header + int32(popupScroll+0.5)) / popupListRowH()
		i := int(row)
		if i >= 0 && i < len(popupItems) {
			return i
		}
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

func toggleViewMode() {
	if cfg.ViewMode == "list" {
		cfg.ViewMode = "grid"
	} else {
		cfg.ViewMode = "list"
	}
	saveConfig()
	popupScroll, popupTarget = 0, 0
	if popupVisible {
		renderPopup()
		requestVisiblePopupThumbs()
	}
	if sideVisible {
		sideScroll, sideTarget = 0, 0
		renderSide()
		requestVisibleSideThumbs()
	}
}

func commitPopupRename() {
	if !popupRename.active() {
		return
	}
	oldP := popupRename.path
	newName := popupRename.resultName()
	popupRename.clear()
	if newName != "" && newName != filepath.Base(oldP) {
		if _, err := renamePath(oldP, newName); err != nil {
			notify("重命名失败", err.Error())
		} else {
			refreshAll()
		}
	}
	renderPopup()
}

func triggerPopupSpacePreview() {
	idx := popupSelected
	if idx < 0 && popupHover >= 0 && popupHover < len(popupItems) {
		idx = popupHover
	}
	if idx < 0 || idx >= len(popupItems) {
		return
	}
	it := popupItems[idx]
	if it.IsDir || isDirPath(it.Path) {
		openSideFolder(it.Path)
		return
	}
	previewFileFromPopup(it.Path)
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
	defer recoverCrash("popupProc")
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
		if popupRename.active() {
			switch ch {
			case 1: // Ctrl+A 全选重命名文本
				popupRename.selectAll()
				resetPopupCaret()
				renderPopup()
			case 3: // Ctrl+C 复制当前文本
				if popupRename.text != "" {
					copyTextToClipboard(popupRename.text)
				}
			case 24: // Ctrl+X 剪切
				if popupRename.text != "" {
					copyTextToClipboard(popupRename.text)
					popupRename.text = ""
					popupRename.cursor = 0
					popupRename.selAll = false
					resetPopupCaret()
					renderPopup()
				}
			case 22: // Ctrl+V 在光标处粘贴
				popupRename.insert(readTextFromClipboard())
				resetPopupCaret()
				renderPopup()
			default:
				if ch >= 32 && ch != 127 {
					popupRename.insert(string(ch))
					resetPopupCaret()
					renderPopup()
				}
			}
			return 0
		}
		if ch == 1 { // Ctrl+A 全选当前列表
			if len(popupItems) > 0 {
				popupMulti = make(map[string]bool, len(popupItems))
				for _, it := range popupItems {
					popupMulti[strings.ToLower(it.Path)] = true
				}
				renderPopup()
			}
			return 0
		}
		if ch == 3 { // Ctrl+C 复制真实文件（支持直接粘贴上传到 GitHub/微信）
			fb := popupSelected
			if fb < 0 && popupHover >= 0 && popupHover < len(popupItems) {
				fb = popupHover
			}
			copySelectionWithNotify(collectSelectedPaths(popupItems, popupMulti, fb))
			return 0
		}
		if ch == 22 { // Ctrl+V 粘贴到筛选框
			clip := strings.ReplaceAll(strings.ReplaceAll(readTextFromClipboard(), "\r", ""), "\n", "")
			if clip != "" {
				rs := append([]rune(popupQuery), []rune(clip)...)
				if len(rs) > 24 {
					rs = rs[:24]
				}
				popupQuery = string(rs)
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
			return 0
		}
		if ch >= 32 && ch != 127 {
			// 搜索框为空且未在输入筛选时，空格键用于快速预览当前选中/悬停文件
			if ch == ' ' && popupQuery == "" && (popupSelected >= 0 || (popupHover >= 0 && popupHover < len(popupItems))) {
				return 0
			}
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
		if popupRename.active() {
			switch wp {
			case VK_ESCAPE:
				popupRename.clear()
				renderPopup()
			case VK_RETURN:
				commitPopupRename()
			case VK_BACK:
				popupRename.backspace()
				resetPopupCaret()
				renderPopup()
			case VK_DELETE:
				popupRename.del()
				resetPopupCaret()
				renderPopup()
			case VK_LEFT:
				popupRename.moveLeft()
				resetPopupCaret()
				renderPopup()
			case VK_RIGHT:
				popupRename.moveRight()
				resetPopupCaret()
				renderPopup()
			case VK_HOME:
				popupRename.moveHome()
				resetPopupCaret()
				renderPopup()
			case VK_END:
				popupRename.moveEnd()
				resetPopupCaret()
				renderPopup()
			}
			return 0
		}
		switch wp {
		case VK_F2:
			idx := popupSelected
			if idx < 0 && popupHover >= 0 && popupHover < len(popupItems) {
				idx = popupHover
			}
			if idx >= 0 && idx < len(popupItems) {
				popupRename.open(popupItems[idx].Path)
				resetPopupCaret()
				renderPopup()
				forceForeground(popupHwnd)
			}
		case VK_SPACE:
			if popupQuery == "" {
				triggerPopupSpacePreview()
			}
		case VK_DELETE:
			if popupQuery == "" {
				fb := popupSelected
				if fb < 0 && popupHover >= 0 && popupHover < len(popupItems) {
					fb = popupHover
				}
				if paths := collectSelectedPaths(popupItems, popupMulti, fb); len(paths) > 0 {
					popupMulti = nil
					recycleMany(paths)
					refreshAll()
				}
			}
		case VK_ESCAPE:
			if popupSelectMode || len(popupMulti) > 0 {
				popupSelectMode = false
				popupMulti = nil
				renderPopup()
			} else if popupQuery != "" {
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
				step := int(g.cols)
				if isListView() {
					step = 1
				}
				if popupSelected < 0 {
					popupSelected = 0
				} else {
					popupSelected = min(popupSelected+step, len(popupItems)-1)
				}
				ensureSelectedVisible()
				renderPopup()
			}
		case VK_UP:
			if popupSelected >= 0 {
				step := int(g.cols)
				if isListView() {
					step = 1
				}
				popupSelected = max(popupSelected-step, 0)
				ensureSelectedVisible()
				renderPopup()
			}
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if popupBoxActive {
			g := geometry()
			popupBoxX1 = max(g.pad, min(x, g.w-g.pad))
			popupBoxY1 = max(g.header, min(y, g.h-g.pad))
			popupMulti = updateMarqueeSelection(popupItems, g, popupScroll, marqueeRect(popupBoxX0, popupBoxY0, popupBoxX1, popupBoxY1), popupBoxBase)
			renderPopup()
			return 0
		}
		if popupDown >= 0 && (abs32(x-popupDownX) > sc(5) || abs32(y-popupDownY) > sc(5)) {
			i := popupDown
			popupDown = -1
			pReleaseCapture.Call()
			if i < len(popupItems) {
				k := strings.ToLower(popupItems[i].Path)
				if len(popupMulti) > 1 && popupMulti[k] {
					startDragFiles(collectSelectedPaths(popupItems, popupMulti, i))
				} else {
					startDrag(popupItems[i].Path)
				}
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
			renderPopup() // 按下瞬间立刻亮起触感高亮反馈
		} else if h == -5 {
			if popupRename.active() && inRect(popupRenBoxRect, x, y) {
				popupRename.clickAt(x)
			}
			resetPopupCaret()
			renderPopup()
		} else if h == -1 && y >= geometry().header {
			// 空白处按住拖出桌面同款蓝色半透明框选框
			popupBoxActive = true
			popupBoxX0, popupBoxY0 = x, y
			popupBoxX1, popupBoxY1 = x, y
			if isCtrlDown() {
				popupBoxBase = cloneSelMap(popupMulti)
			} else {
				popupBoxBase = nil
				popupMulti = nil
			}
			pSetCapture.Call(hwnd)
			renderPopup()
		}
		return 0
	case WM_LBUTTONUP:
		x, y := lparamXY(lp)
		h := popupHit(x, y)
		if popupBoxActive {
			popupBoxActive = false
			popupBoxBase = nil
			pReleaseCapture.Call()
			renderPopup()
			return 0
		}
		if popupDown >= 0 {
			d := popupDown
			popupDown = -1
			pReleaseCapture.Call()
			if h == d && d < len(popupItems) {
				if popupSelectMode || isCtrlDown() {
					// 多选模式或 Ctrl+单击：单手轻松挑着勾选/取消
					k := strings.ToLower(popupItems[d].Path)
					if popupMulti == nil {
						popupMulti = map[string]bool{}
					}
					if popupMulti[k] {
						delete(popupMulti, k)
					} else {
						popupMulti[k] = true
					}
					popupSelected = d
					popupLastClickIdx = -1
					renderPopup()
				} else if isDoubleClickOpen() {
					// 双击打开模式：第一次单击选中（方便按空格预览/Ctrl+C复制/拖出），450ms 内双击同一项即打开
					now := time.Now()
					if popupLastClickIdx == d && now.Sub(popupLastClickTime) <= 450*time.Millisecond {
						popupLastClickIdx = -1
						popupMulti = nil
						openPopupItem(popupItems[d].Path)
					} else {
						popupLastClickIdx = d
						popupLastClickTime = now
						popupMulti = nil
						popupSelected = d
						renderPopup()
					}
				} else {
					popupLastClickIdx = -1
					popupMulti = nil
					openPopupItem(popupItems[d].Path)
				}
			}
		} else if h == -10 {
			if popupSelectMode || len(popupMulti) > 0 {
				popupSelectMode = false
				popupMulti = nil
			} else {
				popupSelectMode = true
			}
			renderPopup()
		} else if h == -11 {
			if len(popupMulti) == len(popupItems) && len(popupItems) > 0 {
				popupMulti = nil
			} else if len(popupItems) > 0 {
				popupSelectMode = true
				popupMulti = make(map[string]bool, len(popupItems))
				for _, it := range popupItems {
					popupMulti[strings.ToLower(it.Path)] = true
				}
			}
			renderPopup()
		} else if h == -12 {
			paths := collectSelectedPaths(popupItems, popupMulti, -1)
			copySelectionWithNotify(paths)
			popupSelectMode = false
			popupMulti = nil
			renderPopup()
		} else if h == -13 {
			if paths := collectSelectedPaths(popupItems, popupMulti, -1); len(paths) > 0 {
				popupSelectMode = false
				popupMulti = nil
				recycleMany(paths)
				refreshAll()
			}
		} else if h == -8 {
			commitPopupRename()
		} else if h == -9 {
			popupRename.clear()
			renderPopup()
		} else if h == -7 {
			toggleViewMode()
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
			if popupRename.active() && inRect(popupRenBoxRect, x, y) {
				popupRename.clickAt(x)
			}
			resetPopupCaret()
			renderPopup()
		}
		return 0
	case WM_CAPTURECHANGED:
		if popupBoxActive {
			popupBoxActive = false
			popupBoxBase = nil
			renderPopup()
		}
		if popupDown >= 0 {
			popupDown = -1
			renderPopup()
		}
		return 0
	case WM_DROPFILES:
		files, _ := droppedFiles(wp)
		dir := popupCurDir
		if dir == "" && popupStack != nil {
			dir = popupStack.Dir
		}
		if n := importDroppedFilesToDir(dir, files); n > 0 {
			if popupStack != nil && popupStack.Mapped {
				popupStack.Items = listItems(popupStack.Dir)
			}
			refreshAll()
			notify("已移入文件夹", fmt.Sprintf("已将 %d 项移入「%s」。", n, filepath.Base(dir)))
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		h := popupHit(x, y)
		if h >= 0 && h < len(popupItems) {
			p := popupItems[h].Path
			if len(popupMulti) > 1 && popupMulti[strings.ToLower(p)] {
				popupMultiMenu(collectSelectedPaths(popupItems, popupMulti, h))
			} else {
				itemMenu(p)
			}
		} else if h == -1 && y >= geometry().header {
			popupBlankMenu()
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

func popupBlankMenu() {
	dir := popupCurDir
	if dir == "" && popupStack != nil {
		dir = popupStack.Dir
	}
	if dir == "" {
		return
	}
	items := []menuItem{
		{ID: 1, Text: "新建文件夹"},
		{ID: 2, Text: "刷新当前列表"},
		{ID: 3, Text: "全选（Ctrl+A）", Disabled: len(popupItems) == 0},
		menuItem{},
		{ID: 4, Text: "在系统资源管理器中打开"},
	}
	popupMenuOpen = true
	cmd := trackMenu(popupHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		if created, err := createNewFolderIn(dir); err == nil {
			if popupStack != nil && popupStack.Mapped {
				popupStack.Items = listItems(popupStack.Dir)
			}
			refreshAll()
			popupRename.open(created)
			resetPopupCaret()
			renderPopup()
			forceForeground(popupHwnd)
		} else {
			notify("新建文件夹失败", err.Error())
		}
	case 2:
		if popupStack != nil && popupStack.Mapped {
			popupStack.Items = listItems(popupStack.Dir)
		}
		refreshAll()
	case 3:
		if len(popupItems) > 0 {
			popupSelectMode = true
			popupMulti = make(map[string]bool, len(popupItems))
			for _, it := range popupItems {
				popupMulti[strings.ToLower(it.Path)] = true
			}
			renderPopup()
		}
	case 4:
		hidePopup()
		shellOpen(dir, "")
	}
}

func popupMultiMenu(paths []string) {
	if len(paths) == 0 {
		return
	}
	items := []menuItem{
		{ID: 1, Text: fmt.Sprintf("复制已选 %d 个文件（Ctrl+C 可直接粘贴/上传）", len(paths))},
		{ID: 2, Text: fmt.Sprintf("复制全部 %d 条路径", len(paths))},
		menuItem{},
	}
	if popupStack != nil && !popupStack.Mapped {
		items = append(items, menuItem{ID: 3, Text: fmt.Sprintf("批量放回桌面（%d 项）", len(paths))})
	}
	items = append(items, menuItem{ID: 4, Text: fmt.Sprintf("批量删除 %d 项（移到回收站）", len(paths))})
	popupMenuOpen = true
	cmd := trackMenu(popupHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		copySelectionWithNotify(paths)
	case 2:
		if copyTextToClipboard(strings.Join(paths, "\r\n")) {
			notify("已复制路径", fmt.Sprintf("已复制 %d 条文件路径到剪贴板。", len(paths)))
		}
	case 3:
		for _, p := range paths {
			moveBackToDesktop(p)
		}
		popupMulti = nil
		refreshAll()
	case 4:
		popupMulti = nil
		recycleMany(paths)
		refreshAll()
	}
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
	)
	if popupStack != nil && !popupStack.Mapped {
		items = append(items, menuItem{ID: 3, Text: "放回桌面（保持不收纳）"})
	}
	items = append(items, menuItem{ID: 4, Text: "删除（移到回收站）"})

	popupMenuOpen = true
	cmd := trackMenu(popupHwnd, items)
	popupMenuOpen = false
	switch cmd {
	case 1:
		openPopupItem(path)
	case 13:
		copySelectionWithNotify([]string{path})
	case 6:
		hidePopup()
		shellOpen(path, "")
	case 7:
		previewFileFromPopup(path)
	case 8:
		hidePopup()
		openWithDialog(path)
	case 9:
		if copyTextToClipboard(path) {
			notify("已复制路径", path)
		}
	case 10:
		popupRename.open(path)
		resetPopupCaret()
		renderPopup()
		forceForeground(popupHwnd)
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

	// ---------- 标题栏：[重命名模式] / [多选操作栏] / 常规工具栏 ----------
	popupLinkRect, popupSortRect, popupViewRect = RECT{}, RECT{}, RECT{}
	popupSelBtnRect, popupSelAllRect, popupSelCopyRect, popupSelDelRect = RECT{}, RECT{}, RECT{}, RECT{}
	popupSearchRect, popupClearRect, popupRenOkRect, popupRenCancelRect, popupRenBoxRect = RECT{}, RECT{}, RECT{}, RECT{}, RECT{}
	if popupRename.active() {
		lbl := "重命名"
		lw := textWidth(lbl, fontLabel) + sc(6)
		cv.drawText(lbl, g.pad+sc(2), 0, g.pad+lw+sc(4), g.header, fontLabel, colTextWhite, 150, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

		btnW := sc(50)
		popupRenCancelRect = RECT{w - g.pad - btnW, g.header/2 - sc(13), w - g.pad, g.header/2 + sc(13)}
		popupRenOkRect = RECT{popupRenCancelRect.Left - btnW - sc(6), g.header/2 - sc(13), popupRenCancelRect.Left - sc(6), g.header/2 + sc(13)}
		okBg := colBlueOn
		if popupHover == -8 {
			okBg = colBlueOnHover
		}
		cv.fillRound(float64(popupRenOkRect.Left), float64(popupRenOkRect.Top), float64(popupRenOkRect.Right), float64(popupRenOkRect.Bottom), float64(sc(8)), okBg)
		cv.drawText("确认", popupRenOkRect.Left, popupRenOkRect.Top, popupRenOkRect.Right, popupRenOkRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		cBg := argb(36, 255, 255, 255)
		if popupHover == -9 {
			cBg = colGlassHover
		}
		cv.fillRound(float64(popupRenCancelRect.Left), float64(popupRenCancelRect.Top), float64(popupRenCancelRect.Right), float64(popupRenCancelRect.Bottom), float64(sc(8)), cBg)
		cv.drawText("取消", popupRenCancelRect.Left, popupRenCancelRect.Top, popupRenCancelRect.Right, popupRenCancelRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		ibL := g.pad + lw + sc(8)
		ibR := popupRenOkRect.Left - sc(8)
		ibT, ibB := g.header/2-sc(13), g.header/2+sc(13)
		popupRenBoxRect = RECT{ibL, ibT, ibR, ibB}
		popupRename.draw(cv, ibL, ibT, ibR, ibB, popupCaretOn)
	} else if popupSelectMode || len(popupMulti) > 0 {
		// 多选模式顶栏：单手点选挑文件 + 一键全选 / 复制文件 / 删除 / 完成
		tx := g.pad + sc(4)
		title := popupTitleText()
		tw := min(textWidth(title, fontTitle), sc(110))
		cv.drawText(title, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

		selCnt := len(popupMulti)
		countStr := fmt.Sprintf("已选 %d 项（单击可挑着选）", selCnt)
		if selCnt == 0 {
			countStr = "多选模式：单击挑着选"
		}
		cw := textWidth(countStr, fontSmall)
		cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(14)+cw, g.header, fontSmall, colLinkAccent, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

		doneW := textWidth("完成", fontSmall) + sc(16)
		popupSelBtnRect = RECT{w - g.pad - doneW, g.header/2 - sc(12), w - g.pad, g.header/2 + sc(12)}
		dBg := argb(42, 255, 255, 255)
		if popupHover == -10 {
			dBg = colGlassHover
		}
		cv.fillRound(float64(popupSelBtnRect.Left), float64(popupSelBtnRect.Top), float64(popupSelBtnRect.Right), float64(popupSelBtnRect.Bottom), float64(sc(7)), dBg)
		cv.strokeRound(float64(popupSelBtnRect.Left)+0.5, float64(popupSelBtnRect.Top)+0.5, float64(popupSelBtnRect.Right)-0.5, float64(popupSelBtnRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassBorder)
		cv.drawText("完成", popupSelBtnRect.Left, popupSelBtnRect.Top, popupSelBtnRect.Right, popupSelBtnRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		curRight := popupSelBtnRect.Left - sc(6)
		if selCnt > 0 {
			delW := textWidth("删除", fontSmall) + sc(14)
			popupSelDelRect = RECT{curRight - delW, g.header/2 - sc(12), curRight, g.header/2 + sc(12)}
			delBg := argb(150, 210, 62, 72)
			if popupHover == -13 {
				delBg = argb(210, 232, 72, 82)
			}
			cv.fillRound(float64(popupSelDelRect.Left), float64(popupSelDelRect.Top), float64(popupSelDelRect.Right), float64(popupSelDelRect.Bottom), float64(sc(7)), delBg)
			cv.drawText("删除", popupSelDelRect.Left, popupSelDelRect.Top, popupSelDelRect.Right, popupSelDelRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			curRight = popupSelDelRect.Left - sc(6)

			copyLbl := fmt.Sprintf("复制 (%d)", selCnt)
			copyW := textWidth(copyLbl, fontSmall) + sc(16)
			popupSelCopyRect = RECT{curRight - copyW, g.header/2 - sc(12), curRight, g.header/2 + sc(12)}
			cBg := colBlueOn
			if popupHover == -12 {
				cBg = colBlueOnHover
			}
			cv.fillRound(float64(popupSelCopyRect.Left), float64(popupSelCopyRect.Top), float64(popupSelCopyRect.Right), float64(popupSelCopyRect.Bottom), float64(sc(7)), cBg)
			cv.drawText(copyLbl, popupSelCopyRect.Left, popupSelCopyRect.Top, popupSelCopyRect.Right, popupSelCopyRect.Bottom, fontSmall, colTextWhite, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
			curRight = popupSelCopyRect.Left - sc(6)
		}

		allLbl := "全选"
		if selCnt == len(popupItems) && len(popupItems) > 0 {
			allLbl = "全不选"
		}
		allW := textWidth(allLbl, fontSmall) + sc(14)
		popupSelAllRect = RECT{curRight - allW, g.header/2 - sc(12), curRight, g.header/2 + sc(12)}
		aBg := argb(26, 255, 255, 255)
		if popupHover == -11 {
			aBg = colGlassHover
		}
		cv.fillRound(float64(popupSelAllRect.Left), float64(popupSelAllRect.Top), float64(popupSelAllRect.Right), float64(popupSelAllRect.Bottom), float64(sc(7)), aBg)
		cv.strokeRound(float64(popupSelAllRect.Left)+0.5, float64(popupSelAllRect.Top)+0.5, float64(popupSelAllRect.Right)-0.5, float64(popupSelAllRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(allLbl, popupSelAllRect.Left, popupSelAllRect.Top, popupSelAllRect.Right, popupSelAllRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else {
		tx := g.pad + sc(4)

		title := popupTitleText()
		maxTW := sc(108)
		tw := min(textWidth(title, fontTitle), maxTW)
		cv.drawText(title, tx, 0, tx+tw+sc(4), g.header, fontTitle, colTextWhite, 160, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)

		countStr := fmt.Sprintf("%d 项", len(popupRawItems))
		if popupQuery != "" {
			countStr = fmt.Sprintf("%d / %d", len(popupItems), len(popupRawItems))
		}
		cw := textWidth(countStr, fontSmall)
		cv.drawText(countStr, tx+tw+sc(8), sc(2), tx+tw+sc(12)+cw, g.header, fontSmall, colTextSub, 135, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

		link := "打开 ›"
		lw := textWidth(link, fontSmall) + sc(12)
		popupLinkRect = RECT{w - g.pad - lw + sc(2), g.header/2 - sc(12), w - g.pad + sc(2), g.header/2 + sc(12)}
		if popupHover == -2 {
			cv.fillRound(float64(popupLinkRect.Left), float64(popupLinkRect.Top), float64(popupLinkRect.Right), float64(popupLinkRect.Bottom), float64(sc(7)), colGlassHover)
		}
		cv.drawText(link, popupLinkRect.Left, popupLinkRect.Top, popupLinkRect.Right, popupLinkRect.Bottom, fontSmall, colTextWhite, 135, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		sortLabel := "按时间 ↕"
		if cfg.SortMode == "name" {
			sortLabel = "按名称 ↕"
		}
		sw := textWidth(sortLabel, fontSmall) + sc(12)
		popupSortRect = RECT{popupLinkRect.Left - sw - sc(5), g.header/2 - sc(12), popupLinkRect.Left - sc(5), g.header/2 + sc(12)}
		sortBg := argb(26, 255, 255, 255)
		if popupHover == -3 {
			sortBg = colGlassHover
		}
		cv.fillRound(float64(popupSortRect.Left), float64(popupSortRect.Top), float64(popupSortRect.Right), float64(popupSortRect.Bottom), float64(sc(7)), sortBg)
		cv.strokeRound(float64(popupSortRect.Left)+0.5, float64(popupSortRect.Top)+0.5, float64(popupSortRect.Right)-0.5, float64(popupSortRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(sortLabel, popupSortRect.Left, popupSortRect.Top, popupSortRect.Right, popupSortRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		// 图标 / 列表视图一键切换胶囊
		viewLabel := "☰ 列表"
		if isListView() {
			viewLabel = "⊞ 图标"
		}
		vw := textWidth(viewLabel, fontSmall) + sc(12)
		popupViewRect = RECT{popupSortRect.Left - vw - sc(5), g.header/2 - sc(12), popupSortRect.Left - sc(5), g.header/2 + sc(12)}
		vBg := argb(26, 255, 255, 255)
		if popupHover == -7 {
			vBg = colGlassHover
		}
		cv.fillRound(float64(popupViewRect.Left), float64(popupViewRect.Top), float64(popupViewRect.Right), float64(popupViewRect.Bottom), float64(sc(7)), vBg)
		cv.strokeRound(float64(popupViewRect.Left)+0.5, float64(popupViewRect.Top)+0.5, float64(popupViewRect.Right)-0.5, float64(popupViewRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(viewLabel, popupViewRect.Left, popupViewRect.Top, popupViewRect.Right, popupViewRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		// 多选按钮：单手挑着选文件
		selLbl := "☑ 多选"
		selW := textWidth(selLbl, fontSmall) + sc(12)
		popupSelBtnRect = RECT{popupViewRect.Left - selW - sc(5), g.header/2 - sc(12), popupViewRect.Left - sc(5), g.header/2 + sc(12)}
		sBg := argb(26, 255, 255, 255)
		if popupHover == -10 {
			sBg = colGlassHover
		}
		cv.fillRound(float64(popupSelBtnRect.Left), float64(popupSelBtnRect.Top), float64(popupSelBtnRect.Right), float64(popupSelBtnRect.Bottom), float64(sc(7)), sBg)
		cv.strokeRound(float64(popupSelBtnRect.Left)+0.5, float64(popupSelBtnRect.Top)+0.5, float64(popupSelBtnRect.Right)-0.5, float64(popupSelBtnRect.Bottom)-0.5, float64(sc(7)), 1.0, colGlassHair)
		cv.drawText(selLbl, popupSelBtnRect.Left, popupSelBtnRect.Top, popupSelBtnRect.Right, popupSelBtnRect.Bottom, fontSmall, colTextWhite, 125, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

		// 搜索框
		sbLeft := tx + tw + sc(12) + cw
		sbRight := popupSelBtnRect.Left - sc(6)
		if sbRight-sbLeft >= sc(68) {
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
				cv.drawText("筛选（拼音首字母）", textL+sc(5), sbTop, textR, sbBot, fontSmall, argb(205, 242, 246, 255), 120, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
			}
		}
	}
	cv.fillRect(g.pad, g.header-1, w-g.pad, g.header, colGlassHair)

	// ---------- 文件网格 / 列表视图（稳重无缩放，支持空格快览） ----------
	viewTop := g.header
	viewBot := g.header + g.visRows*g.cellH
	cv.setClip(0, viewTop, w, viewBot)
	if len(popupItems) == 0 {
		msg := "此文件夹为空"
		if popupQuery != "" {
			msg = "没有找到匹配「" + popupQuery + "」的项目（按 Esc 清除）"
		}
		cv.drawText(msg, g.pad, viewTop, w-g.pad, h-g.pad, fontName, colTextSub, 140, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else if isListView() {
		T := sc(62)
		rh := popupListRowH()
		iconSz := float64(sc(24))
		scrollI := int32(popupScroll + 0.5)
		for i, it := range popupItems {
			y := g.header + int32(i)*rh - scrollI
			if y+rh < viewTop || y > viewBot {
				continue
			}
			isActive := popupActiveDir != "" && strings.EqualFold(it.Path, popupActiveDir)
			isMulti := popupMulti[strings.ToLower(it.Path)]
			if i == popupHover || i == popupSelected || isActive || isMulti || i == popupDown {
				bg := colGlassHover
				border := colGlassBorder
				if i == popupSelected {
					bg = colGlassSel
				}
				if isActive {
					bg = argb(76, 255, 255, 255)
					border = argb(195, 255, 255, 255)
				}
				if isMulti {
					bg = argb(84, 72, 162, 255)
					border = argb(225, 130, 200, 255)
				}
				if i == popupDown {
					bg = argb(112, 255, 255, 255)
					border = argb(235, 255, 255, 255)
				}
				cv.fillRound(float64(g.pad), float64(y+sc(2)), float64(w-g.pad-sc(4)), float64(y+rh-sc(2)), float64(sc(10)), bg)
				cv.strokeRound(float64(g.pad)+0.5, float64(y+sc(2))+0.5, float64(w-g.pad-sc(4))-0.5, float64(y+rh-sc(2))-0.5, float64(sc(10)), 1.0, border)
			}
			ix := float64(g.pad + sc(8))
			if popupSelectMode || len(popupMulti) > 0 {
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
		scrollI := int32(popupScroll + 0.5)
		for i, it := range popupItems {
			row, col := int32(i)/g.cols, int32(i)%g.cols
			x := g.pad + col*g.cellW
			y := g.header + row*g.cellH - scrollI
			if y+g.cellH < viewTop || y > viewBot {
				continue
			}
			isActive := popupActiveDir != "" && strings.EqualFold(it.Path, popupActiveDir)
			isMulti := popupMulti[strings.ToLower(it.Path)]
			if i == popupHover || i == popupSelected || isActive || isMulti || i == popupDown {
				bg := colGlassHover
				border := colGlassBorder
				if i == popupSelected {
					bg = colGlassSel
				}
				if isActive {
					bg = argb(76, 255, 255, 255)
					border = argb(195, 255, 255, 255)
				}
				if isMulti {
					bg = argb(84, 72, 162, 255)
					border = argb(225, 130, 200, 255)
				}
				if i == popupDown {
					bg = argb(112, 255, 255, 255)
					border = argb(235, 255, 255, 255)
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
			if isMulti {
				drawMultiCheckBadge(cv, float64(x+g.cellW-sc(16)), float64(y+sc(16)))
			} else if popupSelectMode {
				drawUncheckedBadge(cv, float64(x+g.cellW-sc(16)), float64(y+sc(16)))
			}
			cv.drawText(it.Name, x+sc(6), iy+T+sc(5), x+g.cellW-sc(6), y+g.cellH-sc(4), fontName, colTextWhite, 165,
				DT_CENTER|DT_WORDBREAK|DT_EDITCONTROL|DT_END_ELLIPSIS)
		}
	}
	if popupBoxActive {
		drawSelectionBox(cv, popupBoxX0, popupBoxY0, popupBoxX1, popupBoxY1)
	}
	cv.resetClip()

	if ms := maxScroll(); ms > 0 {
		view := float64(g.visRows * g.cellH)
		total := view + ms
		track := view - float64(sc(20))
		th := math.Max(track*view/total, float64(sc(32)))
		ty := float64(g.header+sc(10)) + (track-th)*popupScroll/ms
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
