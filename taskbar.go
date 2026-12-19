package main

// 原生 Windows 10 / 11 任务栏美化与配套模块（100% 内置，单文件零额外下载）：
// 支持 4 种用户自定义模式：
// - off      : 系统默认（完整还原 Windows 原生任务栏）
// - clear    : 全透明（Win10 原生透明渐变；Win11 通过内置 17KB XAML TAP 隐藏 BackgroundFill & BackgroundStroke 实现 100% 真全透明）
// - blur     : 磨砂玻璃（Win10 原生毛玻璃；Win11 通过内置 XAML TAP 切换无边框半透明亚克力底板）
// - autohide : 沉浸隐藏（调用官方 SHAppBarMessage 自动隐藏系统任务栏，滑到底部自动呼出，关闭或退出自动恢复）
//
// 极低内存设计：
// 主进程 WinStacks.exe 绝不加载 Windows.UI.Xaml.dll，仅在 Win11 开启透明/磨砂且尚未附着当前 explorer.exe 时，
// 启动一次性短命子进程（-tap-attach，~40ms 自动退出）完成附着，随后全程仅通过 64 字节共享内存 + Event 零开销通信。

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed tap/winstacks_tap.dll
var embeddedTapDLL []byte

const (
	timerTaskbar  = 4
	tapShmName    = "Local\\WinStacks.TBStateV1"
	tapEvtName    = "Local\\WinStacks.TBCtlV1"
	tapShmBytes   = 64
	pageReadWrite = 0x04
	fileMapAllAcc = 0x000F001F
	tapModeOff    = 0
	tapModeClear  = 1
	tapModeBlur   = 2
)

// WinStacks TAP CLSID: {7B94A2FC-6C3D-4E58-9A1B-3F82D4C6E90F}
var clsidWinStacksTAP = GUID{
	Data1: 0x7b94a2fc,
	Data2: 0x6c3d,
	Data3: 0x4e58,
	Data4: [8]byte{0x9a, 0x1b, 0x3f, 0x82, 0xd4, 0xc6, 0xe9, 0x0f},
}

// tapSharedCtl 与 tap/tap.c 中的 SharedControl 完全对齐（64 字节）。
type tapSharedCtl struct {
	Mode        int32
	TargetCount int32
	Active      int32
	ExplorerPid int32
	FrameCount  int32
	ApplyCount  int32
	LastHr      int32
	Reserved    [9]int32
}

var (
	winBuildOnce           sync.Once
	cachedWinBuild         uint32
	taskbarTimerOn         bool
	taskbarAutoHideManaged bool // 仅当由本软件开启系统任务栏自动隐藏时为 true，关闭或退出时干净恢复

	tapMu         sync.Mutex
	tapMapHandle  uintptr
	tapViewPtr    uintptr
	tapEvtHandle  uintptr
	tapAttaching  int32
	tapLastAttach time.Time
)

func winBuildNumber() uint32 {
	winBuildOnce.Do(func() {
		var vi RTL_OSVERSIONINFOW
		vi.DwOSVersionInfoSize = uint32(unsafe.Sizeof(vi))
		if _, ok := safeCall(pRtlGetVersion, uintptr(unsafe.Pointer(&vi))); ok {
			cachedWinBuild = vi.DwBuildNumber
		}
	})
	return cachedWinBuild
}

// isWin11XAMLTaskbar 判断当前系统是否为采用 XAML 合成层的 Windows 11 (22H2 / 23H2 / 24H2 / 25H2)。
func isWin11XAMLTaskbar() bool {
	return winBuildNumber() >= 22000
}

func normalizeTaskbarMode(m string) string {
	switch m {
	case "clear", "blur", "autohide":
		return m
	default:
		return "off"
	}
}

func taskbarMode() string {
	if cfg == nil {
		return "off"
	}
	return normalizeTaskbarMode(cfg.TaskbarMode)
}

func collectTaskbarWindows() []uintptr {
	var list []uintptr
	if h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("Shell_TrayWnd"))), 0); h != 0 {
		list = append(list, h)
	}
	secCls := uintptr(unsafe.Pointer(u16("Shell_SecondaryTrayWnd")))
	var sec uintptr
	for {
		sec, _, _ = pFindWindowExW.Call(0, sec, secCls, 0)
		if sec == 0 {
			break
		}
		list = append(list, sec)
	}
	return list
}

func taskbarExplorerPID() uint32 {
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("Shell_TrayWnd"))), 0)
	if h == 0 {
		return 0
	}
	var pid uint32
	pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func setNativeTaskbarAccent(accent uint32, tint uint32) {
	pol := ACCENT_POLICY{
		AccentState:   accent,
		AccentFlags:   2,
		GradientColor: tint,
	}
	data := WINDOWCOMPOSITIONATTRIBDATA{
		Attrib: 19, // WCA_ACCENT_POLICY
		Data:   uintptr(unsafe.Pointer(&pol)),
		Size:   uint32(unsafe.Sizeof(pol)),
	}
	for _, h := range collectTaskbarWindows() {
		safeCall(pSetWindowCompositionAttribute, h, uintptr(unsafe.Pointer(&data)))
	}
}

func restoreNativeTaskbarAccent() {
	pol := ACCENT_POLICY{AccentState: accentDisabled}
	data := WINDOWCOMPOSITIONATTRIBDATA{
		Attrib: 19,
		Data:   uintptr(unsafe.Pointer(&pol)),
		Size:   uint32(unsafe.Sizeof(pol)),
	}
	for _, h := range collectTaskbarWindows() {
		safeCall(pSetWindowCompositionAttribute, h, uintptr(unsafe.Pointer(&data)))
		pPostMessageW.Call(h, WM_THEMECHANGED, 0, 0)
	}
}

// ---------- 内置 Win11 XAML TAP 共享内存与短命附着器 ----------

func ensureTapIPC() *tapSharedCtl {
	tapMu.Lock()
	defer tapMu.Unlock()
	if tapViewPtr == 0 {
		inv := ^uintptr(0) // INVALID_HANDLE_VALUE
		hMap, ok := safeCall(pCreateFileMappingW, inv, 0, pageReadWrite, 0, tapShmBytes, uintptr(unsafe.Pointer(u16(tapShmName))))
		if ok && hMap != 0 {
			view, ok2 := safeCall(pMapViewOfFile, hMap, fileMapAllAcc, 0, 0, tapShmBytes)
			if ok2 && view != 0 {
				tapMapHandle = hMap
				tapViewPtr = view
			} else {
				pCloseHandle.Call(hMap)
			}
		}
	}
	if tapEvtHandle == 0 {
		hEvt, ok := safeCall(pCreateEventW, 0, 0, 0, uintptr(unsafe.Pointer(u16(tapEvtName))))
		if ok && hEvt != 0 {
			tapEvtHandle = hEvt
		}
	}
	if tapViewPtr == 0 {
		return nil
	}
	return (*tapSharedCtl)(unsafe.Pointer(tapViewPtr))
}

func signalTapMode(mode int32) {
	ctl := ensureTapIPC()
	if ctl == nil {
		return
	}
	atomic.StoreInt32(&ctl.Mode, mode)
	tapMu.Lock()
	evt := tapEvtHandle
	tapMu.Unlock()
	if evt != 0 {
		safeCall(pSetEvent, evt)
	}
}

func extractEmbeddedTapDLL() (string, error) {
	sum := sha256.Sum256(embeddedTapDLL)
	tag := hex.EncodeToString(sum[:4])
	dir := dataDir
	if dir == "" {
		base, _ := os.UserConfigDir()
		dir = filepath.Join(base, "WinStacks")
	}
	_ = os.MkdirAll(dir, 0o755)
	target := filepath.Join(dir, "winstacks_tap_"+tag+".dll")

	// 顺手清理旧版本未被占用的 DLL，保持目录整洁
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			n := e.Name()
			if strings.HasPrefix(n, "winstacks_tap_") && strings.HasSuffix(n, ".dll") && n != filepath.Base(target) {
				_ = os.Remove(filepath.Join(dir, n))
			}
		}
	}

	if fi, err := os.Stat(target); err == nil && fi.Size() == int64(len(embeddedTapDLL)) {
		return target, nil
	}
	if err := os.WriteFile(target, embeddedTapDLL, 0o644); err != nil {
		// 如果恰好已被资源管理器映射，只要文件存在且大小吻合依然可用
		if fi, serr := os.Stat(target); serr == nil && fi.Size() == int64(len(embeddedTapDLL)) {
			return target, nil
		}
		return "", err
	}
	return target, nil
}

// ensureWin11TapAttached 确保内置 XAML TAP 已附着到当前 explorer.exe（通过短命子进程，主进程零额外内存）。
func ensureWin11TapAttached(desiredMode int32) {
	if !isWin11XAMLTaskbar() || testMode {
		return
	}
	ctl := ensureTapIPC()
	if ctl == nil {
		return
	}
	atomic.StoreInt32(&ctl.Mode, desiredMode)
	pid := taskbarExplorerPID()
	if pid == 0 {
		return
	}
	// 如果已附着到同一个 explorer.exe，直接发事件切换（0.05ms，无需再附着）
	if atomic.LoadInt32(&ctl.Active) == 1 && uint32(atomic.LoadInt32(&ctl.ExplorerPid)) == pid {
		signalTapMode(desiredMode)
		return
	}

	// 防抖：避免高频重复拉起子进程
	tapMu.Lock()
	if time.Since(tapLastAttach) < 1500*time.Millisecond {
		tapMu.Unlock()
		signalTapMode(desiredMode)
		return
	}
	tapLastAttach = time.Now()
	tapMu.Unlock()

	if !atomic.CompareAndSwapInt32(&tapAttaching, 0, 1) {
		return
	}
	go func(targetPid uint32, mode int32) {
		defer atomic.StoreInt32(&tapAttaching, 0)
		defer recoverCrash("tapAttach")
		dllPath, err := extractEmbeddedTapDLL()
		if err != nil || dllPath == "" {
			return
		}
		exe, err := os.Executable()
		if err != nil || exe == "" {
			return
		}
		cmd := exec.Command(exe, "-tap-attach", strconv.FormatUint(uint64(targetPid), 10), dllPath)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
		// 附着完成后再触发一次事件，保证立即生效
		time.Sleep(120 * time.Millisecond)
		signalTapMode(mode)
	}(pid, desiredMode)
}

// runTapAttachWorker 在独立短命子进程中加载 Windows.UI.Xaml.dll 调用 InitializeXamlDiagnosticsEx，完成后立即退出。
func runTapAttachWorker(pidStr, dllPath string) {
	defer recoverCrash("tapAttachWorker")
	pid64, err := strconv.ParseUint(strings.TrimSpace(pidStr), 10, 32)
	if err != nil || pid64 == 0 || dllPath == "" {
		return
	}
	modXaml := syscall.NewLazyDLL("Windows.UI.Xaml.dll")
	pInit := modXaml.NewProc("InitializeXamlDiagnosticsEx")
	if err := pInit.Find(); err != nil {
		return
	}
	empty := u16("")
	dllU16 := u16(dllPath)
	clsid := clsidWinStacksTAP
	for i := 1; i <= 16; i++ {
		ep := u16("VisualDiagConnection" + strconv.Itoa(i))
		hr, _, _ := pInit.Call(
			uintptr(unsafe.Pointer(ep)),
			uintptr(uint32(pid64)),
			uintptr(unsafe.Pointer(empty)),
			uintptr(unsafe.Pointer(dllU16)),
			uintptr(unsafe.Pointer(&clsid)),
			uintptr(unsafe.Pointer(empty)),
		)
		if int32(hr) == 0 {
			break
		}
	}
}

func closeTapIPC() {
	tapMu.Lock()
	defer tapMu.Unlock()
	if tapViewPtr != 0 {
		safeCall(pUnmapViewOfFile, tapViewPtr)
		tapViewPtr = 0
	}
	if tapMapHandle != 0 {
		pCloseHandle.Call(tapMapHandle)
		tapMapHandle = 0
	}
	if tapEvtHandle != 0 {
		pCloseHandle.Call(tapEvtHandle)
		tapEvtHandle = 0
	}
}

// ---------- 系统自动隐藏与保活调度 ----------

func getSystemTaskbarAutoHide() bool {
	var abd APPBARDATA
	abd.CbSize = uint32(unsafe.Sizeof(abd))
	st, ok := safeCall(pSHAppBarMessage, abmGetState, uintptr(unsafe.Pointer(&abd)))
	return ok && (st&absAutoHide) != 0
}

func setSystemTaskbarAutoHide(on bool) {
	var abd APPBARDATA
	abd.CbSize = uint32(unsafe.Sizeof(abd))
	if on {
		abd.LParam = absAutoHide
	}
	safeCall(pSHAppBarMessage, abmSetState, uintptr(unsafe.Pointer(&abd)))
}

func stopTaskbarTimer() {
	if taskbarTimerOn && mainHwnd != 0 {
		taskbarTimerOn = false
		pKillTimer.Call(mainHwnd, timerTaskbar)
	}
}

func startTaskbarTimer() {
	if !taskbarTimerOn && mainHwnd != 0 {
		taskbarTimerOn = true
		// Win10 透明保活（300ms）或 Win11 Explorer 重启巡检（1200ms），0 内存分配、0% CPU
		interval := uintptr(300)
		if isWin11XAMLTaskbar() {
			interval = 1200
		}
		pSetTimer.Call(mainHwnd, timerTaskbar, interval, 0)
	}
}

// applyTaskbarAccentTick 供定时保活及系统主题变化时重新应用任务栏透明/磨砂。
func applyTaskbarAccentTick() {
	switch taskbarMode() {
	case "clear":
		if isWin11XAMLTaskbar() {
			ensureWin11TapAttached(tapModeClear)
		} else {
			setNativeTaskbarAccent(accentTransparent, 0x00000000)
		}
	case "blur":
		if isWin11XAMLTaskbar() {
			ensureWin11TapAttached(tapModeBlur)
		} else {
			setNativeTaskbarAccent(accentBlurBehind, 0x00000000)
		}
	default:
		stopTaskbarTimer()
	}
}

// applyTaskbarMode 根据 cfg.TaskbarMode 立即生效任务栏样式。
func applyTaskbarMode(userAction bool) {
	mode := taskbarMode()
	// 若从「沉浸隐藏」切走，且该自动隐藏是由本软件开启的，则先干净恢复系统任务栏显示
	if mode != "autohide" && taskbarAutoHideManaged {
		setSystemTaskbarAutoHide(false)
		taskbarAutoHideManaged = false
	}

	switch mode {
	case "clear":
		if isWin11XAMLTaskbar() {
			ensureWin11TapAttached(tapModeClear)
		} else {
			setNativeTaskbarAccent(accentTransparent, 0x00000000)
		}
		startTaskbarTimer()
		if userAction {
			notify("已开启全透明任务栏", "Windows 原生任务栏已切换为全透明，随时可在设置或托盘恢复「系统默认」。")
		}
	case "blur":
		if isWin11XAMLTaskbar() {
			ensureWin11TapAttached(tapModeBlur)
		} else {
			setNativeTaskbarAccent(accentBlurBehind, 0x00000000)
		}
		startTaskbarTimer()
		if userAction {
			notify("已开启磨砂任务栏", "Windows 原生任务栏已切换为无边框轻磨砂质感，随时可切换或恢复默认。")
		}
	case "autohide":
		stopTaskbarTimer()
		if tapViewPtr != 0 {
			signalTapMode(tapModeOff)
		}
		if !isWin11XAMLTaskbar() {
			restoreNativeTaskbarAccent()
		}
		if !getSystemTaskbarAutoHide() {
			setSystemTaskbarAutoHide(true)
			taskbarAutoHideManaged = true
		}
		if userAction {
			notify("已开启沉浸隐藏", "Windows 原生任务栏已自动隐藏，鼠标滑到屏幕最底可随时呼出；退出 WinStacks 会自动还原。")
		}
	default:
		stopTaskbarTimer()
		if tapViewPtr != 0 {
			signalTapMode(tapModeOff)
		}
		if !isWin11XAMLTaskbar() {
			restoreNativeTaskbarAccent()
		}
	}
}

func setTaskbarMode(mode string) {
	mode = normalizeTaskbarMode(mode)
	if cfg == nil || taskbarMode() == mode {
		return
	}
	cfg.TaskbarMode = mode
	saveConfig()
	applyTaskbarMode(true)
	if settingsVisible {
		renderSettings()
	}
}

// cleanupTaskbar 在程序退出时干净恢复被本软件修改的任务栏外观与自动隐藏状态，绝不留系统残留。
func cleanupTaskbar() {
	stopTaskbarTimer()
	if tapViewPtr != 0 {
		signalTapMode(tapModeOff)
		time.Sleep(80 * time.Millisecond)
		closeTapIPC()
	}
	if !isWin11XAMLTaskbar() && (taskbarMode() == "clear" || taskbarMode() == "blur") {
		restoreNativeTaskbarAccent()
	}
	if taskbarAutoHideManaged {
		setSystemTaskbarAutoHide(false)
		taskbarAutoHideManaged = false
	}
}

// ---------- 可选 WinWall 动态壁纸联动（零依赖、未安装时完全隐藏） ----------

func winWallCompanionPath() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		p := filepath.Join(local, "WinWall", "WinWall.exe")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "WinWall.exe")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

func hasWinWallCompanion() bool {
	if h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("WinWallMain"))), 0); h != 0 {
		return true
	}
	return winWallCompanionPath() != ""
}

func openWinWallCompanion() {
	if h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("WinWallMain"))), 0); h != 0 {
		msg, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16("WinWall.ShowUI"))))
		if msg != 0 {
			pPostMessageW.Call(h, msg, 0, 0)
			return
		}
	}
	if p := winWallCompanionPath(); p != "" {
		shellOpen(p, "")
	}
}
