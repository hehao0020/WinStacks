package main

// 空格键快速预览：优先检测并联动本机已安装的 QuickLook；若未安装则自动在右侧液态毛玻璃分栏内
// 零依赖秒开高清图片预览、可滚动纯文本/代码/Markdown 预览或大尺寸文件封面与元数据卡，关闭即释放全部内存。

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type previewKind int

const (
	previewNone previewKind = iota
	previewImage
	previewText
	previewMeta
)

type previewData struct {
	kind      previewKind
	path      string
	name      string
	extLabel  string
	sizeStr   string
	modStr    string
	imgW      int
	imgH      int
	img       *Thumb   // 图片预览解码图（最大 720px，关窗即 nil 释放）
	lines     []string // 文本预览行（最多 64KB，支持 60fps 滚动）
	truncated bool
	thumbItem StackItem // 用于 previewMeta 请求大尺寸高清封面
}

var textPreviewExts = map[string]bool{
	".txt": true, ".md": true, ".json": true, ".yaml": true, ".yml": true,
	".xml": true, ".csv": true, ".log": true, ".ini": true, ".cfg": true,
	".conf": true, ".toml": true, ".go": true, ".py": true, ".js": true,
	".ts": true, ".tsx": true, ".jsx": true, ".html": true, ".htm": true,
	".css": true, ".sql": true, ".sh": true, ".ps1": true, ".bat": true,
	".cmd": true, ".c": true, ".cpp": true, ".h": true, ".hpp": true,
	".java": true, ".rs": true, ".cs": true, ".env": true, ".gitignore": true,
}

var imgPreviewExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
}

// tryQuickLook 若用户本机已安装并运行 QuickLook，优先调用 QuickLook 预览该文件。
func tryQuickLook(path string) bool {
	if path == "" || !exists(path) {
		return false
	}
	var qlExe string
	if p, err := exec.LookPath("QuickLook.exe"); err == nil {
		qlExe = p
	} else {
		localApp := os.Getenv("LOCALAPPDATA")
		progFiles := os.Getenv("ProgramFiles")
		cands := []string{
			filepath.Join(localApp, "Programs", "QuickLook", "QuickLook.exe"),
			filepath.Join(progFiles, "QuickLook", "QuickLook.exe"),
		}
		for _, c := range cands {
			if c != "" && exists(c) {
				qlExe = c
				break
			}
		}
	}
	if qlExe == "" {
		return false
	}
	cmd := exec.Command(qlExe, path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Start() == nil
}

// buildPreviewData 构建内置零依赖文件预览数据（图片自动降采样防大内存，文本限 64KB）。
func buildPreviewData(path string) *previewData {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(path))
	extLabel := strings.ToUpper(strings.TrimPrefix(ext, "."))
	if extLabel == "" {
		extLabel = "文件"
	}
	pd := &previewData{
		kind:     previewMeta,
		path:     path,
		name:     filepath.Base(path),
		extLabel: extLabel,
		sizeStr:  formatFileSize(info.Size()),
		modStr:   formatModTime(info.ModTime()),
		thumbItem: StackItem{
			Path:    path,
			Name:    displayNameFor(filepath.Base(path)),
			ModTime: info.ModTime(),
			Size:    info.Size(),
		},
	}
	if info.ModTime().IsZero() {
		pd.modStr = time.Now().Format("2006-01-02")
	}

	// 1. 图片直接零依赖高清解码（单张图上限 24MB，解码后限 720px 以内）
	if imgPreviewExts[ext] && info.Size() <= 24*1024*1024 {
		if t, ow, oh := decodePreviewImage(path, 720); t != nil {
			pd.kind = previewImage
			pd.img = t
			pd.imgW, pd.imgH = ow, oh
			return pd
		}
	}

	// 2. 纯文本 / 代码 / Markdown 安全读取前 64KB 预览
	if textPreviewExts[ext] || (ext == "" && info.Size() > 0 && info.Size() <= 128*1024) {
		if lines, trunc, ok := readPreviewText(path, 64*1024); ok {
			pd.kind = previewText
			pd.lines = lines
			pd.truncated = trunc
			return pd
		}
	}

	// 3. 其余文件（Word/PPT/Excel/PDF/ZIP/视频/应用等）：向隔离 -thumb-worker 请求 200px 高清封面
	sz := sc(200)
	requestThumbs([]thumbReq{{key: thumbKey(&pd.thumbItem, sz), path: path, size: sz}})
	return pd
}

func decodePreviewImage(path string, maxDim int) (*Thumb, int, int) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, 0, 0
	}
	b := img.Bounds()
	ow, oh := b.Dx(), b.Dy()
	if ow <= 0 || oh <= 0 {
		return nil, 0, 0
	}
	dw, dh := ow, oh
	if dw > maxDim || dh > maxDim {
		if dw >= dh {
			dh = max(oh*maxDim/ow, 1)
			dw = maxDim
		} else {
			dw = max(ow*maxDim/oh, 1)
			dh = maxDim
		}
	}
	pix := make([]uint32, dw*dh)
	opaque := true
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + y*oh/dh
		row := y * dw
		for x := 0; x < dw; x++ {
			sx := b.Min.X + x*ow/dw
			r16, g16, b16, a16 := img.At(sx, sy).RGBA()
			// Go Color.RGBA() 已返回 16 位预乘值，直接右移 8 位即 8 位预乘 BGRA
			a := uint32(a16 >> 8)
			r := uint32(r16 >> 8)
			g := uint32(g16 >> 8)
			bl := uint32(b16 >> 8)
			if a < 250 {
				opaque = false
			}
			pix[row+x] = a<<24 | r<<16 | g<<8 | bl
		}
	}
	return &Thumb{pixels: pix, w: int32(dw), h: int32(dh), opaque: opaque}, ow, oh
}

func readPreviewText(path string, limit int64) ([]string, bool, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, false
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, false, false
	}
	truncated := int64(len(buf)) > limit
	if truncated {
		buf = buf[:limit]
	}
	// 过滤明显二进制文件（包含 NUL 字节）
	if bytes.IndexByte(buf, 0) >= 0 {
		return nil, false, false
	}
	buf = bytes.TrimPrefix(buf, []byte{0xEF, 0xBB, 0xBF})
	var text string
	if utf8.Valid(buf) {
		text = string(buf)
	} else {
		// 非 UTF-8 时尽量保留可读 ASCII/文本，避免乱码崩溃
		text = string(bytes.ToValidUTF8(buf, []byte("?")))
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	const wrapWidth = 64
	for _, ln := range rawLines {
		ln = strings.ReplaceAll(ln, "\t", "    ")
		rs := []rune(ln)
		if len(rs) == 0 {
			out = append(out, "")
			continue
		}
		for len(rs) > 0 {
			take := 0
			col := 0
			for take < len(rs) {
				w := 1
				if rs[take] > 127 {
					w = 2
				}
				if col+w > wrapWidth && take > 0 {
					break
				}
				col += w
				take++
			}
			out = append(out, string(rs[:take]))
			rs = rs[take:]
			if len(out) >= 1200 {
				truncated = true
				return out, truncated, true
			}
		}
	}
	return out, truncated, true
}

func previewSubtitle(pd *previewData) string {
	if pd == nil {
		return ""
	}
	if pd.kind == previewImage && pd.imgW > 0 {
		return fmt.Sprintf("%s · %d × %d · %s", pd.extLabel, pd.imgW, pd.imgH, pd.sizeStr)
	}
	return fmt.Sprintf("%s · %s · %s", pd.extLabel, pd.sizeStr, pd.modStr)
}
