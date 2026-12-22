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
)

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

func syncVineBorder() {
	if !hasActiveTodoBounce() || !hasTodoStyleActive("vine") || panelCollapsed {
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
	// 快速演示模式（10秒 / 30秒）：前 20% 蓄力长出嫩茎，后 80% 由内往外一路螺旋绕满全屏！
	elapsed := float64(now.UnixMilli()-it.AddedAt*1000) / 1000.0
	start := float64(growSec) * 0.20
	if elapsed <= start {
		return 0
	}
	p := (elapsed - start) / (float64(growSec) * 0.80)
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
		pSetTimer.Call(vineBorderHwnd, timerVineBorder, 40, 0) // 25fps 流畅省电
		vineBorderActive = true
	}
}

func hideVineBorder() {
	if !vineBorderActive && vineBorderHwnd == 0 {
		return
	}
	vineBorderActive = false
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

// buildOutwardHuiPath 生成真正从图标头顶 (sx, sy) 出发、「由内往外」顺时针螺旋展开的「回」字路径！
func buildOutwardHuiPath(sx, sy float64, w, h int32) []POINT {
	fw, fh := float64(w), float64(h)
	// 从图标头顶直接向上长出一截嫩藤连接到第一圈中心
	midX := sx
	midY := sy - 90.0
	if midY < 80 {
		midY = fh * 0.45
	}
	pts := []POINT{
		{int32(sx), int32(sy)},
		{int32(midX), int32(midY)},
	}
	// 由内往外 4 圈逐步扩张矩形，直至铺满屏幕边缘（真正的「回」字螺旋）
	minEdge := 16.0
	cx, cy := fw*0.5, fh*0.5
	const rings = 4
	for r := 1; r <= rings; r++ {
		t := float64(r) / float64(rings)
		// 每一圈的上下左右边界由中心 (cx, cy) 均匀向外扩张到屏幕四周边缘
		hw := 110.0 + (cx-minEdge-110.0)*t
		hh := 85.0 + (cy-minEdge-85.0)*t
		if hw < 60 {
			hw = 60
		}
		if hh < 50 {
			hh = 50
		}
		left := cx - hw
		right := cx + hw
		top := cy - hh
		bot := cy + hh

		if r == 1 {
			// 第一圈从当前图标正上方平滑连入最内圈顶部，再顺时针展开
			pts = append(pts,
				POINT{int32(sx), int32(top)},
				POINT{int32(right), int32(top)},
				POINT{int32(right), int32(bot)},
				POINT{int32(left), int32(bot)},
				POINT{int32(left), int32(top)},
			)
		} else {
			// 从上一圈左上角向外斜扩到本圈左上角，继续顺时针绕成「回」字
			pts = append(pts,
				POINT{int32(left), int32(top)},
				POINT{int32(right), int32(top)},
				POINT{int32(right), int32(bot)},
				POINT{int32(left), int32(bot)},
			)
		}
	}
	// 收尾封回最外圈左上角，构成完整的最外「口」字
	pts = append(pts, POINT{int32(minEdge), int32(minEdge)})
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
		cv.presentLayered(vineBorderHwnd)
		return
	}

	sx, sy := vineOriginInWorkArea(quickIdx, wa)
	path := buildOutwardHuiPath(sx, sy, w, h)
	if len(path) < 2 {
		cv.presentLayered(vineBorderHwnd)
		return
	}

	// 计算总长度并按 progress 截断生长
	segLens := make([]float64, len(path)-1)
	totalLen := 0.0
	for i := 0; i < len(path)-1; i++ {
		l := math.Hypot(float64(path[i+1].X-path[i].X), float64(path[i+1].Y-path[i].Y))
		segLens[i] = l
		totalLen += l
	}
	targetLen := totalLen * prog

	stemEdge := argb(245, 15, 68, 35)
	stemFill := argb(255, 22, 163, 74)
	stemHi := argb(215, 134, 239, 172)
	leafEdge := argb(245, 15, 68, 35)
	leafFill := argb(255, 34, 197, 94)
	leafHi := argb(225, 187, 247, 208)

	drawn := 0.0
	headX, headY := float64(path[0].X), float64(path[0].Y)
	leafGap := 76.0
	nextLeaf := 28.0
	leafIdx := 0

	for i := 0; i < len(segLens) && drawn < targetLen; i++ {
		sl := segLens[i]
		if sl < 1 {
			continue
		}
		rem := targetLen - drawn
		frac := 1.0
		if rem < sl {
			frac = rem / sl
		}
		x0, y0 := float64(path[i].X), float64(path[i].Y)
		dx := float64(path[i+1].X - path[i].X)
		dy := float64(path[i+1].Y - path[i].Y)
		x1 := x0 + dx*frac
		y1 := y0 + dy*frac
		segDrawLen := sl * frac

		// 法线方向用于加入自然的微微波浪曲线感，摆脱生硬直线！
		nx, ny := -dy/sl, dx/sl
		steps := int(segDrawLen / 3.5)
		if steps < 1 {
			steps = 1
		}
		for k := 0; k <= steps; k++ {
			t := float64(k) / float64(steps)
			curD := drawn + segDrawLen*t
			wave := math.Sin(curD*0.032) * 3.8
			px := x0 + (x1-x0)*t + nx*wave
			py := y0 + (y1-y0)*t + ny*wave

			cv.fillCircle(px, py, 3.8, stemEdge)
			cv.fillCircle(px, py, 2.5, stemFill)
			cv.fillCircle(px-0.7, py-0.7, 0.85, stemHi)

			if curD >= nextLeaf {
				dir := 1.0
				if leafIdx%2 == 1 {
					dir = -1.0
				}
				drawLeafShape(cv, px, py, dir, 13.5, 6.4, leafEdge, leafFill, leafHi)
				leafIdx++
				nextLeaf += leafGap
			}
			headX, headY = px, py
		}
		drawn += segDrawLen
	}

	// 藤蔓最前端挂一颗明黄黑框金币领先冲刺！
	drawCoinDisc(cv, headX, headY, 12.5, 1.0, lead.Priority, false)
	cv.presentLayered(vineBorderHwnd)
}
