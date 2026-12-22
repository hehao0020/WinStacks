package main

// 桌面叠放截图模块（WinStacks）—— 纯 Go 原生 Win32 全屏选区与简易标注截图。
// 高性能零卡顿设计：
//  1. 截屏瞬间仅计算一次压暗底图 shotDim（拖动选区/画标注绝不重算全屏像素）。
//  2. 使用离屏 DIBSection（shotWorkDC）+ 脏矩形局部刷新（仅重绘上一帧与当前帧变化区域）。
//  3. 仅用 BitBlt 贴出变化矩形，2K/4K 高分屏下稳定满帧丝滑跟手。
//  4. 零第三方依赖、零 CGO、闲时 0 额外内存（退出截图立刻销毁窗口与位图）。

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

const (
	hotkeyShotID       = 3
	shotToolNone       = 0
	shotToolRect       = 1
	shotToolArrow      = 2
	shotToolPen        = 3
	shotBtnBarH        = 36
	shotBtnBarGap      = 8
	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79
	CF_DIB             = 8
	MOD_CONTROL        = 0x0002
	MOD_SHIFT          = 0x0004
	WS_VISIBLE         = 0x10000000
	WM_SETCURSOR       = 0x0020
	SRCCOPY            = 0x00CC0020
	SRCCOPY_CAPTUREBLT = 0x00CC0020 | 0x40000000
	IDC_CROSS          = 32515
	IDC_SIZENWSE       = 32642
	IDC_SIZENESW       = 32643
	IDC_SIZEWE         = 32644
	IDC_SIZENS         = 32645
	IDC_SIZEALL        = 32646
	VK_Z               = 0x5A

	// 选区拖拽调整模式
	shotDragNone = 0
	shotDragNew  = 1 // 拉出新选区
	shotDragMove = 2 // 整体平移选区
	shotDragL    = 3
	shotDragR    = 4
	shotDragT    = 5
	shotDragB    = 6
	shotDragTL   = 7
	shotDragTR   = 8
	shotDragBL   = 9
	shotDragBR   = 10
)

var (
	activeShotHotkeyLabel = "Ctrl + Shift + A"
	pShotBitBlt           = modGdi32.NewProc("BitBlt")
	pShotInvalidateRect   = modUser32.NewProc("InvalidateRect")
	pShotBeginPaint       = modUser32.NewProc("BeginPaint")
	pShotEndPaint         = modUser32.NewProc("EndPaint")
	pShotGetDC            = modUser32.NewProc("GetDC")
	pShotReleaseDC        = modUser32.NewProc("ReleaseDC")
	pShotCreateCompDC     = modGdi32.NewProc("CreateCompatibleDC")
	pShotCreateCompBmp    = modGdi32.NewProc("CreateCompatibleBitmap")
	pShotSelectObject     = modGdi32.NewProc("SelectObject")
	pShotDeleteObject     = modGdi32.NewProc("DeleteObject")
	pShotDeleteDC         = modGdi32.NewProc("DeleteDC")
	pShotGetDIBits        = modGdi32.NewProc("GetDIBits")
	pShotCreateSolidBrush = modGdi32.NewProc("CreateSolidBrush")
	pShotCreatePen        = modGdi32.NewProc("CreatePen")
	pShotRoundRect        = modGdi32.NewProc("RoundRect")
	pShotSetBkMode        = modGdi32.NewProc("SetBkMode")
	pShotSetTextColor     = modGdi32.NewProc("SetTextColor")
	pSetCursor            = modUser32.NewProc("SetCursor")
)

type shotMark struct {
	tool   int
	color  uint32 // ARGB
	x0, y0 int32
	x1, y1 int32
	pts    []POINT // 仅画笔工具使用
}

type shotButton struct {
	id    string
	label string
	r     RECT
}

var (
	shotCls        *uint16
	shotHwnd       uintptr
	shotActive     bool
	shotVX, shotVY int32
	shotVW, shotVH int32
	shotOrig       []uint32 // 原始屏幕像素 (top-down BGRA)
	shotDim        []uint32 // 预计算的压暗底图 (只算一次，绝不每帧重算!)
	shotWork       []uint32 // 与离屏 DIBSection 绑定的工作缓冲
	shotWorkDC     uintptr  // 离屏内存 DC
	shotWorkBmp    uintptr  // 离屏 DIBSection 句柄
	shotWorkOld    uintptr  // 原始选中的位图对象
	shotPrevDirty  RECT     // 上一帧被修改的区域（选区+尺寸标签+工具条）
	shotSel        RECT     // 选区（相对虚拟桌面窗口左上角）
	shotHasSel     bool
	shotDragging   bool
	shotDragMode   int
	shotDragStartR RECT
	shotStartPt    POINT
	shotTool       int
	shotDrawing    bool
	shotCurMark    *shotMark
	shotMarks      []shotMark
	shotBtns       []shotButton
	shotHoverID    string
	shotHoverDrag  int
	shotLastClick  time.Time
)

func syncShotHotkey() {
	if mainHwnd == 0 {
		return
	}
	pUnregisterHotKey.Call(mainHwnd, hotkeyShotID)
	if r, _, _ := pRegisterHotKey.Call(mainHwnd, hotkeyShotID, MOD_CONTROL|MOD_SHIFT|MOD_NOREPEAT, 'A'); r != 0 {
		activeShotHotkeyLabel = "Ctrl + Shift + A"
	} else if r, _, _ := pRegisterHotKey.Call(mainHwnd, hotkeyShotID, MOD_WIN|MOD_ALT|MOD_NOREPEAT, 'A'); r != 0 {
		activeShotHotkeyLabel = "Win + Alt + A"
	}
}

func startScreenshot() {
	if shotActive {
		return
	}
	hidePopup()
	hideSearch()
	// 稍留一点让右键菜单消失，避免把菜单截进去
	time.Sleep(110 * time.Millisecond)

	vx, _, _ := pGetSystemMetrics.Call(SM_XVIRTUALSCREEN)
	vy, _, _ := pGetSystemMetrics.Call(SM_YVIRTUALSCREEN)
	vw, _, _ := pGetSystemMetrics.Call(SM_CXVIRTUALSCREEN)
	vh, _, _ := pGetSystemMetrics.Call(SM_CYVIRTUALSCREEN)
	if vw <= 0 || vh <= 0 {
		notify("截图失败", "无法获取屏幕尺寸。")
		return
	}
	shotVX, shotVY, shotVW, shotVH = int32(vx), int32(vy), int32(vw), int32(vh)

	orig := captureVirtualScreenBGRA(shotVX, shotVY, shotVW, shotVH)
	if len(orig) == 0 {
		notify("截图失败", "无法截取屏幕画面。")
		return
	}

	// 1. 预计算一次全屏压暗底图（位运算极快，之后全程零全屏重算）
	dim := make([]uint32, len(orig))
	for i, c := range orig {
		// 每个通道大约乘以 0.5（位移+掩码零乘法）
		dim[i] = 0xFF000000 | ((c >> 1) & 0x007F7F7F)
	}

	// 2. 创建与窗口直接对齐的离屏 DIBSection，用于零拷贝局部 BitBlt
	if !initShotWorkSurface(shotVW, shotVH) {
		notify("截图失败", "无法创建截图画布。")
		return
	}
	copy(shotWork, dim)

	shotOrig = orig
	shotDim = dim
	shotSel = RECT{}
	shotPrevDirty = RECT{}
	shotHasSel = false
	shotDragging = false
	shotDragMode = shotDragNone
	shotDrawing = false
	shotTool = shotToolNone
	shotCurMark = nil
	shotMarks = nil
	shotBtns = nil
	shotHoverID = ""
	shotHoverDrag = shotDragNone
	shotActive = true

	if shotCls == nil {
		shotCls = registerClass("WinStacksShotOverlay", 0, shotProc)
	}
	ex := uint32(WS_EX_TOPMOST | WS_EX_TOOLWINDOW)
	style := uint32(WS_POPUP | WS_VISIBLE)
	hwnd, _, _ := pCreateWindowExW.Call(
		uintptr(ex),
		uintptr(unsafe.Pointer(shotCls)),
		uintptr(unsafe.Pointer(u16("WinStacks 截图"))),
		uintptr(style),
		uintptr(shotVX), uintptr(shotVY),
		uintptr(shotVW), uintptr(shotVH),
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		closeScreenshot()
		return
	}
	shotHwnd = hwnd
	pSetForegroundWindow.Call(hwnd)
	pSetFocus.Call(hwnd)
	pShotInvalidateRect.Call(hwnd, 0, 0)
}

func initShotWorkSurface(w, h int32) bool {
	releaseShotWorkSurface()
	scrDC, _, _ := pShotGetDC.Call(0)
	if scrDC == 0 {
		return false
	}
	defer pShotReleaseDC.Call(0, scrDC)

	memDC, _, _ := pShotCreateCompDC.Call(scrDC)
	if memDC == 0 {
		return false
	}

	var bi BITMAPINFO
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = w
	bi.Header.BiHeight = -h // top-down
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32
	bi.Header.BiCompression = 0 // BI_RGB

	var bits uintptr
	bmp, _, _ := pCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == 0 {
		pShotDeleteDC.Call(memDC)
		return false
	}
	old, _, _ := pShotSelectObject.Call(memDC, bmp)
	shotWorkDC = memDC
	shotWorkBmp = bmp
	shotWorkOld = old
	shotWork = unsafe.Slice((*uint32)(unsafe.Pointer(bits)), int(w)*int(h))
	return true
}

func releaseShotWorkSurface() {
	if shotWorkDC != 0 {
		if shotWorkOld != 0 {
			pShotSelectObject.Call(shotWorkDC, shotWorkOld)
			shotWorkOld = 0
		}
		if shotWorkBmp != 0 {
			pShotDeleteObject.Call(shotWorkBmp)
			shotWorkBmp = 0
		}
		pShotDeleteDC.Call(shotWorkDC)
		shotWorkDC = 0
	}
	shotWork = nil
}

func closeScreenshot() {
	if shotHwnd != 0 {
		h := shotHwnd
		shotHwnd = 0
		pDestroyWindow.Call(h)
	}
	releaseShotWorkSurface()
	shotActive = false
	shotHasSel = false
	shotDragging = false
	shotDrawing = false
	shotCurMark = nil
	shotMarks = nil
	shotBtns = nil
	shotOrig = nil
	shotDim = nil
	shotPrevDirty = RECT{}
	trimMemory()
}

func captureVirtualScreenBGRA(x, y, w, h int32) []uint32 {
	scrDC, _, _ := pShotGetDC.Call(0)
	if scrDC == 0 {
		return nil
	}
	defer pShotReleaseDC.Call(0, scrDC)

	memDC, _, _ := pShotCreateCompDC.Call(scrDC)
	if memDC == 0 {
		return nil
	}
	defer pShotDeleteDC.Call(memDC)

	bmp, _, _ := pShotCreateCompBmp.Call(scrDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil
	}
	defer pShotDeleteObject.Call(bmp)

	old, _, _ := pShotSelectObject.Call(memDC, bmp)
	pShotBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), scrDC, uintptr(x), uintptr(y), SRCCOPY_CAPTUREBLT)
	pShotSelectObject.Call(memDC, old)

	var bi BITMAPINFO
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = w
	bi.Header.BiHeight = -h // top-down
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32
	bi.Header.BiCompression = 0 // BI_RGB

	buf := make([]uint32, int(w)*int(h))
	r, _, _ := pShotGetDIBits.Call(memDC, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), 0)
	if r == 0 {
		return nil
	}
	return buf
}

func normRect(x0, y0, x1, y1 int32) RECT {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > shotVW {
		x1 = shotVW
	}
	if y1 > shotVH {
		y1 = shotVH
	}
	return RECT{x0, y0, x1, y1}
}

func clampRectToScreen(r RECT) RECT {
	if r.Left < 0 {
		r.Left = 0
	}
	if r.Top < 0 {
		r.Top = 0
	}
	if r.Right > shotVW {
		r.Right = shotVW
	}
	if r.Bottom > shotVH {
		r.Bottom = shotVH
	}
	return r
}

func unionRect(a, b RECT) RECT {
	if a.Right <= a.Left || a.Bottom <= a.Top {
		return b
	}
	if b.Right <= b.Left || b.Bottom <= b.Top {
		return a
	}
	if b.Left < a.Left {
		a.Left = b.Left
	}
	if b.Top < a.Top {
		a.Top = b.Top
	}
	if b.Right > a.Right {
		a.Right = b.Right
	}
	if b.Bottom > a.Bottom {
		a.Bottom = b.Bottom
	}
	return a
}

func shotSizeLabelRect() RECT {
	if !shotHasSel {
		return RECT{}
	}
	sw := shotSel.Right - shotSel.Left
	sh := shotSel.Bottom - shotSel.Top
	if sw <= 0 || sh <= 0 {
		return RECT{}
	}
	ly := shotSel.Top - 26
	if ly < 6 {
		ly = shotSel.Top + 6
	}
	return clampRectToScreen(RECT{shotSel.Left, ly, shotSel.Left + 96, ly + 22})
}

func copyRectPixels(dst, src []uint32, stride int, r RECT) {
	r = clampRectToScreen(r)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	x0, x1 := int(r.Left), int(r.Right)
	for y := int(r.Top); y < int(r.Bottom); y++ {
		off := y * stride
		copy(dst[off+x0:off+x1], src[off+x0:off+x1])
	}
}

// shotUpdateDirty 仅刷新上一帧与当前帧变化的一小块矩形，耗时 < 0.5ms，彻底告别卡顿。
func shotUpdateDirty() {
	if shotHwnd == 0 || shotWorkDC == 0 || len(shotOrig) == 0 || len(shotDim) == 0 || len(shotWork) == 0 {
		return
	}
	w, h := int(shotVW), int(shotVH)

	// 1. 计算当前帧需要占用的区域（选区外扩句柄 + 尺寸胶囊 + 工具条）
	curDirty := RECT{}
	if shotHasSel && shotSel.Right > shotSel.Left && shotSel.Bottom > shotSel.Top {
		curDirty = clampRectToScreen(RECT{shotSel.Left - 8, shotSel.Top - 8, shotSel.Right + 8, shotSel.Bottom + 8})
		curDirty = unionRect(curDirty, shotSizeLabelRect())
	}
	if len(shotBtns) > 0 {
		curDirty = unionRect(curDirty, clampRectToScreen(shotBarRect()))
	}

	// 2. 把上一帧的脏矩形恢复为预计算的压暗底图（仅拷贝这一小块）
	if shotPrevDirty.Right > shotPrevDirty.Left && shotPrevDirty.Bottom > shotPrevDirty.Top {
		copyRectPixels(shotWork, shotDim, w, shotPrevDirty)
	}

	// 3. 仅在选区内部还原清晰原图并绘制标注/边框/手柄
	if shotHasSel && shotSel.Right > shotSel.Left && shotSel.Bottom > shotSel.Top {
		sr := shotSel
		copyRectPixels(shotWork, shotOrig, w, sr)

		for i := range shotMarks {
			drawShotMark(shotWork, w, h, &shotMarks[i])
		}
		if shotCurMark != nil {
			drawShotMark(shotWork, w, h, shotCurMark)
		}

		blue := uint32(0xFF3B82F6)
		white := uint32(0xFFFFFFFF)
		shotStrokeRect(shotWork, w, h, int(sr.Left), int(sr.Top), int(sr.Right), int(sr.Bottom), 2, blue)
		cs := 4
		corners := [][2]int{
			{int(sr.Left), int(sr.Top)},
			{int(sr.Right), int(sr.Top)},
			{int(sr.Left), int(sr.Bottom)},
			{int(sr.Right), int(sr.Bottom)},
		}
		for _, pt := range corners {
			shotFillRect(shotWork, w, h, pt[0]-cs, pt[1]-cs, pt[0]+cs, pt[1]+cs, white)
			shotStrokeRect(shotWork, w, h, pt[0]-cs, pt[1]-cs, pt[0]+cs, pt[1]+cs, 1, blue)
		}
	}

	// 4. 在离屏 DC 上画尺寸胶囊与工具条（双缓冲零闪烁）
	drawShotOverlays(shotWorkDC)

	// 5. 直接把联合脏矩形 BitBlt 推送到窗口 DC，不走整屏重绘
	upd := clampRectToScreen(unionRect(shotPrevDirty, curDirty))
	shotPrevDirty = curDirty
	if upd.Right <= upd.Left || upd.Bottom <= upd.Top {
		return
	}
	hdc, _, _ := pShotGetDC.Call(shotHwnd)
	if hdc == 0 {
		return
	}
	uw := upd.Right - upd.Left
	uh := upd.Bottom - upd.Top
	pShotBitBlt.Call(
		hdc,
		uintptr(upd.Left), uintptr(upd.Top), uintptr(uw), uintptr(uh),
		shotWorkDC,
		uintptr(upd.Left), uintptr(upd.Top),
		SRCCOPY,
	)
	pShotReleaseDC.Call(shotHwnd, hdc)
}

func drawShotOverlays(hdc uintptr) {
	if shotHasSel {
		sw := shotSel.Right - shotSel.Left
		sh := shotSel.Bottom - shotSel.Top
		if sw > 0 && sh > 0 {
			label := fmt.Sprintf("%d × %d", sw, sh)
			lr := shotSizeLabelRect()
			drawShotTag(hdc, lr, label, 0xCC18181B, 0xFFFFFFFF)
		}
	}
	if len(shotBtns) > 0 {
		bar := shotBarRect()
		drawShotTag(hdc, bar, "", 0xEE18181B, 0xFFFFFFFF)
		for _, b := range shotBtns {
			bg := uint32(0xFF27272A)
			fg := uint32(0xFFF4F4F5)
			active := (b.id == "rect" && shotTool == shotToolRect) ||
				(b.id == "arrow" && shotTool == shotToolArrow) ||
				(b.id == "pen" && shotTool == shotToolPen)
			if b.id == "copy" {
				bg = 0xFF2563EB
				fg = 0xFFFFFFFF
			} else if active {
				bg = 0xFFEF4444
				fg = 0xFFFFFFFF
			} else if b.id == shotHoverID {
				bg = 0xFF3F3F46
			}
			drawShotTag(hdc, b.r, b.label, bg, fg)
		}
	}
}

func shotFillRect(buf []uint32, w, h, x0, y0, x1, y1 int, col uint32) {
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > w {
		x1 = w
	}
	if y1 > h {
		y1 = h
	}
	for y := y0; y < y1; y++ {
		off := y * w
		for x := x0; x < x1; x++ {
			buf[off+x] = col
		}
	}
}

func shotStrokeRect(buf []uint32, w, h, x0, y0, x1, y1, thick int, col uint32) {
	shotFillRect(buf, w, h, x0, y0, x1, y0+thick, col)
	shotFillRect(buf, w, h, x0, y1-thick, x1, y1, col)
	shotFillRect(buf, w, h, x0, y0, x0+thick, y1, col)
	shotFillRect(buf, w, h, x1-thick, y0, x1, y1, col)
}

func shotDrawLine(buf []uint32, w, h, x0, y0, x1, y1, radius int, col uint32) {
	dx := x1 - x0
	dy := y1 - y0
	steps := int(math.Hypot(float64(dx), float64(dy)))
	if steps == 0 {
		shotFillRect(buf, w, h, x0-radius, y0-radius, x0+radius+1, y0+radius+1, col)
		return
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := x0 + int(math.Round(float64(dx)*t))
		y := y0 + int(math.Round(float64(dy)*t))
		shotFillRect(buf, w, h, x-radius, y-radius, x+radius+1, y+radius+1, col)
	}
}

func drawShotMark(buf []uint32, w, h int, m *shotMark) {
	col := m.color
	if col == 0 {
		col = 0xFFEF4444
	}
	switch m.tool {
	case shotToolRect:
		r := normRect(m.x0, m.y0, m.x1, m.y1)
		shotStrokeRect(buf, w, h, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom), 3, col)
	case shotToolArrow:
		shotDrawLine(buf, w, h, int(m.x0), int(m.y0), int(m.x1), int(m.y1), 1, col)
		ang := math.Atan2(float64(m.y1-m.y0), float64(m.x1-m.x0))
		headLen := 14.0
		a1 := ang + math.Pi*0.82
		a2 := ang - math.Pi*0.82
		ax1 := int(m.x1) + int(math.Round(math.Cos(a1)*headLen))
		ay1 := int(m.y1) + int(math.Round(math.Sin(a1)*headLen))
		ax2 := int(m.x1) + int(math.Round(math.Cos(a2)*headLen))
		ay2 := int(m.y1) + int(math.Round(math.Sin(a2)*headLen))
		shotDrawLine(buf, w, h, int(m.x1), int(m.y1), ax1, ay1, 1, col)
		shotDrawLine(buf, w, h, int(m.x1), int(m.y1), ax2, ay2, 1, col)
	case shotToolPen:
		for i := 1; i < len(m.pts); i++ {
			shotDrawLine(buf, w, h, int(m.pts[i-1].X), int(m.pts[i-1].Y), int(m.pts[i].X), int(m.pts[i].Y), 1, col)
		}
	}
}

func layoutShotButtons() {
	if !shotHasSel || (shotDragging && shotDragMode != shotDragMove) {
		shotBtns = nil
		return
	}
	sr := shotSel
	defs := []struct {
		id, label string
		w         int32
	}{
		{"rect", "框", 42},
		{"arrow", "箭头", 50},
		{"pen", "画笔", 50},
		{"undo", "撤销", 50},
		{"save", "保存", 52},
		{"copy", "复制", 56},
		{"cancel", "取消", 50},
	}
	gap := int32(4)
	pad := int32(6)
	totalW := pad*2 - gap
	for _, d := range defs {
		totalW += d.w + gap
	}
	bx := sr.Right - totalW
	if bx < 8 {
		bx = 8
	}
	if bx+totalW > shotVW-8 {
		bx = shotVW - totalW - 8
	}
	by := sr.Bottom + shotBtnBarGap
	if by+shotBtnBarH > shotVH-8 {
		by = sr.Top - shotBtnBarH - shotBtnBarGap
		if by < 8 {
			by = sr.Bottom - shotBtnBarH - 8
		}
	}
	shotBtns = make([]shotButton, 0, len(defs))
	cx := bx + pad
	for _, d := range defs {
		shotBtns = append(shotBtns, shotButton{
			id:    d.id,
			label: d.label,
			r:     RECT{cx, by + 4, cx + d.w, by + shotBtnBarH - 4},
		})
		cx += d.w + gap
	}
}

func shotBarRect() RECT {
	if len(shotBtns) == 0 {
		return RECT{}
	}
	return RECT{
		Left:   shotBtns[0].r.Left - 6,
		Top:    shotBtns[0].r.Top - 4,
		Right:  shotBtns[len(shotBtns)-1].r.Right + 6,
		Bottom: shotBtns[0].r.Bottom + 4,
	}
}

func hitShotButton(x, y int32) string {
	for _, b := range shotBtns {
		if inRect(b.r, x, y) {
			return b.id
		}
	}
	return ""
}

// hitShotDragMode 检测鼠标命中的选区操作区域：四角 / 四边 / 选区内部平移。
func hitShotDragMode(x, y int32) int {
	if !shotHasSel || shotTool != shotToolNone {
		return shotDragNone
	}
	sr := shotSel
	const edge = 7
	nearL := x >= sr.Left-edge && x <= sr.Left+edge
	nearR := x >= sr.Right-edge && x <= sr.Right+edge
	nearT := y >= sr.Top-edge && y <= sr.Top+edge
	nearB := y >= sr.Bottom-edge && y <= sr.Bottom+edge
	inX := x >= sr.Left-edge && x <= sr.Right+edge
	inY := y >= sr.Top-edge && y <= sr.Bottom+edge

	switch {
	case nearL && nearT:
		return shotDragTL
	case nearR && nearT:
		return shotDragTR
	case nearL && nearB:
		return shotDragBL
	case nearR && nearB:
		return shotDragBR
	case nearL && inY:
		return shotDragL
	case nearR && inY:
		return shotDragR
	case nearT && inX:
		return shotDragT
	case nearB && inX:
		return shotDragB
	case inRect(sr, x, y):
		return shotDragMove
	default:
		return shotDragNone
	}
}

func cursorForShotDrag(mode int) uintptr {
	switch mode {
	case shotDragTL, shotDragBR:
		return IDC_SIZENWSE
	case shotDragTR, shotDragBL:
		return IDC_SIZENESW
	case shotDragL, shotDragR:
		return IDC_SIZEWE
	case shotDragT, shotDragB:
		return IDC_SIZENS
	case shotDragMove:
		return IDC_SIZEALL
	default:
		return IDC_CROSS
	}
}

func applyShotDrag(mode int, x, y int32) RECT {
	if mode == shotDragNew {
		return normRect(shotStartPt.X, shotStartPt.Y, x, y)
	}
	r := shotDragStartR
	dx := x - shotStartPt.X
	dy := y - shotStartPt.Y
	if mode == shotDragMove {
		w := r.Right - r.Left
		h := r.Bottom - r.Top
		nl := r.Left + dx
		nt := r.Top + dy
		if nl < 0 {
			nl = 0
		}
		if nt < 0 {
			nt = 0
		}
		if nl+w > shotVW {
			nl = shotVW - w
		}
		if nt+h > shotVH {
			nt = shotVH - h
		}
		return RECT{nl, nt, nl + w, nt + h}
	}
	switch mode {
	case shotDragL:
		r.Left = x
	case shotDragR:
		r.Right = x
	case shotDragT:
		r.Top = y
	case shotDragB:
		r.Bottom = y
	case shotDragTL:
		r.Left, r.Top = x, y
	case shotDragTR:
		r.Right, r.Top = x, y
	case shotDragBL:
		r.Left, r.Bottom = x, y
	case shotDragBR:
		r.Right, r.Bottom = x, y
	}
	return normRect(r.Left, r.Top, r.Right, r.Bottom)
}

func extractShotSelection() ([]uint32, int, int) {
	if !shotHasSel {
		return nil, 0, 0
	}
	sr := shotSel
	sw := int(sr.Right - sr.Left)
	sh := int(sr.Bottom - sr.Top)
	if sw <= 0 || sh <= 0 {
		return nil, 0, 0
	}
	// 基于原图 + 所有标注渲染纯净选区（不包含蓝色选框和手柄）
	out := make([]uint32, sw*sh)
	vw := int(shotVW)
	for y := 0; y < sh; y++ {
		off := (int(sr.Top) + y) * vw
		copy(out[y*sw:(y+1)*sw], shotOrig[off+int(sr.Left):off+int(sr.Right)])
	}
	for i := range shotMarks {
		m := shotMarks[i]
		m.x0 -= sr.Left
		m.y0 -= sr.Top
		m.x1 -= sr.Left
		m.y1 -= sr.Top
		if len(m.pts) > 0 {
			pts := make([]POINT, len(m.pts))
			for k, p := range m.pts {
				pts[k] = POINT{p.X - sr.Left, p.Y - sr.Top}
			}
			m.pts = pts
		}
		drawShotMark(out, sw, sh, &m)
	}
	return out, sw, sh
}

func copyShotToClipboard() bool {
	px, w, h := extractShotSelection()
	if len(px) == 0 || w <= 0 || h <= 0 {
		return false
	}
	var bi BITMAPINFOHEADER
	bi.BiSize = uint32(unsafe.Sizeof(bi))
	bi.BiWidth = int32(w)
	bi.BiHeight = int32(h) // bottom-up 兼容性最好
	bi.BiPlanes = 1
	bi.BiBitCount = 32
	bi.BiCompression = 0 // BI_RGB

	hdrBytes := int(unsafe.Sizeof(bi))
	pixBytes := w * h * 4
	hMem, _, _ := pGlobalAlloc.Call(GMEM_MOVEABLE, uintptr(hdrBytes+pixBytes))
	if hMem == 0 {
		return false
	}
	ptr, _, _ := pGlobalLock.Call(hMem)
	if ptr == 0 {
		return false
	}
	*(*BITMAPINFOHEADER)(unsafe.Pointer(ptr)) = bi
	dst := unsafe.Slice((*uint32)(unsafe.Pointer(ptr+uintptr(hdrBytes))), w*h)
	for y := 0; y < h; y++ {
		srcRow := (h - 1 - y) * w
		copy(dst[y*w:(y+1)*w], px[srcRow:srcRow+w])
	}
	pGlobalUnlock.Call(hMem)

	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		return false
	}
	pEmptyClipboard.Call()
	r, _, _ := pSetClipboardData.Call(CF_DIB, hMem)
	pCloseClipboard.Call()
	return r != 0
}

func saveShotToDesktop() (string, error) {
	px, w, h := extractShotSelection()
	if len(px) == 0 || w <= 0 || h <= 0 {
		return "", fmt.Errorf("未选择区域")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := px[y*w+x]
			i := y*img.Stride + x*4
			img.Pix[i+0] = byte((c >> 16) & 0xFF)
			img.Pix[i+1] = byte((c >> 8) & 0xFF)
			img.Pix[i+2] = byte(c & 0xFF)
			img.Pix[i+3] = 255
		}
	}
	dir := desktopDir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	name := "桌面截图_" + time.Now().Format("20060102_150405") + ".png"
	full := filepath.Join(dir, name)
	f, err := os.Create(full)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return "", err
	}
	return full, nil
}

func paintShotWindow(hwnd uintptr) {
	var ps PAINTSTRUCT
	hdc, _, _ := pShotBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pShotEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if shotWorkDC == 0 {
		return
	}
	r := ps.RcPaint
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	pShotBitBlt.Call(
		hdc,
		uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
		shotWorkDC,
		uintptr(r.Left), uintptr(r.Top),
		SRCCOPY,
	)
}

func drawShotTag(hdc uintptr, r RECT, text string, bgARGB, fgARGB uint32) {
	bgr := uintptr(((bgARGB & 0xFF) << 16) | (bgARGB & 0xFF00) | ((bgARGB >> 16) & 0xFF))
	fgr := uintptr(((fgARGB & 0xFF) << 16) | (fgARGB & 0xFF00) | ((fgARGB >> 16) & 0xFF))
	brush, _, _ := pShotCreateSolidBrush.Call(bgr)
	pen, _, _ := pShotCreatePen.Call(0, 1, bgr)
	oldB, _, _ := pShotSelectObject.Call(hdc, brush)
	oldP, _, _ := pShotSelectObject.Call(hdc, pen)
	pShotRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), 8, 8)
	pShotSelectObject.Call(hdc, oldB)
	pShotSelectObject.Call(hdc, oldP)
	pShotDeleteObject.Call(brush)
	pShotDeleteObject.Call(pen)

	if text != "" {
		pShotSetBkMode.Call(hdc, 1) // TRANSPARENT
		pShotSetTextColor.Call(hdc, fgr)
		oldF, _, _ := pShotSelectObject.Call(hdc, fontName)
		pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(u16(text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		pShotSelectObject.Call(hdc, oldF)
	}
}

func handleShotButton(id string) {
	switch id {
	case "rect":
		if shotTool == shotToolRect {
			shotTool = shotToolNone
		} else {
			shotTool = shotToolRect
		}
		shotUpdateDirty()
	case "arrow":
		if shotTool == shotToolArrow {
			shotTool = shotToolNone
		} else {
			shotTool = shotToolArrow
		}
		shotUpdateDirty()
	case "pen":
		if shotTool == shotToolPen {
			shotTool = shotToolNone
		} else {
			shotTool = shotToolPen
		}
		shotUpdateDirty()
	case "undo":
		if len(shotMarks) > 0 {
			shotMarks = shotMarks[:len(shotMarks)-1]
			shotUpdateDirty()
		}
	case "save":
		path, err := saveShotToDesktop()
		closeScreenshot()
		if err != nil {
			notify("保存失败", err.Error())
		} else {
			notify("截图已保存", path)
		}
	case "copy":
		ok := copyShotToClipboard()
		closeScreenshot()
		if ok {
			notify("截图已复制", "已复制到剪贴板，按 Ctrl+V 即可粘贴。")
		} else {
			notify("复制失败", "未能写入剪贴板。")
		}
	case "cancel":
		closeScreenshot()
	}
}

func shotProc(hwnd, msg, wp, lp uintptr) uintptr {
	defer recoverCrash("shotProc")
	switch uint32(msg) {
	case WM_ERASEBKGND:
		return 1
	case WM_SETCURSOR:
		var cid uintptr = IDC_CROSS
		if shotHoverID != "" {
			cid = IDC_ARROW
		} else if shotDragging && shotDragMode != shotDragNew {
			cid = cursorForShotDrag(shotDragMode)
		} else if shotHoverDrag != shotDragNone {
			cid = cursorForShotDrag(shotHoverDrag)
		}
		cur, _, _ := pLoadCursorW.Call(0, cid)
		pSetCursor.Call(cur)
		return 1
	case WM_PAINT:
		paintShotWindow(hwnd)
		return 0
	case WM_KEYDOWN:
		switch wp {
		case VK_ESCAPE:
			closeScreenshot()
		case VK_RETURN:
			if shotHasSel {
				handleShotButton("copy")
			}
		case VK_Z:
			st, _, _ := pGetKeyState.Call(0x11) // VK_CONTROL
			if int16(st) < 0 {
				handleShotButton("undo")
			}
		}
		return 0
	case WM_RBUTTONUP:
		closeScreenshot()
		return 0
	case WM_LBUTTONDOWN:
		x, y := lparamXY(lp)
		if id := hitShotButton(x, y); id != "" {
			handleShotButton(id)
			return 0
		}
		// 双击选区直接复制到剪贴板
		if shotHasSel && shotTool == shotToolNone && inRect(shotSel, x, y) {
			if time.Since(shotLastClick) < 350*time.Millisecond {
				handleShotButton("copy")
				return 0
			}
			shotLastClick = time.Now()
		}
		// 如果未启用标注工具且命中有选区的内部或四边/四角 → 进入移动/缩放调整模式！
		if dm := hitShotDragMode(x, y); dm != shotDragNone {
			shotDragging = true
			shotDragMode = dm
			shotStartPt = POINT{x, y}
			shotDragStartR = shotSel
			if dm != shotDragMove {
				shotBtns = nil
			}
			pSetCapture.Call(hwnd)
			cur, _, _ := pLoadCursorW.Call(0, cursorForShotDrag(dm))
			pSetCursor.Call(cur)
			return 0
		}
		if shotHasSel && shotTool != shotToolNone && inRect(shotSel, x, y) {
			shotDrawing = true
			shotCurMark = &shotMark{
				tool:  shotTool,
				color: 0xFFEF4444,
				x0:    x, y0: y,
				x1: x, y1: y,
			}
			if shotTool == shotToolPen {
				shotCurMark.pts = []POINT{{x, y}}
			}
			pSetCapture.Call(hwnd)
			return 0
		}
		// 开始拉取新选区
		shotDragging = true
		shotDragMode = shotDragNew
		shotHasSel = true
		shotStartPt = POINT{x, y}
		shotSel = normRect(x, y, x, y)
		shotMarks = nil
		shotBtns = nil
		pSetCapture.Call(hwnd)
		shotUpdateDirty()
		return 0
	case WM_MOUSEMOVE:
		x, y := lparamXY(lp)
		if shotDrawing && shotCurMark != nil {
			shotCurMark.x1 = x
			shotCurMark.y1 = y
			if shotCurMark.tool == shotToolPen {
				n := len(shotCurMark.pts)
				if n == 0 || shotCurMark.pts[n-1].X != x || shotCurMark.pts[n-1].Y != y {
					shotCurMark.pts = append(shotCurMark.pts, POINT{x, y})
				}
			}
			shotUpdateDirty()
			return 0
		}
		if shotDragging {
			next := applyShotDrag(shotDragMode, x, y)
			if next != shotSel {
				// 整体平移时若无标注，直接跟着新选区更新工具条位置；缩放中松手再显示
				shotSel = next
				if shotDragMode == shotDragMove {
					layoutShotButtons()
				}
				shotUpdateDirty()
			}
			return 0
		}
		h := hitShotButton(x, y)
		hd := hitShotDragMode(x, y)
		if h != shotHoverID || hd != shotHoverDrag {
			shotHoverID = h
			shotHoverDrag = hd
			shotUpdateDirty()
		}
		return 0
	case WM_LBUTTONUP:
		if shotDrawing && shotCurMark != nil {
			shotDrawing = false
			pReleaseCapture.Call()
			shotMarks = append(shotMarks, *shotCurMark)
			shotCurMark = nil
			shotUpdateDirty()
			return 0
		}
		if shotDragging {
			shotDragging = false
			shotDragMode = shotDragNone
			pReleaseCapture.Call()
			if shotSel.Right-shotSel.Left < 4 || shotSel.Bottom-shotSel.Top < 4 {
				shotHasSel = false
				shotBtns = nil
			} else {
				layoutShotButtons()
			}
			shotUpdateDirty()
			return 0
		}
		return 0
	}
	return defProc(hwnd, msg, wp, lp)
}
