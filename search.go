package main

// 全局一键秒搜弹窗（Spotlight 风格，默认 Alt + Space / 回退 Win + Alt + S）：
// 呼出时瞬时汇总全部分类叠放、快捷启动应用与外部映射文件夹，支持中文拼音首字母与子串智能排序，
// Enter 直达打开、Ctrl+Enter 资源管理器定位、关窗立刻释放全部画布与索引（后台 0 内存残留）。

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unsafe"
)

const (
	timerSearchCaret = 51
	timerSearchAnim  = 52
)

type searchEntry struct {
	item     StackItem
	source   string // 来源标签：快捷栏 / 应用 / 文件夹 / 文档 / 映射目录名
	priority int    // 排序权重：快捷栏 > 应用 > 其余
}

var (
	searchHwnd          uintptr
	searchSurf          GlassSurface
	searchBackdrop      *BackdropSample
	searchVisible       bool
	searchTransitioning bool
	searchEntries       []searchEntry
	searchResults       []searchEntry
	searchQuery         string
	searchSelected      int
	searchHover         = -1
	searchScroll        float64
	searchTarget        float64
	searchAnimOn        bool
	searchCaretOn       bool
	searchTracking      bool
	searchClearRect     RECT
	searchWinW          int32
	searchWinH          int32
)

func createSearch() {
	cls := registerClass("WinStacksSearch", 0, searchProc)
	searchHwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_TOPMOST|WS_EX_LAYERED,
		uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("全局秒搜 - 桌面叠放"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInstance, 0)
	applySearchTheme()
}

func applySearchTheme() {
	if searchHwnd == 0 {
		return
	}
	applyBackdrop(searchHwnd, accentDisabled, 0, false)
	if searchVisible {
		renderSearch()
	}
}

func toggleSearch() {
	if searchVisible {
		hideSearch()
		return
	}
	showSearch()
}

func buildSearchIndex() []searchEntry {
	seen := map[string]bool{}
	out := make([]searchEntry, 0, 128)
	// 1. 快捷启动区（最高权重）
	for _, it := range quickItems {
		k := strings.ToLower(it.Path)
		if seen[k] {
			continue
		}
		seen[k] = true
		if it.SearchKey == "" {
			it.SearchKey = strings.ToLower(it.Name) + " " + pinyinInitials(it.Name)
		}
		out = append(out, searchEntry{item: it, source: "快捷栏", priority: 30})
	}
	// 2. 全部叠放与映射目录（映射目录按需即时刷新，确保刚下载的文件也能 0 延迟搜到）
	for _, st := range visible {
		if st.Mapped && exists(st.Dir) {
			st.Items = listItems(st.Dir)
		}
		prio := 10
		if st.Name == catApps {
			prio = 22
		} else if st.Mapped {
			prio = 16
		}
		for _, it := range st.Items {
			k := strings.ToLower(it.Path)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, searchEntry{item: it, source: st.Name, priority: prio})
		}
	}
	return out
}

func rebuildSearchResults() {
	q := strings.ToLower(strings.TrimSpace(searchQuery))
	type scored struct {
		e     searchEntry
		score int
	}
	matched := make([]scored, 0, len(searchEntries))
	for _, e := range searchEntries {
		if q == "" {
			// 空输入时优先展示快捷应用与最近修改的高频项目
			matched = append(matched, scored{e: e, score: e.priority})
			continue
		}
		lname := strings.ToLower(e.item.Name)
		sc := 0
		switch {
		case strings.HasPrefix(lname, q):
			sc = 100 + e.priority
		case strings.Contains(lname, q):
			sc = 70 + e.priority
		case strings.Contains(e.item.SearchKey, q):
			sc = 45 + e.priority
		default:
			continue
		}
		matched = append(matched, scored{e: e, score: sc})
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].score != matched[j].score {
			return matched[i].score > matched[j].score
		}
		return matched[i].e.item.ModTime.After(matched[j].e.item.ModTime)
	})
	limit := min(len(matched), 60)
	res := make([]searchEntry, limit)
	for i := 0; i < limit; i++ {
		res[i] = matched[i].e
	}
	searchResults = res
	if len(searchResults) == 0 {
		searchSelected = -1
	} else if searchSelected < 0 || searchSelected >= len(searchResults) {
		searchSelected = 0
	}
}

func searchRowH() int32   { return sc(44) }
func searchBarH() int32   { return sc(58) }
func searchFootH() int32  { return sc(28) }
func searchMaxVis() int32 { return 7 }

func searchMaxScroll() float64 {
	vis := int32(min(len(searchResults), int(searchMaxVis())))
	if int32(len(searchResults)) <= vis {
		return 0
	}
	return float64((int32(len(searchResults)) - vis) * searchRowH())
}

func requestVisibleSearchThumbs() {
	if !searchVisible || len(searchResults) == 0 {
		return
	}
	T := sc(62)
	sr := max(int32(searchTarget)/searchRowH()-1, 0)
	end := min(int(sr+searchMaxVis()+3), len(searchResults))
	reqs := make([]thumbReq, 0, end-int(sr)+4)
	for i := int(sr); i < end; i++ {
		it := &searchResults[i].item
		reqs = append(reqs, thumbReq{key: thumbKey(it, T), path: it.Path, size: T})
	}
	requestThumbs(reqs)
}

func resetSearchCaret() {
	searchCaretOn = true
	if searchHwnd != 0 && searchVisible {
		pKillTimer.Call(searchHwnd, timerSearchCaret)
		pSetTimer.Call(searchHwnd, timerSearchCaret, 530, 0)
	}
}

func stopSearchAnim() {
	if searchAnimOn {
		searchAnimOn = false
		pKillTimer.Call(searchHwnd, timerSearchAnim)
	}
}

func startSearchAnim() {
	if !searchAnimOn && searchHwnd != 0 {
		searchAnimOn = true
		pSetTimer.Call(searchHwnd, timerSearchAnim, 16, 0)
	}
}

func showSearch() {
	if searchHwnd == 0 {
		return
	}
	hidePopup()
	searchEntries = buildSearchIndex()
	searchQuery = ""
	searchSelected = 0
	searchHover = -1
	searchScroll, searchTarget = 0, 0
	stopSearchAnim()
	rebuildSearchResults()

	// 在当前鼠标所在显示器的中上 1/3 黄金位置居中弹出，固定最大高度避免打字时窗口频繁缩放抓背景
	cur := cursorPos()
	wa := workAreaAt(cur.X, cur.Y)
	w := sc(580)
	h := searchBarH() + searchMaxVis()*searchRowH() + searchFootH() + sc(10)
	if maxH := wa.Bottom - wa.Top - sc(40); h > maxH {
		h = maxH
	}
	x := wa.Left + (wa.Right-wa.Left-w)/2
	y := wa.Top + (wa.Bottom-wa.Top-h)/3
	if y < wa.Top+sc(24) {
		y = wa.Top + sc(24)
	}
	searchWinW, searchWinH = w, h

	searchTransitioning = true
	if searchVisible {
		pShowWindow.Call(searchHwnd, SW_HIDE)
	}
	searchBackdrop = captureBackdrop(x, y, w, h)
	searchVisible = true
	resetSearchCaret()
	pSetWindowPos.Call(searchHwnd, HWND_TOPMOST, uintptr(x), uintptr(y), uintptr(w), uintptr(h), SWP_NOACTIVATE)
	renderSearch()
	pShowWindow.Call(searchHwnd, SW_SHOWNORMAL)
	forceForeground(searchHwnd)
	searchTransitioning = false
	requestVisibleSearchThumbs()
}

func hideSearch() {
	if !searchVisible {
		return
	}
	stopSearchAnim()
	pKillTimer.Call(searchHwnd, timerSearchCaret)
	searchVisible = false
	searchCaretOn = false
	searchQuery = ""
	searchEntries = nil
	searchResults = nil
	searchBackdrop = nil
	pShowWindow.Call(searchHwnd, SW_HIDE)
	searchSurf.release()
	trimThumbCache(160)
	releaseTextSurf()
	trimMemory()
}

func searchOpenSelected(reveal bool) {
	if searchSelected < 0 || searchSelected >= len(searchResults) {
		return
	}
	p := searchResults[searchSelected].item.Path
	hideSearch()
	if reveal {
		shellOpen("explorer.exe", `/select,"`+p+`"`)
	} else {
		triggerStackLaunchFeedback(nil, p)
		shellOpen(p, "")
	}
}

func searchEnsureSelectedVisible() {
	if searchSelected < 0 {
		return
	}
	rh := searchRowH()
	top := float64(int32(searchSelected) * rh)
	bot := top + float64(rh)
	viewH := float64(searchWinH - searchBarH() - searchFootH() - sc(10))
	if top < searchTarget {
		searchTarget = top
		startSearchAnim()
	} else if bot > searchTarget+viewH {
		searchTarget = bot - viewH
		startSearchAnim()
	}
	requestVisibleSearchThumbs()
}

func searchHit(x, y int32) int {
	if searchQuery != "" && inRect(searchClearRect, x, y) {
		return -2
	}
	listT := searchBarH() + sc(4)
	listB := searchWinH - searchFootH() - sc(4)
	if y < listT || y >= listB || x < sc(12) || x >= searchWinW-sc(12) {
		return -1
	}
	row := (y - listT + int32(searchScroll+0.5)) / searchRowH()
	i := int(row)
	if i >= 0 && i < len(searchResults) {
		return i
	}
	return -1
}

func stepSearchAnim() bool {
	diff := searchTarget - searchScroll
	if math.Abs(diff) < 0.7 {
		searchScroll = searchTarget
		return false
	}
	searchScroll += diff * 0.30
	return true
}

func searchProc(hwnd, msg, wp, lp uintptr) uintptr {
	defer recoverCrash("searchProc")
	switch uint32(msg) {
	case WM_PAINT:
		var ps PAINTSTRUCT
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_ACTIVATE:
		if wp&0xFFFF == 0 && !searchTransitioning {
			hideSearch()
		}
	case WM_TIMER:
		if wp == timerSearchAnim {
			if !stepSearchAnim() {
				stopSearchAnim()
			}
			renderSearch()
			return 0
		}
		if wp == timerSearchCaret {
			searchCaretOn = !searchCaretOn
			renderSearch()
			return 0
		}
	case WM_CHAR:
		ch := rune(wp)
		if ch == 22 { // Ctrl+V
			clip := strings.ReplaceAll(strings.ReplaceAll(readTextFromClipboard(), "\r", ""), "\n", "")
			if clip != "" {
				rs := append([]rune(searchQuery), []rune(clip)...)
				if len(rs) > 32 {
					rs = rs[:32]
				}
				searchQuery = string(rs)
				searchScroll, searchTarget = 0, 0
				stopSearchAnim()
				resetSearchCaret()
				rebuildSearchResults()
				renderSearch()
				requestVisibleSearchThumbs()
			}
			return 0
		}
		if ch >= 32 && ch != 127 {
			if len([]rune(searchQuery)) < 32 {
				searchQuery += string(ch)
				searchScroll, searchTarget = 0, 0
				stopSearchAnim()
				resetSearchCaret()
				rebuildSearchResults()
				renderSearch()
				requestVisibleSearchThumbs()
			}
		}
		return 0
	case WM_KEYDOWN:
		switch wp {
		case VK_ESCAPE:
			if searchQuery != "" {
				searchQuery = ""
				searchScroll, searchTarget = 0, 0
				resetSearchCaret()
				rebuildSearchResults()
				renderSearch()
				requestVisibleSearchThumbs()
			} else {
				hideSearch()
			}
		case VK_BACK:
			if searchQuery != "" {
				rs := []rune(searchQuery)
				searchQuery = string(rs[:len(rs)-1])
				searchScroll, searchTarget = 0, 0
				resetSearchCaret()
				rebuildSearchResults()
				renderSearch()
				requestVisibleSearchThumbs()
			}
		case VK_RETURN:
			searchOpenSelected(isCtrlDown())
		case VK_DOWN:
			if len(searchResults) > 0 {
				searchSelected = min(searchSelected+1, len(searchResults)-1)
				searchEnsureSelectedVisible()
				renderSearch()
			}
		case VK_UP:
			if searchSelected > 0 {
				searchSelected--
				searchEnsureSelectedVisible()
				renderSearch()
			}
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if !searchTracking {
			tme := TRACKMOUSEEVENT{DwFlags: TME_LEAVE, HwndTrack: hwnd}
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			searchTracking = true
		}
		if h := searchHit(x, y); h != searchHover {
			searchHover = h
			if h >= 0 {
				searchSelected = h
			}
			renderSearch()
		}
		return 0
	case WM_MOUSELEAVE:
		searchTracking = false
		if searchHover != -1 {
			searchHover = -1
			renderSearch()
		}
		return 0
	case WM_LBUTTONUP:
		x, y := lparamXY(lp)
		h := searchHit(x, y)
		if h == -2 {
			searchQuery = ""
			searchScroll, searchTarget = 0, 0
			resetSearchCaret()
			rebuildSearchResults()
			renderSearch()
			requestVisibleSearchThumbs()
		} else if h >= 0 && h < len(searchResults) {
			searchSelected = h
			searchOpenSelected(isCtrlDown())
		}
		return 0
	case WM_RBUTTONUP:
		x, y := lparamXY(lp)
		if h := searchHit(x, y); h >= 0 && h < len(searchResults) {
			searchSelected = h
			searchOpenSelected(true) // 右键直接定位所在文件夹
		}
		return 0
	case WM_MOUSEWHEEL:
		delta := int32(int16(wp >> 16))
		searchTarget -= float64(delta) * float64(searchRowH()*3) / 180.0
		ms := searchMaxScroll()
		if searchTarget < 0 {
			searchTarget = 0
		} else if searchTarget > ms {
			searchTarget = ms
		}
		startSearchAnim()
		requestVisibleSearchThumbs()
		return 0
	case WM_DESTROY:
		searchSurf.release()
		searchBackdrop = nil
	}
	return defProc(hwnd, msg, wp, lp)
}

func renderSearch() {
	if searchHwnd == 0 || !searchVisible {
		return
	}
	w, h := searchWinW, searchWinH
	isDark := cfg.Theme == "frosted"
	effBlur := cfg.GlassBlur
	if effBlur < 28 {
		effBlur = 28 // 全局搜索窗保底轻度柔焦，在网页/文档窗口正中央始终清晰易读
	}
	cv := searchSurf.prepare(w, h, float64(sc(24)), min(cfg.GlassOpacity+18, 100), effBlur, isDark, false, searchBackdrop)
	if cv == nil {
		return
	}

	barH := searchBarH()
	pad := sc(18)

	// 顶部搜索输入栏
	cv.drawSearchIcon(float64(pad+sc(10)), float64(barH/2-sc(1)), float64(sc(6)), argb(235, 255, 255, 255))
	textL := pad + sc(28)
	textR := w - pad
	searchClearRect = RECT{}
	if searchQuery != "" {
		searchClearRect = RECT{w - pad - sc(26), barH/2 - sc(13), w - pad, barH/2 + sc(13)}
		textR = searchClearRect.Left - sc(6)
		if searchHover == -2 {
			cv.fillRound(float64(searchClearRect.Left), float64(searchClearRect.Top), float64(searchClearRect.Right), float64(searchClearRect.Bottom), float64(sc(7)), colGlassHover)
		}
		cv.drawText("×", searchClearRect.Left, searchClearRect.Top, searchClearRect.Right, searchClearRect.Bottom, fontTitle, colTextWhite, 130, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		cv.drawText(searchQuery, textL, 0, textR, barH, fontTitle, colTextWhite, 150, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		if searchCaretOn {
			cx := min(textL+textWidth(searchQuery, fontTitle)+sc(2), textR-sc(2))
			cv.fillRect(cx, barH/2-sc(10), cx+max(sc(2), 2), barH/2+sc(10), argb(248, 255, 255, 255))
		}
	} else {
		if searchCaretOn {
			cv.fillRect(textL, barH/2-sc(10), textL+max(sc(2), 2), barH/2+sc(10), argb(240, 255, 255, 255))
		}
		cv.drawText("全局秒搜软件、文件与映射目录（支持拼音首字母）", textL+sc(6), 0, textR, barH, fontTitle, argb(185, 238, 244, 255), 125, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
	}
	cv.fillRect(pad, barH-1, w-pad, barH, colGlassHair)

	// 结果列表区
	listT := barH + sc(4)
	listB := h - searchFootH() - sc(4)
	cv.setClip(0, listT, w, listB)
	if len(searchResults) == 0 {
		msg := "没有找到匹配「" + searchQuery + "」的应用或文件"
		if searchQuery == "" {
			msg = "当前暂无可检索项目"
		}
		cv.drawText(msg, pad, listT, w-pad, listB, fontName, colTextSub, 135, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else {
		T := sc(62)
		rh := searchRowH()
		iconSz := float64(sc(28))
		scrollI := int32(searchScroll + 0.5)
		for i, res := range searchResults {
			y := listT + int32(i)*rh - scrollI
			if y+rh < listT || y > listB {
				continue
			}
			if i == searchSelected || i == searchHover {
				bg := colGlassHover
				border := colGlassBorder
				if i == searchSelected {
					bg = argb(76, 255, 255, 255)
					border = argb(180, 255, 255, 255)
				}
				cv.fillRound(float64(sc(12)), float64(y+sc(2)), float64(w-sc(16)), float64(y+rh-sc(2)), float64(sc(11)), bg)
				cv.strokeRound(float64(sc(12))+0.5, float64(y+sc(2))+0.5, float64(w-sc(16))-0.5, float64(y+rh-sc(2))-0.5, float64(sc(11)), 1.0, border)
			}
			ix := float64(sc(22))
			iy := float64(y) + (float64(rh)-iconSz)*0.5
			if t := getThumbCached(&res.item, T); t != nil {
				rad := float64(0)
				if t.opaque {
					rad = float64(sc(6))
				}
				cv.drawThumbFloat(t, ix, iy, iconSz, rad)
			} else {
				cv.fillRound(ix+2, iy+2, ix+iconSz-2, iy+iconSz-2, float64(sc(6)), argb(42, 255, 255, 255))
			}

			// 右侧来源胶囊（快捷栏 / 应用 / 文档 / 映射目录）
			badgeW := textWidth(res.source, fontSmall) + sc(14)
			bx1 := w - sc(24)
			bx0 := bx1 - badgeW
			by0 := y + (rh-sc(20))/2
			by1 := by0 + sc(20)
			cv.fillRound(float64(bx0), float64(by0), float64(bx1), float64(by1), float64(sc(8)), argb(38, 255, 255, 255))
			cv.drawText(res.source, bx0, by0, bx1, by1, fontSmall, colTextSub, 110, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

			cv.drawText(res.item.Name, sc(60), y, bx0-sc(10), y+rh, fontLabel, colTextWhite, 150, DT_LEFT|DT_VCENTER|DT_SINGLELINE|DT_END_ELLIPSIS)
		}
	}
	cv.resetClip()

	if ms := searchMaxScroll(); ms > 0 {
		trackT := float64(listT + sc(6))
		trackH := float64(listB - listT - sc(12))
		thumbH := math.Max(float64(sc(32)), trackH*trackH/(trackH+ms))
		thumbY := trackT + (trackH-thumbH)*(searchScroll/ms)
		cv.fillRound(float64(w-sc(9)), thumbY, float64(w-sc(5)), thumbY+thumbH, float64(sc(2)), colScrollBar)
	}

	// 底部快捷键提示条
	footT := h - searchFootH()
	cv.fillRect(pad, footT, w-pad, footT+1, colGlassHair)
	footText := fmt.Sprintf("共 %d 项  ·  Enter 打开  ·  Ctrl+Enter / 右键 定位  ·  Esc 关闭", len(searchResults))
	cv.drawText(footText, pad, footT+sc(2), w-pad, h-sc(3), fontSmall, colTextSub, 120, DT_CENTER|DT_VCENTER|DT_SINGLELINE)

	cv.presentLayered(searchHwnd)
}
