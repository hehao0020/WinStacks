package main

// 攀天藤「回」字绕屏彩蛋/强提醒模块（仅在有攀天藤待办长到顶时按需创建，平时 0 窗口 0 内存）：
// 使用 WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_TOPMOST | WS_EX_TOOLWINDOW，
// 鼠标 100% 穿透绝不挡点击；路径从图标上方一路冲到屏幕顶边后，
// 顺时针沿着屏幕四边螺旋向内盘旋一圈又一圈，慢慢把屏幕绕成一个翠绿带叶的「回」字！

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

func syncVineBorder() {
	need := hasActiveTodoBounce() && hasTodoStyleActive("vine") && !panelCollapsed
	var lead *TodoItem
	if need {
		for _, qi := range quickItems {
			it := getTodo(qi.Path)
			if it != nil && it.Priority > 0 && !it.Done && itemTodoStyle(it) == "vine" {
				if lead == nil || it.AddedAt < lead.AddedAt {
					lead = it
				}
			}
		}
	}
	if !need || lead == nil || vineBorderProgress(lead, time.Now()) <= 0.001 {
		hideVineBorder()
		return
	}
	if !vineBorderActive {
		showVineBorder()
	}
	renderVineBorder(lead)
}

// vineBorderProgress 返回攀天藤冲破 Dock 顶边后绕屏「回」字生长的进度（0.0 ~ 1.0）。
func vineBorderProgress(it *TodoItem, now time.Time) float64 {
	if it == nil || it.Done {
		return 0
	}
	growSec := todoGrowSeconds()
	if growSec <= 0 {
		// 默认模式下未开启快速演示，只有超时非常久(>=2分钟)才开始慢慢绕屏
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
	// 快速演示模式（10秒 / 30秒）：前 25% 冲到顶，后 75% 绕屏幕螺旋盘成「回」字！
	elapsed := float64(now.UnixMilli()-it.AddedAt*1000) / 1000.0
	start := float64(growSec) * 0.25
	if elapsed <= start {
		return 0
	}
	p := (elapsed - start) / (float64(growSec) * 0.75)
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

// buildHuiPath 生成顺时针向内螺旋盘旋的「回」字路径（约 3 圈）。
func buildHuiPath(w, h int32) []POINT {
	fw, fh := float64(w), float64(h)
	pts := make([]POINT, 0, 16)
	m := 12.0
	step := 38.0
	// 从顶部中央出发，顺时针绕屏幕边画「回」字
	pts = append(pts, POINT{int32(fw * 0.5), int32(m)})
	for ring := 0; ring < 3; ring++ {
		off := m + float64(ring)*step
		if off >= fw*0.35 || off >= fh*0.35 {
			break
		}
		pts = append(pts,
			POINT{int32(fw - off), int32(off)},
			POINT{int32(fw - off), int32(fh - off)},
			POINT{int32(off), int32(fh - off)},
			POINT{int32(off), int32(off + step)},
		)
	}
	return pts
}

func renderVineBorder(lead *TodoItem) {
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

	path := buildHuiPath(w, h)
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

	stemEdge := argb(240, 15, 68, 35)
	stemFill := argb(255, 22, 163, 74)
	leafEdge := argb(240, 15, 68, 35)
	leafFill := argb(255, 34, 197, 94)
	leafHi := argb(225, 187, 247, 208)

	drawn := 0.0
	headX, headY := float64(path[0].X), float64(path[0].Y)
	leafGap := 90.0
	nextLeaf := leafGap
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
		x1 := x0 + float64(path[i+1].X-path[i].X)*frac
		y1 := y0 + float64(path[i+1].Y-path[i].Y)*frac
		segDrawLen := sl * frac

		steps := int(segDrawLen / 4.0)
		if steps < 1 {
			steps = 1
		}
		for k := 0; k <= steps; k++ {
			t := float64(k) / float64(steps)
			px := x0 + (x1-x0)*t
			py := y0 + (y1-y0)*t
			cv.fillCircle(px, py, 3.8, stemEdge)
			cv.fillCircle(px, py, 2.5, stemFill)

			curD := drawn + segDrawLen*t
			if curD >= nextLeaf {
				dir := 1.0
				if leafIdx%2 == 1 {
					dir = -1.0
				}
				drawLeafShape(cv, px, py, dir, 13.0, 6.2, leafEdge, leafFill, leafHi)
				leafIdx++
				nextLeaf += leafGap
			}
			headX, headY = px, py
		}
		drawn += segDrawLen
	}

	// 藤蔓最前端挂一颗明黄黑框金币领先带路！
	drawCoinDisc(cv, headX, headY, 12.0, 1.0, lead.Priority, false)
	cv.presentLayered(vineBorderHwnd)
}
