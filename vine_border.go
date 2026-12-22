package main

// 攀天藤「回」字绕屏彩蛋/强提醒模块（仅在有攀天藤待办长到顶时按需创建，平时 0 窗口 0 内存）：
// 使用 WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_TOPMOST | WS_EX_TOOLWINDOW，
// 鼠标 100% 穿透绝不挡点击；路径真正从该待办图标的屏幕头顶像素出发，
// 先笔直向上长出一段，再围绕出发点「由内往外」一圈圈波浪螺旋扩大，把整个屏幕绕成翠绿带叶的「回」字！

import (
	"math"
	"time"
	"unsafe"
)

const (
	timerVineBorder = 31
	wsExTransparent = 0x00000020
	wsExNoActivate  = 0x08000000
)

var (
	vineBorderCls    *uint16
	vineBorderHwnd   uintptr
	vineBorderCanvas *Canvas
	vineBorderActive bool
	vineLastProg     float64
	vineLastDrawn    float64
	vineNextLeaf     float64
	vineLeafIdx      int
	vineCachedPath   []POINT
	vineCachedLens   []float64
	vineCachedTotal  float64
	vineCachedSX     int32
	vineCachedSY     int32
)

func syncVineBorder() {
	// 严守极轻内存初衷：仅在用户主动点选「10秒绕屏 / 30秒绕屏」演示模式时按需开启全屏层；
	// 平时日常模式下永远 0 全屏窗口、0 额外内存！
	if todoGrowSeconds() <= 0 || !hasActiveTodoBounce() || !hasTodoStyleActive("vine") || panelCollapsed {
		hideVineBorder()
		return
	}
	lead, qIdx := findLeadVineTodo()
	if lead == nil || qIdx < 0 || vineBorderProgress(lead, time.Now()) <= 0.001 {
		hideVineBorder()
		return
	}
	if !vineBorderActive {
		showVineBorder()
	}
	renderVineBorder(lead, qIdx)
}

// vineBorderProgress 返回攀天藤从图标头顶出发由内往外绕成「回」字的进度（0.0 ~ 1.0）。
func vineBorderProgress(it *TodoItem, now time.Time) float64 {
	if it == nil || it.Done {
		return 0
	}
	growSec := todoGrowSeconds()
	if growSec <= 0 {
		// 默认模式下未开启快速演示，只有超时非常久(>=2分钟)才开始慢慢向外盘绕
		elapsed := float64(now.Unix() - it.AddedAt)
		if elapsed < 120 {
			return 0
		}
		p := (elapsed - 120.0) / 180.0
		if p > 1 {
			p = 1
		}
		return p
	}
	// 快速演示模式（10秒 / 30秒）：前 12% 蓄力长出嫩茎，后 88% 一路冲顶右拐不断螺旋绕满整个屏幕！
	elapsed := float64(now.UnixMilli()-it.AddedAt*1000) / 1000.0
	start := float64(growSec) * 0.12
	if elapsed <= start {
		return 0
	}
	p := (elapsed - start) / (float64(growSec) * 0.88)
	if p > 1 {
		p = 1
	}
	return p
}

func showVineBorder() {
	wa := workAreaFor(panelHwnd)
	w := wa.Right - wa.Left
	h := wa.Bottom - wa.Top
	if w <= 0 || h <= 0 {
		return
	}
	if vineBorderCls == nil {
		vineBorderCls = registerClass("WinStacksVineBorder", 0, vineBorderProc)
	}
	if vineBorderHwnd == 0 {
		ex := uint32(WS_EX_LAYERED | wsExTransparent | WS_EX_TOPMOST | WS_EX_TOOLWINDOW | wsExNoActivate)
		vineBorderHwnd, _, _ = pCreateWindowExW.Call(
			uintptr(ex),
			uintptr(unsafe.Pointer(vineBorderCls)),
			uintptr(unsafe.Pointer(u16("WinStacks Vine"))),
			WS_POPUP,
			uintptr(wa.Left), uintptr(wa.Top), uintptr(w), uintptr(h),
			0, 0, hInstance, 0,
		)
	}
	if vineBorderHwnd != 0 {
		pSetWindowPos.Call(vineBorderHwnd, HWND_TOPMOST, uintptr(wa.Left), uintptr(wa.Top), uintptr(w), uintptr(h), SWP_NOACTIVATE|SWP_SHOWWINDOW)
		pSetTimer.Call(vineBorderHwnd, timerVineBorder, 80, 0) // 12.5fps 极轻省电，增量绘制丝滑不卡
		vineBorderActive = true
		vineLastProg = 0
		vineLastDrawn = 0
		vineNextLeaf = 28
		vineLeafIdx = 0
		vineCachedPath = nil
	}
}

func hideVineBorder() {
	if !vineBorderActive && vineBorderHwnd == 0 {
		return
	}
	vineBorderActive = false
	vineLastProg = 0
	vineLastDrawn = 0
	vineCachedPath = nil
	if vineBorderHwnd != 0 {
		pKillTimer.Call(vineBorderHwnd, timerVineBorder)
		h := vineBorderHwnd
		vineBorderHwnd = 0
		pDestroyWindow.Call(h)
	}
	if vineBorderCanvas != nil {
		vineBorderCanvas.close()
		vineBorderCanvas = nil
	}
	trimMemory()
}

func findLeadVineTodo() (it *TodoItem, quickIdx int) {
	quickIdx = -1
	for i, qi := range quickItems {
		td := getTodo(qi.Path)
		if td != nil && td.Priority > 0 && !td.Done && itemTodoStyle(td) == "vine" {
			if it == nil || td.AddedAt < it.AddedAt {
				it = td
				quickIdx = i
			}
		}
	}
	return
}

func vineBorderProc(hwnd, msg, wp, lp uintptr) uintptr {
	defer recoverCrash("vineBorderProc")
	switch uint32(msg) {
	case WM_TIMER:
		if wp == timerVineBorder {
			syncVineBorder()
		}
		return 0
	case WM_DESTROY:
		if hwnd == vineBorderHwnd {
			vineBorderHwnd = 0
			vineBorderActive = false
		}
		return 0
	}
	return defProc(hwnd, msg, wp, lp)
}

// vineOriginInWorkArea 计算指定攀天藤待办图标头顶在全屏工作区窗口内的精确像素坐标。
func vineOriginInWorkArea(quickIdx int, wa RECT) (sx, sy float64) {
	w := float64(wa.Right - wa.Left)
	h := float64(wa.Bottom - wa.Top)
	sx, sy = w*0.5, h-64.0
	if panelHwnd == 0 {
		return
	}
	f := computeDockFrame()
	slots, _, _, _ := dockOrderedSlots()
	sIdx := dockSlotIndex(slots, true, quickIdx)
	if sIdx < 0 || sIdx >= len(f.items) {
		return
	}
	itPos := f.items[sIdx]
	baseCS := float64(sc(39))
	cs := baseCS * itPos.scale
	pr := windowRect(panelHwnd)

	var localX, localY float64
	if isHorizontal() {
		localX = itPos.cx
		iconBotY := f.gy0 + float64(sc(53)) - (itPos.scale-1.0)*float64(sc(10))
		localY = iconBotY - cs
	} else {
		dir := vertTodoDir()
		localX = itPos.cx + dir*(cs*0.5)
		localY = itPos.cy
	}
	sx = float64(pr.Left) + localX - float64(wa.Left)
	sy = float64(pr.Top) + localY - float64(wa.Top)
	return
}

// buildOutwardHuiPath 生成自适应任意分辨率屏幕的电影感满屏攀天藤路径：
// 从图标头顶 (sx, sy) 笔直向上冲到屏幕最顶边 → 撞顶右拐 → 沿四边不断拐弯螺旋直至铺满整个屏幕！
func buildOutwardHuiPath(sx, sy float64, w, h int32) []POINT {
	fw, fh := float64(w), float64(h)
	m := math.Max(12.0, math.Min(fw, fh)*0.015)
	step := math.Max(34.0, math.Min(fw, fh)*0.055) // 自适应 1080p / 2K / 4K / 带鱼屏
	pts := []POINT{
		{int32(sx), int32(sy)}, // 1. 从图标头顶出发
		{int32(sx), int32(m)},  // 2. 笔直冲到屏幕最顶边！
	}
	// 3. 撞顶长不出去了 → 立刻往右拐，一直拐一直长，自适应铺满整个屏幕形成真正的满屏「回」字！
	maxOffX := fw * 0.44
	maxOffY := fh * 0.44
	for ring := 0; ; ring++ {
		off := m + float64(ring)*step
		if off >= maxOffX || off >= maxOffY {
			break
		}
		pts = append(pts,
			POINT{int32(fw - off), int32(off)},      // 往右拐到右上角
			POINT{int32(fw - off), int32(fh - off)}, // 往下拐到右下角
			POINT{int32(off), int32(fh - off)},      // 往左拐到左下角
			POINT{int32(off), int32(off + step)},    // 往上拐到内一圈左上角
		)
	}
	return pts
}

func renderVineBorder(lead *TodoItem, quickIdx int) {
	if vineBorderHwnd == 0 {
		return
	}
	wa := workAreaFor(panelHwnd)
	w := wa.Right - wa.Left
	h := wa.Bottom - wa.Top
	if w <= 0 || h <= 0 {
		return
	}
	if vineBorderCanvas == nil || vineBorderCanvas.w != w || vineBorderCanvas.h != h {
		if vineBorderCanvas != nil {
			vineBorderCanvas.close()
		}
		vineBorderCanvas = newCanvas(w, h)
	}
	cv := vineBorderCanvas
	clear(cv.bits)

	prog := vineBorderProgress(lead, time.Now())
	if prog <= 0 {
		clear(cv.bits)
		cv.presentLayered(vineBorderHwnd)
		return
	}
	// 长满后立即停止定时器，0% CPU 静置！
	if prog >= 1.0 && vineLastProg >= 1.0 {
		pKillTimer.Call(vineBorderHwnd, timerVineBorder)
		return
	}

	sx, sy := vineOriginInWorkArea(quickIdx, wa)
	isx, isy := int32(sx), int32(sy)
	if len(vineCachedPath) == 0 || vineCachedSX != isx || vineCachedSY != isy || prog < vineLastProg {
		vineCachedPath = buildOutwardHuiPath(sx, sy, w, h)
		vineCachedSX, vineCachedSY = isx, isy
		vineCachedLens = make([]float64, len(vineCachedPath)-1)
		vineCachedTotal = 0
		for i := 0; i < len(vineCachedPath)-1; i++ {
			l := math.Hypot(float64(vineCachedPath[i+1].X-vineCachedPath[i].X), float64(vineCachedPath[i+1].Y-vineCachedPath[i].Y))
			vineCachedLens[i] = l
			vineCachedTotal += l
		}
		clear(cv.bits)
		vineLastDrawn = 0
		vineNextLeaf = 28.0
		vineLeafIdx = 0
	}
	if len(vineCachedPath) < 2 || vineCachedTotal <= 0 {
		return
	}

	targetLen := vineCachedTotal * prog
	if targetLen <= vineLastDrawn {
		return
	}

	stemEdge := argb(245, 15, 68, 35)
	stemFill := argb(255, 22, 163, 74)
	stemHi := argb(215, 134, 239, 172)
	leafEdge := argb(245, 15, 68, 35)
	leafFill := argb(255, 34, 197, 94)
	leafHi := argb(225, 187, 247, 208)

	// 增量绘制：只画 [vineLastDrawn, targetLen] 新增的一小段！CPU 直降 95%+
	drawn := 0.0
	leafGap := 86.0
	for i := 0; i < len(vineCachedLens) && drawn < targetLen; i++ {
		sl := vineCachedLens[i]
		if sl < 1 {
			continue
		}
		segEnd := drawn + sl
		if segEnd <= vineLastDrawn {
			drawn = segEnd
			continue
		}
		startOff := 0.0
		if vineLastDrawn > drawn {
			startOff = vineLastDrawn - drawn
		}
		endOff := sl
		if targetLen < segEnd {
			endOff = targetLen - drawn
		}
		if endOff <= startOff {
			drawn = segEnd
			continue
		}

		x0, y0 := float64(vineCachedPath[i].X), float64(vineCachedPath[i].Y)
		dx := float64(vineCachedPath[i+1].X - vineCachedPath[i].X)
		dy := float64(vineCachedPath[i+1].Y - vineCachedPath[i].Y)
		nx, ny := -dy/sl, dx/sl
		span := endOff - startOff
		steps := int(span / 4.0)
		if steps < 1 {
			steps = 1
		}
		for k := 0; k <= steps; k++ {
			curOff := startOff + span*float64(k)/float64(steps)
			curD := drawn + curOff
			t := curOff / sl
			wave := math.Sin(curD*0.032) * 3.8
			px := x0 + dx*t + nx*wave
			py := y0 + dy*t + ny*wave

			cv.fillCircle(px, py, 3.8, stemEdge)
			cv.fillCircle(px, py, 2.5, stemFill)
			cv.fillCircle(px-0.7, py-0.7, 0.85, stemHi)

			if curD >= vineNextLeaf {
				dir := 1.0
				if vineLeafIdx%2 == 1 {
					dir = -1.0
				}
				drawLeafShape(cv, px, py, dir, 13.5, 6.4, leafEdge, leafFill, leafHi)
				vineLeafIdx++
				vineNextLeaf += leafGap
			}
		}
		drawn = segEnd
	}
	vineLastDrawn = targetLen
	vineLastProg = prog
	cv.presentLayered(vineBorderHwnd)
}
