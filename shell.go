package main

// 异步短命子进程提取缩略图 + 延迟 OLE 拖拽：
// 常驻主进程不加载重型 Windows Shell/COM/IE/D2D 缩略图引擎，干完活子进程秒退由系统彻底回收内存。

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type Thumb struct {
	pixels   []uint32 // 32-bit 预乘 BGRA
	w, h     int32
	opaque   bool  // 照片/幻灯片缩略图（铺满矩形）为 true，透明底图标为 false
	lastUsed int64 // LRU 访问序号
}

type thumbReq struct {
	key  string
	path string
	size int32
}

var (
	iidIUnknown           = GUID{0x00000000, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDropSource        = GUID{0x00000121, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDataObject        = GUID{0x0000010e, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIShellItem         = GUID{0x43826d1e, 0xe718, 0x42ee, [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	iidImageFactory       = GUID{0xbcc18b79, 0xba16, 0x442f, [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}
	bhidDataObject        = GUID{0xb8c0bd9f, 0xed24, 0x455c, [8]byte{0x83, 0xe6, 0xd5, 0x39, 0x0c, 0x4f, 0xe8, 0xc4}}
	folderIDDesktop       = GUID{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	folderIDPublicDesktop = GUID{0xC4AA340D, 0xF20F, 0x4863, [8]byte{0xAF, 0xEF, 0xF8, 0x7E, 0xF2, 0xE6, 0xBA, 0x25}}

	thumbMu          sync.Mutex
	thumbCache       = map[string]*Thumb{}
	thumbInFlight    = map[string]bool{}
	thumbTick        int64
	thumbDirty       bool
	oleInitOnce      sync.Once
	recentDragName   string
	recentDragTime   time.Time
	dropSourceVtbl   [5]uintptr
	dropSourceObject struct{ vtbl *[5]uintptr }
)

func vtable(obj uintptr) *[16]uintptr {
	return (*[16]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(obj))))
}

func comRelease(obj uintptr) {
	if obj != 0 {
		syscall.SyscallN(vtable(obj)[2], obj)
	}
}

func itemKeyBase(it *StackItem) string {
	return fmt.Sprintf("%s|%d|%d", it.Path, it.ModTime.UnixNano(), it.Size)
}

func thumbKey(it *StackItem, size int32) string {
	return fmt.Sprintf("%s|%d", itemKeyBase(it), size)
}

// getThumbCached 仅查内存缓存，0 毫秒绝不阻塞 UI 线程，并更新 LRU 热度。
func getThumbCached(it *StackItem, size int32) *Thumb {
	k := thumbKey(it, size)
	thumbMu.Lock()
	t := thumbCache[k]
	if t != nil {
		thumbTick++
		t.lastUsed = thumbTick
	}
	thumbMu.Unlock()
	return t
}

// requestThumbs 异步批量向短命子进程请求尚未缓存的缩略图，主进程全程不加载 COM 引擎。
func requestThumbs(reqs []thumbReq) {
	if len(reqs) == 0 {
		return
	}
	todo := make([]thumbReq, 0, len(reqs))
	thumbMu.Lock()
	for _, r := range reqs {
		if _, ok := thumbCache[r.key]; ok || thumbInFlight[r.key] {
			continue
		}
		thumbInFlight[r.key] = true
		todo = append(todo, r)
	}
	thumbMu.Unlock()
	if len(todo) == 0 {
		return
	}
	go fetchThumbsViaWorker(todo)
}

func stackCoverItem(st *Stack) StackItem {
	if len(st.Items) > 0 {
		return st.Items[0]
	}
	return StackItem{Path: st.Dir, Name: st.Name, IsDir: true}
}

func requestPanelThumbs() {
	// 统一用 62px 高清源图，与展开面板共用缓存且 Dock 放大到 1.54x 时 1:1 清晰不糊
	sz := sc(62)
	reqs := make([]thumbReq, 0, len(visible)+len(quickItems))
	for _, st := range visible {
		it := stackCoverItem(st)
		if it.Path != "" {
			reqs = append(reqs, thumbReq{key: thumbKey(&it, sz), path: it.Path, size: sz})
		}
	}
	for i := range quickItems {
		it := &quickItems[i]
		reqs = append(reqs, thumbReq{key: thumbKey(it, sz), path: it.Path, size: sz})
	}
	requestThumbs(reqs)
}

func fetchThumbsViaWorker(reqs []thumbReq) {
	defer recoverCrash("fetchThumbsViaWorker")
	defer func() {
		thumbMu.Lock()
		for _, r := range reqs {
			delete(thumbInFlight, r.key)
		}
		thumbMu.Unlock()
	}()

	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, "-thumb-worker")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return
	}
	if cmd.Start() != nil {
		return
	}

	// 写入全部待提取清单后关闭 stdin，子进程处理完毕会自动退出
	go func() {
		bw := bufio.NewWriter(stdin)
		for _, r := range reqs {
			fmt.Fprintf(bw, "%d\t%s\t%s\n", r.size, r.key, r.path)
		}
		bw.Flush()
		stdin.Close()
	}()

	br := bufio.NewReaderSize(stdout, 64*1024)
	var hdr [13]byte // keyLen(4) + w(4) + h(4) + opaque(1)
	batch := 0
	for {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			break
		}
		keyLen := binary.LittleEndian.Uint32(hdr[0:4])
		w := int32(binary.LittleEndian.Uint32(hdr[4:8]))
		h := int32(binary.LittleEndian.Uint32(hdr[8:12]))
		opaque := hdr[12] != 0
		if keyLen == 0 || keyLen > 4096 || w < 0 || h < 0 || w > 512 || h > 512 {
			break
		}
		kb := make([]byte, keyLen)
		if _, err := io.ReadFull(br, kb); err != nil {
			break
		}
		var t *Thumb
		if w > 0 && h > 0 {
			raw := make([]byte, int(w*h*4))
			if _, err := io.ReadFull(br, raw); err != nil {
				break
			}
			pix := make([]uint32, int(w*h))
			for i := range pix {
				pix[i] = binary.LittleEndian.Uint32(raw[i*4:])
			}
			t = &Thumb{pixels: pix, w: w, h: h, opaque: opaque}
		}
		thumbMu.Lock()
		if t != nil {
			thumbTick++
			t.lastUsed = thumbTick
			thumbDirty = true
		}
		thumbCache[string(kb)] = t
		thumbMu.Unlock()
		batch++
		if batch >= 4 && mainHwnd != 0 {
			batch = 0
			pPostMessageW.Call(mainHwnd, WM_APP_THUMB, 0, 0)
		}
	}
	_ = cmd.Wait()
	// 新提取到图标后异步写入本地极速二进制缓存，下次打开或重启电脑 0ms 秒出
	saveThumbDiskCacheAsync()
	if mainHwnd != 0 {
		pPostMessageW.Call(mainHwnd, WM_APP_THUMB, 1, 0) // 1 = 本批次完成
	}
}

// runThumbWorker 作为短命子进程运行：加载 COM 缩略图、通过管道回传并立即退出释放全部系统堆。
func runThumbWorker() {
	pOleInitialize.Call(0)
	scn := bufio.NewScanner(os.Stdin)
	scn.Buffer(make([]byte, 4096), 1024*1024)
	bw := bufio.NewWriterSize(os.Stdout, 64*1024)
	var hdr [13]byte
	for scn.Scan() {
		line := scn.Text()
		p1 := strings.IndexByte(line, '\t')
		if p1 <= 0 {
			continue
		}
		p2 := strings.IndexByte(line[p1+1:], '\t')
		if p2 <= 0 {
			continue
		}
		p2 += p1 + 1
		sz, err := strconv.Atoi(line[:p1])
		if err != nil || sz <= 0 {
			continue
		}
		key := line[p1+1 : p2]
		path := line[p2+1:]
		t := loadThumb(path, int32(sz))

		binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(key)))
		if t != nil && len(t.pixels) > 0 {
			binary.LittleEndian.PutUint32(hdr[4:8], uint32(t.w))
			binary.LittleEndian.PutUint32(hdr[8:12], uint32(t.h))
			if t.opaque {
				hdr[12] = 1
			} else {
				hdr[12] = 0
			}
			bw.Write(hdr[:])
			bw.WriteString(key)
			bw.Write(unsafe.Slice((*byte)(unsafe.Pointer(&t.pixels[0])), len(t.pixels)*4))
		} else {
			binary.LittleEndian.PutUint32(hdr[4:8], 0)
			binary.LittleEndian.PutUint32(hdr[8:12], 0)
			hdr[12] = 0
			bw.Write(hdr[:])
			bw.WriteString(key)
		}
		bw.Flush()
	}
}

// sweepThumbs 释放已经不存在或已变化文件的缩略图。
func sweepThumbs(valid map[string]bool) {
	thumbMu.Lock()
	removed := false
	for k := range thumbCache {
		idx := strings.LastIndex(k, "|")
		if idx <= 0 {
			delete(thumbCache, k)
			removed = true
			continue
		}
		base := k[:idx]
		if !valid[base] {
			delete(thumbCache, k)
			removed = true
		}
	}
	if removed {
		thumbDirty = true
	}
	thumbMu.Unlock()
}

// trimThumbCache 按 LRU 限制图标缓存上限（默认保留 160 张常用图标），
// 既保证再次点开「应用/文件夹」0ms 秒显无加载，又防止内存无限增长。
func trimThumbCache(maxEntries int) {
	keep := map[string]bool{}
	sz := sc(62)
	for _, s := range visible {
		it := stackCoverItem(s)
		if it.Path != "" {
			keep[thumbKey(&it, sz)] = true
		}
	}
	for i := range quickItems {
		keep[thumbKey(&quickItems[i], sz)] = true
	}

	thumbMu.Lock()
	defer thumbMu.Unlock()
	if len(thumbCache) <= maxEntries {
		return
	}
	type entry struct {
		key  string
		used int64
	}
	evictable := make([]entry, 0, len(thumbCache))
	for k, t := range thumbCache {
		if keep[k] {
			continue
		}
		var u int64
		if t != nil {
			u = t.lastUsed
		}
		evictable = append(evictable, entry{key: k, used: u})
	}
	sort.Slice(evictable, func(i, j int) bool { return evictable[i].used < evictable[j].used })
	needDrop := len(thumbCache) - maxEntries
	for i := 0; i < needDrop && i < len(evictable); i++ {
		delete(thumbCache, evictable[i].key)
		thumbDirty = true
	}
}

// ---------- 本地磁盘极速图标缓存 (gzip 压缩二进制，读写 ~5ms) ----------

func thumbCachePath() string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "thumbs.bin")
}

func loadThumbDiskCache() {
	p := thumbCachePath()
	if p == "" {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return
	}
	defer gr.Close()
	br := bufio.NewReaderSize(gr, 64*1024)
	var magic [4]byte
	if _, err := io.ReadFull(br, magic[:]); err != nil || string(magic[:]) != "WST1" {
		return
	}
	var hdr [13]byte
	thumbMu.Lock()
	defer thumbMu.Unlock()
	for len(thumbCache) < 200 {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			break
		}
		keyLen := binary.LittleEndian.Uint32(hdr[0:4])
		w := int32(binary.LittleEndian.Uint32(hdr[4:8]))
		h := int32(binary.LittleEndian.Uint32(hdr[8:12]))
		opaque := hdr[12] != 0
		if keyLen == 0 || keyLen > 4096 || w <= 0 || h <= 0 || w > 256 || h > 256 {
			break
		}
		kb := make([]byte, keyLen)
		if _, err := io.ReadFull(br, kb); err != nil {
			break
		}
		raw := make([]byte, int(w*h*4))
		if _, err := io.ReadFull(br, raw); err != nil {
			break
		}
		pix := make([]uint32, int(w*h))
		for i := range pix {
			pix[i] = binary.LittleEndian.Uint32(raw[i*4:])
		}
		thumbTick++
		thumbCache[string(kb)] = &Thumb{pixels: pix, w: w, h: h, opaque: opaque, lastUsed: thumbTick}
	}
}

var diskSaveMu sync.Mutex

func saveThumbDiskCacheAsync() {
	p := thumbCachePath()
	if p == "" {
		return
	}
	go func() {
		defer recoverCrash("saveThumbDiskCache")
		diskSaveMu.Lock()
		defer diskSaveMu.Unlock()

		// 拷贝当前有效缩略图快照，避免写盘时长时间持锁
		type snap struct {
			key string
			t   *Thumb
		}
		thumbMu.Lock()
		if !thumbDirty {
			thumbMu.Unlock()
			return
		}
		thumbDirty = false
		items := make([]snap, 0, len(thumbCache))
		for k, t := range thumbCache {
			if t != nil && len(t.pixels) > 0 {
				items = append(items, snap{key: k, t: t})
			}
		}
		thumbMu.Unlock()

		os.MkdirAll(filepath.Dir(p), 0o755)
		tmp := p + ".tmp"
		f, err := os.Create(tmp)
		if err != nil {
			return
		}
		gw, err := gzip.NewWriterLevel(f, gzip.BestSpeed)
		if err != nil {
			f.Close()
			os.Remove(tmp)
			return
		}
		bw := bufio.NewWriterSize(gw, 64*1024)
		bw.WriteString("WST1")
		var hdr [13]byte
		for _, it := range items {
			if it.t.w <= 0 || it.t.h <= 0 || len(it.t.pixels) != int(it.t.w*it.t.h) {
				continue
			}
			binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(it.key)))
			binary.LittleEndian.PutUint32(hdr[4:8], uint32(it.t.w))
			binary.LittleEndian.PutUint32(hdr[8:12], uint32(it.t.h))
			if it.t.opaque {
				hdr[12] = 1
			} else {
				hdr[12] = 0
			}
			bw.Write(hdr[:])
			bw.WriteString(it.key)
			bw.Write(unsafe.Slice((*byte)(unsafe.Pointer(&it.t.pixels[0])), len(it.t.pixels)*4))
		}
		bw.Flush()
		gw.Close()
		f.Close()
		_ = os.Rename(tmp, p)
	}()
}

func loadThumb(path string, size int32) *Thumb {
	var fac uintptr
	hr, _, _ := pSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(u16(path))), 0,
		uintptr(unsafe.Pointer(&iidImageFactory)), uintptr(unsafe.Pointer(&fac)))
	if hr != 0 || fac == 0 {
		return nil
	}
	defer comRelease(fac)
	var hbmp uintptr
	sz := uintptr(uint32(size)) | uintptr(uint32(size))<<32 // SIZE 结构按值传递
	hr, _, _ = syscall.SyscallN(vtable(fac)[3], fac, sz, 0, uintptr(unsafe.Pointer(&hbmp)))
	if hr != 0 || hbmp == 0 {
		return nil
	}
	defer pDeleteObject.Call(hbmp)

	var bm BITMAP
	pGetObjectW.Call(hbmp, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	w, h := bm.BmWidth, bm.BmHeight
	if h < 0 {
		h = -h
	}
	if w <= 0 || h <= 0 || w > 1024 || h > 1024 {
		return nil
	}
	bits := make([]uint32, int(w*h))
	bi := BITMAPINFO{}
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = w
	bi.Header.BiHeight = -h
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32
	hdc, _, _ := pGetDC.Call(0)
	if hdc == 0 {
		return nil
	}
	pGetDIBits.Call(hdc, hbmp, 0, uintptr(h), uintptr(unsafe.Pointer(&bits[0])), uintptr(unsafe.Pointer(&bi)), 0)
	pReleaseDC.Call(0, hdc)

	hasAlpha := false
	for _, p := range bits {
		if p>>24 != 0 {
			hasAlpha = true
			break
		}
	}
	for i, p := range bits {
		if !hasAlpha {
			bits[i] = p | 0xFF000000
			continue
		}
		a := p >> 24
		if a == 255 {
			continue
		}
		r := (p >> 16 & 0xFF) * a / 255
		g := (p >> 8 & 0xFF) * a / 255
		b := (p & 0xFF) * a / 255
		bits[i] = a<<24 | r<<16 | g<<8 | b
	}
	opaque := !hasAlpha
	if hasAlpha && w >= 4 && h >= 4 {
		c1 := bits[0] >> 24
		c2 := bits[w-1] >> 24
		c3 := bits[(h-1)*w] >> 24
		c4 := bits[h*w-1] >> 24
		opaque = c1 > 220 && c2 > 220 && c3 > 220 && c4 > 220
	}
	return &Thumb{pixels: bits, w: w, h: h, opaque: opaque}
}

// ---------- 延迟初始化拖拽 ----------

func ensureOLE() {
	oleInitOnce.Do(func() {
		pOleInitialize.Call(0)
		dropSourceVtbl = [5]uintptr{
			syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
				g := *(*GUID)(unsafe.Pointer(riid))
				if g == iidIUnknown || g == iidIDropSource {
					*(*uintptr)(unsafe.Pointer(ppv)) = this
					return 0
				}
				*(*uintptr)(unsafe.Pointer(ppv)) = 0
				return 0x80004002
			}),
			syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
			syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
			syscall.NewCallback(func(this, esc, keys uintptr) uintptr {
				if uint32(esc) != 0 {
					return 0x00040101 // DRAGDROP_S_CANCEL
				}
				if uint32(keys)&1 == 0 {
					return 0x00040100 // DRAGDROP_S_DROP
				}
				return 0
			}),
			syscall.NewCallback(func(this, effect uintptr) uintptr { return 0x00040102 }),
		}
		dropSourceObject.vtbl = &dropSourceVtbl
	})
}

func startDrag(path string) {
	startDragFiles([]string{path})
}

// startDragFiles 支持单文件及多选批量文件原生 OLE 拖出（可直接多图一起拖进 GitHub/微信/桌面）。
func startDragFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	ensureOLE()
	var dobj uintptr
	if len(paths) == 1 {
		var item uintptr
		hr, _, _ := pSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(u16(paths[0]))), 0,
			uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&item)))
		if hr != 0 || item == 0 {
			return
		}
		hr, _, _ = syscall.SyscallN(vtable(item)[3], item, 0,
			uintptr(unsafe.Pointer(&bhidDataObject)), uintptr(unsafe.Pointer(&iidIDataObject)), uintptr(unsafe.Pointer(&dobj)))
		comRelease(item)
		if hr != 0 || dobj == 0 {
			return
		}
	} else {
		pidls := make([]uintptr, 0, len(paths))
		for _, p := range paths {
			pidl, _, _ := pILCreateFromPathW.Call(uintptr(unsafe.Pointer(u16(p))))
			if pidl != 0 {
				pidls = append(pidls, pidl)
			}
		}
		defer func() {
			for _, pidl := range pidls {
				pILFree.Call(pidl)
			}
		}()
		if len(pidls) == 0 {
			return
		}
		var arr uintptr
		hr, ok := safeCall(pSHCreateShellItemArrayFromIDLists, uintptr(len(pidls)), uintptr(unsafe.Pointer(&pidls[0])), uintptr(unsafe.Pointer(&arr)))
		if !ok || hr != 0 || arr == 0 {
			return
		}
		hr, _, _ = syscall.SyscallN(vtable(arr)[3], arr, 0,
			uintptr(unsafe.Pointer(&bhidDataObject)), uintptr(unsafe.Pointer(&iidIDataObject)), uintptr(unsafe.Pointer(&dobj)))
		comRelease(arr)
		if hr != 0 || dobj == 0 {
			return
		}
	}
	hidePopup()
	if len(paths) == 1 {
		recentDragName = baseName(paths[0])
		recentDragTime = time.Now()
	}
	var effect uint32
	pDoDragDrop.Call(dobj, uintptr(unsafe.Pointer(&dropSourceObject)), 1|2|4, uintptr(unsafe.Pointer(&effect)))
	comRelease(dobj)
}
