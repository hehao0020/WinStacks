package main

// 32 位预乘 Alpha 抗锯齿画布（纯 Go + 系统 GDI 字体，零第三方依赖）：
// 所有圆角、玻璃高光边、柔和阴影、圆角缩略图和带微阴影文字都带完整 Alpha 通道，
// 可以直接叠加在 Win11 实时毛玻璃（Acrylic）或纯透明桌面上。

import (
	"math"
	"unsafe"
)

func argb(a, r, g, b byte) uint32 {
	return uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

var (
	colGlassHover  = argb(42, 255, 255, 255)
	colGlassSel    = argb(64, 255, 255, 255)
	colGlassBorder = argb(62, 255, 255, 255)
	colGlassHair   = argb(34, 255, 255, 255)
	colTextWhite   = argb(248, 255, 255, 255)
	colTextSub     = argb(190, 240, 244, 252)
	colLinkAccent  = argb(240, 148, 206, 255)
	colScrollBar   = argb(115, 255, 255, 255)
	// 叠放卡片分层色调（柔和磨砂白，告别死白硬块）
	colCardFront = argb(228, 252, 253, 255)
	colCardMid   = argb(148, 242, 246, 252)
	colCardBack  = argb(86, 232, 238, 248)
	colCardEdge  = argb(110, 255, 255, 255)
)

var fontLabel, fontSmall, fontTitle, fontName, fontBadge uintptr

func mkFont(px int, weight int) uintptr {
	// 质量用 4 (ANTIALIASED_QUALITY)：在透明毛玻璃上比 ClearType 更干净、无彩边
	r, _, _ := pCreateFontW.Call(uintptr(-sc(px)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0,
		uintptr(unsafe.Pointer(u16("Microsoft YaHei UI"))))
	return r
}

func initFonts() {
	fontLabel = mkFont(12, 600)
	fontSmall = mkFont(11, 400)
	fontTitle = mkFont(16, 700)
	fontName = mkFont(12, 400)
	fontBadge = mkFont(10, 600)
}

// ---------- 32-bit 预乘 BGRA 画布 ----------

type Canvas struct {
	hbmp     uintptr
	bits     []uint32
	w, h     int32
	clipRect RECT
}

func newCanvas(w, h int32) *Canvas {
	if w <= 0 || h <= 0 {
		return nil
	}
	hbmp, bits := newDIB(w, h)
	if hbmp == 0 {
		return nil
	}
	clear(bits) // 全透明 0x00000000，透出底层实时毛玻璃或桌面壁纸
	return &Canvas{hbmp: hbmp, bits: bits, w: w, h: h, clipRect: RECT{0, 0, w, h}}
}

// GlassSurface 复用同一个 Canvas 并缓存预渲染的苹果 Liquid Glass 液态玻璃背景。
type GlassSurface struct {
	cv      *Canvas
	bg      []uint32
	w, h    int32
	rad     float64
	opacity int
	dark    bool
	noGlass bool
}

func (g *GlassSurface) prepare(w, h int32, rad float64, opacity int, dark, noGlass bool) *Canvas {
	if g.cv == nil || g.w != w || g.h != h {
		g.release()
		g.cv = newCanvas(w, h)
		if g.cv == nil {
			return nil
		}
		g.w, g.h = w, h
		g.bg = nil
	}
	if g.bg == nil || g.rad != rad || g.opacity != opacity || g.dark != dark || g.noGlass != noGlass {
		clear(g.cv.bits)
		if !noGlass {
			g.cv.drawLiquidGlass(rad, opacity, dark)
		}
		g.bg = make([]uint32, len(g.cv.bits))
		copy(g.bg, g.cv.bits)
		g.rad, g.opacity, g.dark, g.noGlass = rad, opacity, dark, noGlass
	} else {
		copy(g.cv.bits, g.bg)
	}
	g.cv.resetClip()
	return g.cv
}

func (g *GlassSurface) release() {
	if g.cv != nil {
		g.cv.close()
		g.cv = nil
	}
	g.bg = nil
	g.w, g.h = 0, 0
}

func (c *Canvas) close() {
	if c != nil && c.hbmp != 0 {
		pDeleteObject.Call(c.hbmp)
		c.hbmp = 0
	}
}

func (c *Canvas) setClip(l, t, r, b int32) {
	c.clipRect = RECT{max(0, l), max(0, t), min(c.w, r), min(c.h, b)}
}

func (c *Canvas) resetClip() {
	c.clipRect = RECT{0, 0, c.w, c.h}
}

// presentLayered 通过 UpdateLayeredWindow 把带完整 32 位预乘 Alpha 的画布直接提交给 DWM。
func (c *Canvas) presentLayered(hwnd uintptr) {
	hdc, _, _ := pGetDC.Call(0)
	mdc, _, _ := pCreateCompatibleDC.Call(hdc)
	old, _, _ := pSelectObject.Call(mdc, c.hbmp)
	sz := POINT{c.w, c.h}
	ptSrc := POINT{0, 0}
	blend := uint32(0x01FF0000) // AC_SRC_OVER, 0, 255, AC_SRC_ALPHA
	pUpdateLayeredWindow.Call(hwnd, hdc, 0, uintptr(unsafe.Pointer(&sz)),
		mdc, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&blend)), ULW_ALPHA)
	pSelectObject.Call(mdc, old)
	pDeleteDC.Call(mdc)
	pReleaseDC.Call(0, hdc)
}

// drawLiquidGlass 绘制苹果 Liquid Glass 清透大圆角立体玻璃：
// 不依赖发灰发脏的系统 Acrylic 虚化，用清澈高透膜 + 柔润边缘内折射光晕 + 双对角镜面高光棱边呈现通透水晶感。
func (c *Canvas) drawLiquidGlass(rad float64, opacity int, dark bool) {
	w, h := c.w, c.h
	if opacity < 0 {
		opacity = 0
	} else if opacity > 100 {
		opacity = 100
	}
	op := float64(opacity) / 100.0

	// 留出 2px 外缘余量给玻璃外微影与抗锯齿，主体为大圆角水晶玻璃
	margin := float64(sc(2))
	cx, cy := float64(w)*0.5, float64(h)*0.5
	hw, hh := float64(w)*0.5-margin, float64(h)*0.5-margin
	r := math.Min(rad, math.Min(hw, hh))
	rimW := float64(sc(14))

	// 主体通透底膜：0% 接近全透水晶(仅保留光学折射边)，100% 饱满冰透磨砂
	var baseR, baseG, baseB, baseA float64
	if dark {
		baseR, baseG, baseB = 18, 24, 36
		baseA = 24 + op*185 // 约 9% ~ 82%
	} else {
		// 清澈偏白液态水晶膜（无脏灰）
		baseR, baseG, baseB = 242, 246, 255
		baseA = 14 + op*155 // 默认 18% -> ~42 (16% 通透水晶感，完全透出原壁纸色彩！)
	}

	invHW := 1.0 / math.Max(hw, 1)
	invHH := 1.0 / math.Max(hh, 1)

	for py := int32(0); py < h; py++ {
		fy := float64(py) + 0.5
		ny := (fy - cy) * invHH // -1(顶) ~ +1(底)
		row := py * w
		for px := int32(0); px < w; px++ {
			fx := float64(px) + 0.5
			d := sdRoundRect(fx, fy, cx, cy, hw, hh, r)

			// 玻璃外部：极柔和的贴边暗影轮廓，让通透玻璃在浅色壁纸上依然轮廓分明
			if d > 0.5 {
				if d < margin+0.5 {
					u := 1.0 - (d-0.5)/margin
					if u > 0 {
						a := uint32(34*u*u + 0.5)
						if a > 0 {
							c.bits[row+px] = a << 24
						}
					}
				}
				continue
			}

			cov := 0.5 - d
			if cov > 1 {
				cov = 1
			}

			// 1. 中心清澈玻璃底膜（Alpha 至少为 1 保证内部接住鼠标点击）
			a := math.Max(1.0, baseA)
			// 顶部微妙天光渐变，增加液态曲面的通透层次
			topLight := math.Max(0, (0.35-ny)/1.35) * 18.0
			pr := baseR*a/255.0 + topLight
			pg := baseG*a/255.0 + topLight
			pb := baseB*a/255.0 + topLight
			pa := a + topLight

			// 2. 苹果 Liquid Glass 核心：紧贴边缘向内的柔润乳白折射光晕 (Inner Rim Glow)
			distIn := -d
			if distIn >= 0 && distIn < rimW {
				u := 1.0 - distIn/rimW
				glow := u * u * u
				nx := (fx - cx) * invHW
				// 左上与右下对角折射更明亮，复刻透镜屈光感
				diag := math.Abs(nx*0.7+ny*0.7)*0.45 + 0.55
				ga := (54.0 + 20.0*(1.0-op)) * glow * diag
				if dark {
					ga *= 0.65
				}
				pa += ga
				pr += ga
				pg += ga
				pb += ga
			}

			// 3. 1.4px 立体双对角镜面折射亮棱（左上主高光 + 右下透镜次高光，其余边柔和流转）
			edgeD := math.Abs(d+0.7) - 0.65
			if edgeD < 0.5 {
				ec := 0.5 - edgeD
				if ec > 1 {
					ec = 1
				}
				nx := (fx - cx) * invHW
				dir := -(nx*0.72 + ny*0.72) // 左上为正，右下为负
				spec := 0.30
				if dir > 0 {
					spec += 0.70 * math.Min(dir, 1.0) // 左上明亮主高光
				} else {
					spec += 0.48 * math.Min(-dir, 1.0) // 右下折射次高光
				}
				sa := (195.0 * spec) * ec
				if dark {
					sa *= 0.82
				}
				pa += sa
				pr += sa
				pg += sa
				pb += sa
			}

			// 4. 最外侧 0.8px 极细晶莹边界暗线（精准勾勒透明玻璃边缘）
			if d > -0.6 && d <= 0.5 {
				oc := 1.0 - math.Abs(d+0.05)/0.65
				if oc > 0 {
					pa += 42.0 * oc
				}
			}

			// 预乘并应用抗锯齿覆盖率
			pa = math.Min(pa, 255) * cov
			pr = math.Min(pr, pa)
			pg = math.Min(pg, pa)
			pb = math.Min(pb, pa)
			if pa < 0.5 {
				continue
			}
			c.bits[row+px] = uint32(pa+0.5)<<24 | uint32(pr+0.5)<<16 | uint32(pg+0.5)<<8 | uint32(pb+0.5)
		}
	}
}

// drawSearchIcon 绘制极简抗锯齿放大镜小图标。
func (c *Canvas) drawSearchIcon(cx, cy, r float64, col uint32) {
	// 圆环
	l := max(int32(math.Floor(cx-r-2)), c.clipRect.Left)
	t := max(int32(math.Floor(cy-r-2)), c.clipRect.Top)
	rr := min(int32(math.Ceil(cx+r+2)), c.clipRect.Right)
	b := min(int32(math.Ceil(cy+r+2)), c.clipRect.Bottom)
	half := 0.75
	for py := t; py < b; py++ {
		row := py * c.w
		fy := float64(py) + 0.5
		for px := l; px < rr; px++ {
			d := math.Abs(math.Hypot(float64(px)+0.5-cx, fy-cy)-r) - half
			if d < 0.5 {
				cov := math.Min(0.5-d, 1)
				c.bits[row+px] = blendPremul(c.bits[row+px], premulCov(col, cov))
			}
		}
	}
	// 手柄
	x1, y1 := cx+r*0.72, cy+r*0.72
	x2, y2 := cx+r*1.45, cy+r*1.45
	l2 := max(int32(math.Floor(x1-2)), c.clipRect.Left)
	t2 := max(int32(math.Floor(y1-2)), c.clipRect.Top)
	r2 := min(int32(math.Ceil(x2+2)), c.clipRect.Right)
	b2 := min(int32(math.Ceil(y2+2)), c.clipRect.Bottom)
	for py := t2; py < b2; py++ {
		row := py * c.w
		fy := float64(py) + 0.5
		for px := l2; px < r2; px++ {
			d := sdSegment(float64(px)+0.5, fy, x1, y1, x2, y2) - half
			if d < 0.5 {
				cov := math.Min(0.5-d, 1)
				c.bits[row+px] = blendPremul(c.bits[row+px], premulCov(col, cov))
			}
		}
	}
}

// blendPremul 将预乘像素 src (0xAARRGGBB) 以 Porter-Duff Source-Over 混合到 dst。
func blendPremul(dst, src uint32) uint32 {
	sa := src >> 24
	if sa == 0 {
		return dst
	}
	if sa == 255 {
		return src
	}
	inv := 255 - sa
	da := dst >> 24
	dr := (dst >> 16) & 0xFF
	dg := (dst >> 8) & 0xFF
	db := dst & 0xFF
	oa := sa + (da*inv+127)/255
	or := ((src >> 16) & 0xFF) + (dr*inv+127)/255
	og := ((src >> 8) & 0xFF) + (dg*inv+127)/255
	ob := (src & 0xFF) + (db*inv+127)/255
	if oa > 255 {
		oa = 255
	}
	if or > 255 {
		or = 255
	}
	if og > 255 {
		og = 255
	}
	if ob > 255 {
		ob = 255
	}
	return oa<<24 | or<<16 | og<<8 | ob
}

func premulCov(col uint32, cov float64) uint32 {
	if cov <= 0 {
		return 0
	}
	if cov > 1 {
		cov = 1
	}
	a := uint32(float64(col>>24)*cov + 0.5)
	if a == 0 {
		return 0
	}
	r := (((col>>16)&0xFF)*a + 127) / 255
	g := (((col>>8)&0xFF)*a + 127) / 255
	b := ((col&0xFF)*a + 127) / 255
	return a<<24 | r<<16 | g<<8 | b
}

func (c *Canvas) fillRect(l, t, r, b int32, col uint32) {
	l = max(l, c.clipRect.Left)
	t = max(t, c.clipRect.Top)
	r = min(r, c.clipRect.Right)
	b = min(b, c.clipRect.Bottom)
	if l >= r || t >= b {
		return
	}
	src := premulCov(col, 1)
	for py := t; py < b; py++ {
		row := py * c.w
		for px := l; px < r; px++ {
			c.bits[row+px] = blendPremul(c.bits[row+px], src)
		}
	}
}

func (c *Canvas) fillRound(x0, y0, x1, y1, rad float64, col uint32) {
	if x1 <= x0 || y1 <= y0 || col>>24 == 0 {
		return
	}
	l := max(int32(math.Floor(x0))-1, c.clipRect.Left)
	t := max(int32(math.Floor(y0))-1, c.clipRect.Top)
	r := min(int32(math.Ceil(x1))+1, c.clipRect.Right)
	b := min(int32(math.Ceil(y1))+1, c.clipRect.Bottom)
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	rad = math.Min(rad, math.Min(hw, hh))
	full := premulCov(col, 1)
	for py := t; py < b; py++ {
		row := py * c.w
		fy := float64(py) + 0.5
		for px := l; px < r; px++ {
			d := sdRoundRect(float64(px)+0.5, fy, cx, cy, hw, hh, rad)
			if d >= 0.5 {
				continue
			}
			if d <= -0.5 {
				c.bits[row+px] = blendPremul(c.bits[row+px], full)
			} else {
				c.bits[row+px] = blendPremul(c.bits[row+px], premulCov(col, 0.5-d))
			}
		}
	}
}

// strokeRound 绘制抗锯齿圆角边框（例如玻璃外缘 1px 高光边）。
func (c *Canvas) strokeRound(x0, y0, x1, y1, rad, width float64, col uint32) {
	if x1 <= x0 || y1 <= y0 || col>>24 == 0 {
		return
	}
	half := width * 0.5
	l := max(int32(math.Floor(x0-half))-1, c.clipRect.Left)
	t := max(int32(math.Floor(y0-half))-1, c.clipRect.Top)
	r := min(int32(math.Ceil(x1+half))+1, c.clipRect.Right)
	b := min(int32(math.Ceil(y1+half))+1, c.clipRect.Bottom)
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	rad = math.Min(rad, math.Min(hw, hh))
	for py := t; py < b; py++ {
		row := py * c.w
		fy := float64(py) + 0.5
		for px := l; px < r; px++ {
			d := math.Abs(sdRoundRect(float64(px)+0.5, fy, cx, cy, hw, hh, rad)) - half
			if d >= 0.5 {
				continue
			}
			cov := 0.5 - d
			if cov > 1 {
				cov = 1
			}
			c.bits[row+px] = blendPremul(c.bits[row+px], premulCov(col, cov))
		}
	}
}

func (c *Canvas) fillCircle(cx, cy, r float64, col uint32) {
	c.fillRound(cx-r, cy-r, cx+r, cy+r, r, col)
}

func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	h := (pax*bax + pay*bay) / math.Max(bax*bax+bay*bay, 1e-6)
	if h < 0 {
		h = 0
	} else if h > 1 {
		h = 1
	}
	return math.Hypot(pax-bax*h, pay-bay*h)
}

// drawCheckmark 在 (cx, cy) 为中心绘制抗锯齿白色对勾。
func (c *Canvas) drawCheckmark(cx, cy, size, thickness float64, col uint32) {
	x1, y1 := cx-size*0.36, cy+size*0.02
	x2, y2 := cx-size*0.08, cy+size*0.30
	x3, y3 := cx+size*0.38, cy-size*0.28
	half := thickness * 0.5
	l := max(int32(math.Floor(cx-size)), c.clipRect.Left)
	t := max(int32(math.Floor(cy-size)), c.clipRect.Top)
	r := min(int32(math.Ceil(cx+size)), c.clipRect.Right)
	b := min(int32(math.Ceil(cy+size)), c.clipRect.Bottom)
	for py := t; py < b; py++ {
		row := py * c.w
		fy := float64(py) + 0.5
		for px := l; px < r; px++ {
			fx := float64(px) + 0.5
			d := math.Min(sdSegment(fx, fy, x1, y1, x2, y2), sdSegment(fx, fy, x2, y2, x3, y3)) - half
			if d >= 0.5 {
				continue
			}
			cov := 0.5 - d
			if cov > 1 {
				cov = 1
			}
			c.bits[row+px] = blendPremul(c.bits[row+px], premulCov(col, cov))
		}
	}
}

// drawSoftShadow 在圆角矩形周围绘制平滑扩散投影，增强卡片悬浮层次感。
func (c *Canvas) drawSoftShadow(x0, y0, x1, y1, rad, spread float64, maxAlpha byte) {
	if spread <= 0 || maxAlpha == 0 {
		return
	}
	l := max(int32(math.Floor(x0-spread)), c.clipRect.Left)
	t := max(int32(math.Floor(y0-spread)), c.clipRect.Top)
	r := min(int32(math.Ceil(x1+spread)), c.clipRect.Right)
	b := min(int32(math.Ceil(y1+spread)), c.clipRect.Bottom)
	cx, cy := (x0+x1)*0.5, (y0+y1)*0.5
	hw, hh := (x1-x0)*0.5, (y1-y0)*0.5
	rad = math.Min(rad, math.Min(hw, hh))
	for py := t; py < b; py++ {
		row := py * c.w
		fy := float64(py) + 0.5
		for px := l; px < r; px++ {
			d := sdRoundRect(float64(px)+0.5, fy, cx, cy, hw, hh, rad)
			if d >= spread {
				continue
			}
			var k float64
			if d <= 0 {
				k = 1
			} else {
				u := 1 - d/spread
				k = u * u
			}
			a := uint32(float64(maxAlpha)*k + 0.5)
			if a > 0 {
				c.bits[row+px] = blendPremul(c.bits[row+px], a<<24)
			}
		}
	}
}

// thumbRect 计算缩略图按比例适配进 box x box 后的真实绘制位置与尺寸。
func thumbRect(t *Thumb, x, y, box int32) (dx, dy, dw, dh int32) {
	dw, dh = t.w, t.h
	if dw > box || dh > box || (t.opaque && (dw < box && dh < box)) {
		if dw >= dh {
			dh = max(1, dh*box/dw)
			dw = box
		} else {
			dw = max(1, dw*box/dh)
			dh = box
		}
	}
	dx = x + (box-dw)/2
	dy = y + (box-dh)/2
	return
}

// drawThumb 将缩略图按比例双线性绘制进 box x box 区域内；roundRad > 0 时自动做圆角裁切。
func (c *Canvas) drawThumb(t *Thumb, x, y, box int32, roundRad float64) {
	if t == nil || len(t.pixels) == 0 || t.w <= 0 || t.h <= 0 || box <= 0 {
		return
	}
	dx, dy, dw, dh := thumbRect(t, x, y, box)

	l := max(dx, c.clipRect.Left)
	top := max(dy, c.clipRect.Top)
	r := min(dx+dw, c.clipRect.Right)
	bot := min(dy+dh, c.clipRect.Bottom)
	if l >= r || top >= bot {
		return
	}
	cx := float64(dx) + float64(dw)*0.5
	cy := float64(dy) + float64(dh)*0.5
	hw := float64(dw) * 0.5
	hh := float64(dh) * 0.5
	if roundRad > 0 {
		roundRad = math.Min(roundRad, math.Min(hw, hh))
	}

	sxStep := float64(t.w) / float64(dw)
	syStep := float64(t.h) / float64(dh)

	for py := top; py < bot; py++ {
		sy := (float64(py-dy)+0.5)*syStep - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(t.h-1) {
			sy = float64(t.h - 1)
		}
		y0 := int32(sy)
		y1 := min(y0+1, t.h-1)
		fy := sy - float64(y0)
		row := py * c.w
		srow0 := y0 * t.w
		srow1 := y1 * t.w

		for px := l; px < r; px++ {
			cov := 1.0
			if roundRad > 0 {
				d := sdRoundRect(float64(px)+0.5, float64(py)+0.5, cx, cy, hw, hh, roundRad)
				if d >= 0.5 {
					continue
				}
				if d > -0.5 {
					cov = 0.5 - d
				}
			}
			sx := (float64(px-dx)+0.5)*sxStep - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(t.w-1) {
				sx = float64(t.w - 1)
			}
			x0 := int32(sx)
			x1 := min(x0+1, t.w-1)
			fx := sx - float64(x0)

			p00 := t.pixels[srow0+x0]
			p10 := t.pixels[srow0+x1]
			p01 := t.pixels[srow1+x0]
			p11 := t.pixels[srow1+x1]

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			a := float64(p00>>24)*w00 + float64(p10>>24)*w10 + float64(p01>>24)*w01 + float64(p11>>24)*w11
			rr := float64((p00>>16)&0xFF)*w00 + float64((p10>>16)&0xFF)*w10 + float64((p01>>16)&0xFF)*w01 + float64((p11>>16)&0xFF)*w11
			gg := float64((p00>>8)&0xFF)*w00 + float64((p10>>8)&0xFF)*w10 + float64((p01>>8)&0xFF)*w01 + float64((p11>>8)&0xFF)*w11
			bb := float64(p00&0xFF)*w00 + float64(p10&0xFF)*w10 + float64(p01&0xFF)*w01 + float64(p11&0xFF)*w11

			if cov < 1 {
				a *= cov
				rr *= cov
				gg *= cov
				bb *= cov
			}
			src := uint32(a+0.5)<<24 | uint32(rr+0.5)<<16 | uint32(gg+0.5)<<8 | uint32(bb+0.5)
			c.bits[row+px] = blendPremul(c.bits[row+px], src)
		}
	}
}

// ---------- 真 Alpha 抗锯齿文字（带柔和微阴影，适配任意深浅壁纸） ----------

var (
	textDC   uintptr
	textBmp  uintptr
	textBits []uint32
	textW    int32
	textH    int32
)

func ensureTextSurf(w, h int32) bool {
	if textDC != 0 && textW >= w && textH >= h {
		return true
	}
	if textBmp != 0 {
		pDeleteObject.Call(textBmp)
		textBmp = 0
	}
	if textDC == 0 {
		hdc, _, _ := pGetDC.Call(0)
		textDC, _, _ = pCreateCompatibleDC.Call(hdc)
		pReleaseDC.Call(0, hdc)
	}
	nw := max(w, textW)
	nh := max(h, textH)
	hbmp, bits := newDIB(nw, nh)
	if hbmp == 0 {
		return false
	}
	pSelectObject.Call(textDC, hbmp)
	textBmp, textBits, textW, textH = hbmp, bits, nw, nh
	return true
}

func releaseTextSurf() {
	if textBmp != 0 {
		pDeleteObject.Call(textBmp)
		textBmp, textBits, textW, textH = 0, nil, 0, 0
	}
}

func (c *Canvas) drawText(s string, l, t, r, b int32, font uintptr, col uint32, shadowAlpha byte, flags uint32) {
	bw, bh := r-l, b-t
	if bw <= 0 || bh <= 0 || s == "" || !ensureTextSurf(bw, bh) {
		return
	}
	// 清空使用区域为纯黑
	for y := int32(0); y < bh; y++ {
		clear(textBits[y*textW : y*textW+bw])
	}
	rc := RECT{0, 0, bw, bh}
	of, _, _ := pSelectObject.Call(textDC, font)
	pSetTextColor.Call(textDC, uintptr(rgb(255, 255, 255)))
	pSetBkMode.Call(textDC, 1)
	pDrawTextW.Call(textDC, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), uintptr(flags|DT_NOPREFIX))
	pSelectObject.Call(textDC, of)

	baseA := col >> 24
	baseR := (col >> 16) & 0xFF
	baseG := (col >> 8) & 0xFF
	baseB := col & 0xFF

	// 先画一层极柔和的向下 1px 投影，让文字在浅色/蓝色/亮色壁纸上都清晰锐利
	if shadowAlpha > 0 {
		sa := uint32(shadowAlpha)
		for y := int32(0); y < bh; y++ {
			dy := t + y + 1
			if dy < c.clipRect.Top || dy >= c.clipRect.Bottom {
				continue
			}
			srow := y * textW
			drow := dy * c.w
			for x := int32(0); x < bw; x++ {
				dx := l + x
				if dx < c.clipRect.Left || dx >= c.clipRect.Right {
					continue
				}
				lum := textBits[srow+x] & 0xFF
				if lum == 0 {
					continue
				}
				a := (lum*sa + 127) / 255
				if a > 0 {
					c.bits[drow+dx] = blendPremul(c.bits[drow+dx], a<<24)
				}
			}
		}
	}

	// 再叠加主文字
	for y := int32(0); y < bh; y++ {
		dy := t + y
		if dy < c.clipRect.Top || dy >= c.clipRect.Bottom {
			continue
		}
		srow := y * textW
		drow := dy * c.w
		for x := int32(0); x < bw; x++ {
			dx := l + x
			if dx < c.clipRect.Left || dx >= c.clipRect.Right {
				continue
			}
			lum := textBits[srow+x] & 0xFF
			if lum == 0 {
				continue
			}
			a := (lum*baseA + 127) / 255
			if a == 0 {
				continue
			}
			pr := (baseR*a + 127) / 255
			pg := (baseG*a + 127) / 255
			pb := (baseB*a + 127) / 255
			c.bits[drow+dx] = blendPremul(c.bits[drow+dx], a<<24|pr<<16|pg<<8|pb)
		}
	}
}

func textWidth(s string, font uintptr) int32 {
	if !ensureTextSurf(16, 16) {
		return 0
	}
	rc := RECT{0, 0, 10000, 1000}
	of, _, _ := pSelectObject.Call(textDC, font)
	pDrawTextW.Call(textDC, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), DT_SINGLELINE|DT_CALCRECT|DT_NOPREFIX)
	pSelectObject.Call(textDC, of)
	return rc.Right
}

// newDIB 创建 32 位自上而下的 DIB，返回位图句柄与像素切片。
func newDIB(w, h int32) (uintptr, []uint32) {
	bi := BITMAPINFO{}
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = w
	bi.Header.BiHeight = -h
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32
	var bits uintptr
	hdc, _, _ := pGetDC.Call(0)
	hbmp, _, _ := pCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	pReleaseDC.Call(0, hdc)
	if hbmp == 0 || bits == 0 {
		return 0, nil
	}
	return hbmp, unsafe.Slice((*uint32)(unsafe.Pointer(bits)), int(w*h))
}

// ---------- SDF 与程序图标 ----------

func sdRoundRect(px, py, cx, cy, hw, hh, r float64) float64 {
	qx := math.Abs(px-cx) - hw + r
	qy := math.Abs(py-cy) - hh + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func appIconPixels(size int) []uint32 {
	s := float64(size) / 32
	buf := make([]float64, size*size*4)
	rr := func(x0, y0, x1, y1, r, cr, cg, cb, a float64) {
		x0, y0, x1, y1, r = x0*s, y0*s, x1*s, y1*s, r*s
		cx, cy, hw, hh := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2, (y1-y0)/2
		for py := 0; py < size; py++ {
			for px := 0; px < size; px++ {
				cov := 0.5 - sdRoundRect(float64(px)+0.5, float64(py)+0.5, cx, cy, hw, hh, r)
				if cov <= 0 {
					continue
				}
				if cov > 1 {
					cov = 1
				}
				sa := a * cov
				i := (py*size + px) * 4
				buf[i] = cr*sa + buf[i]*(1-sa)
				buf[i+1] = cg*sa + buf[i+1]*(1-sa)
				buf[i+2] = cb*sa + buf[i+2]*(1-sa)
				buf[i+3] = sa + buf[i+3]*(1-sa)
			}
		}
	}
	rr(9, 3.5, 23, 12, 3, 0.70, 0.81, 1.0, 1)
	rr(6, 7.5, 26, 18, 3, 0.43, 0.64, 1.0, 1)
	rr(3, 12.5, 29, 29, 3.6, 0.17, 0.43, 0.93, 1)
	rr(8, 18, 24, 20.4, 1.2, 1, 1, 1, 0.95)
	rr(8, 23, 18, 25.4, 1.2, 1, 1, 1, 0.95)
	pix := make([]uint32, size*size)
	for i := range pix {
		a := buf[i*4+3]
		if a <= 0 {
			continue
		}
		c := func(v float64) uint32 { return uint32(math.Min(v/a, 1)*255 + 0.5) }
		pix[i] = uint32(a*255+0.5)<<24 | c(buf[i*4])<<16 | c(buf[i*4+1])<<8 | c(buf[i*4+2])
	}
	return pix
}

func makeAppIcon(size int) uintptr {
	hbmp, bits := newDIB(int32(size), int32(size))
	if hbmp == 0 {
		return 0
	}
	copy(bits, appIconPixels(size))
	mask, _, _ := pCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, 0)
	ii := ICONINFO{FIcon: 1, HbmMask: mask, HbmColor: hbmp}
	ic, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(mask)
	pDeleteObject.Call(hbmp)
	return ic
}
