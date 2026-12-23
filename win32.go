package main

// 纯 Go 调用 Win32 API（无 cgo、无第三方依赖），仅保留实际使用的精简封装。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type POINT struct{ X, Y int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }

type MSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	Private uint32
}

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type PAINTSTRUCT struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     RECT
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type NOTIFYICONDATAW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         GUID
	HBalloonIcon     uintptr
}

type TRACKMOUSEEVENT struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type WINDOWPOS struct {
	Hwnd            uintptr
	HwndInsertAfter uintptr
	X, Y, Cx, Cy    int32
	Flags           uint32
}

type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type BITMAPINFO struct {
	Header BITMAPINFOHEADER
	Colors [1]uint32
}

type BITMAP struct {
	BmType       int32
	BmWidth      int32
	BmHeight     int32
	BmWidthBytes int32
	BmPlanes     uint16
	BmBitsPixel  uint16
	BmBits       uintptr
}

type ICONINFO struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type MONITORINFO struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
}

type ACCENT_POLICY struct {
	AccentState   uint32
	AccentFlags   uint32
	GradientColor uint32
	AnimationId   uint32
}

type WINDOWCOMPOSITIONATTRIBDATA struct {
	Attrib uint32
	Data   uintptr
	Size   uint32
}

type SHFILEOPSTRUCTW struct {
	Hwnd                  uintptr
	WFunc                 uint32
	PFrom                 *uint16
	PTo                   *uint16
	FFlags                uint16
	FAnyOperationsAborted int32
	HNameMappings         uintptr
	LpszProgressTitle     *uint16
}

type SHELLEXECUTEINFOW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         uintptr
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     uintptr
	LpIDList     uintptr
	LpClass      *uint16
	HkeyClass    uintptr
	DwHotKey     uint32
	HIcon        uintptr
	HProcess     uintptr
}

type DROPFILES struct {
	PFiles uint32
	Pt     POINT
	FNC    int32
	FWide  int32
}

type BROWSEINFOW struct {
	HwndOwner      uintptr
	PidlRoot       uintptr
	PszDisplayName *uint16
	LpszTitle      *uint16
	UlFlags        uint32
	Lpfn           uintptr
	LParam         uintptr
	IImage         int32
}

type APPBARDATA struct {
	CbSize           uint32
	HWnd             uintptr
	UCallbackMessage uint32
	UEdge            uint32
	Rc               RECT
	LParam           uintptr
}

type RTL_OSVERSIONINFOW struct {
	DwOSVersionInfoSize uint32
	DwMajorVersion      uint32
	DwMinorVersion      uint32
	DwBuildNumber       uint32
	DwPlatformId        uint32
	SzCSDVersion        [128]uint16
}

const (
	WM_NULL              = 0x0000
	WM_DESTROY           = 0x0002
	WM_ACTIVATE          = 0x0006
	WM_PAINT             = 0x000F
	WM_ERASEBKGND        = 0x0014
	WM_SETTINGCHANGE     = 0x001A
	WM_MOUSEACTIVATE     = 0x0021
	WM_WINDOWPOSCHANGING = 0x0046
	WM_DISPLAYCHANGE     = 0x007E
	WM_NCLBUTTONDOWN     = 0x00A1
	WM_KEYDOWN           = 0x0100
	WM_CHAR              = 0x0102
	WM_TIMER             = 0x0113
	WM_HOTKEY            = 0x0312
	WM_THEMECHANGED      = 0x031A
	WM_MOUSEMOVE         = 0x0200
	WM_LBUTTONDOWN       = 0x0201
	WM_LBUTTONUP         = 0x0202
	WM_RBUTTONUP         = 0x0205
	WM_MOUSEWHEEL        = 0x020A
	WM_CAPTURECHANGED    = 0x0215
	WM_DROPFILES         = 0x0233
	WM_MOUSELEAVE        = 0x02A3
	WM_APP               = 0x8000

	WS_POPUP          = 0x80000000
	WS_EX_TOPMOST     = 0x00000008
	WS_EX_ACCEPTFILES = 0x00000010
	WS_EX_TOOLWINDOW  = 0x00000080
	WS_EX_LAYERED     = 0x00080000
	WS_EX_NOACTIVATE  = 0x08000000
	ULW_ALPHA         = 2

	SW_HIDE           = 0
	SW_SHOWNORMAL     = 1
	SW_SHOWNOACTIVATE = 4

	SWP_NOSIZE       = 0x0001
	SWP_NOZORDER     = 0x0004
	SWP_NOACTIVATE   = 0x0010
	SWP_SHOWWINDOW   = 0x0040
	HWND_BOTTOM      = 1
	MA_NOACTIVATE    = 3
	HTCAPTION        = 2
	TME_LEAVE        = 2
	VK_BACK          = 0x08
	VK_RETURN        = 0x0D
	VK_CONTROL       = 0x11
	VK_ESCAPE        = 0x1B
	VK_SPACE         = 0x20
	VK_END           = 0x23
	VK_HOME          = 0x24
	VK_LEFT          = 0x25
	VK_UP            = 0x26
	VK_RIGHT         = 0x27
	VK_DOWN          = 0x28
	VK_DELETE        = 0x2E
	VK_F2            = 0x71
	VK_OEM_3         = 0xC0 // ` / ~ 键
	CF_UNICODETEXT   = 13
	CF_HDROP         = 15
	GMEM_MOVEABLE    = 0x0002
	GMEM_ZEROINIT    = 0x0040
	SM_CXSCREEN      = 0
	SM_CYSCREEN      = 1
	SM_XVIRTUALSCR   = 76
	SM_YVIRTUALSCR   = 77
	SM_CXVIRTUALSCR  = 78
	SM_CYVIRTUALSCR  = 79
	SM_CMONITORS     = 80
	MOD_ALT          = 0x0001
	MOD_WIN          = 0x0008
	MOD_NOREPEAT     = 0x4000
	IDC_ARROW        = 32512
	MF_STRING        = 0x0000
	MF_GRAYED        = 0x0001
	MF_CHECKED       = 0x0008
	MF_SEPARATOR     = 0x0800
	TPM_RIGHTBUTTON  = 0x0002
	TPM_NONOTIFY     = 0x0080
	TPM_RETURNCMD    = 0x0100
	DT_LEFT          = 0x0000
	DT_CENTER        = 0x0001
	DT_RIGHT         = 0x0002
	DT_VCENTER       = 0x0004
	DT_WORDBREAK     = 0x0010
	DT_SINGLELINE    = 0x0020
	DT_CALCRECT      = 0x0400
	DT_NOPREFIX      = 0x0800
	DT_EDITCONTROL   = 0x2000
	DT_END_ELLIPSIS  = 0x8000
	NIM_ADD          = 0
	NIM_MODIFY       = 1
	NIM_DELETE       = 2
	NIF_MESSAGE      = 0x01
	NIF_ICON         = 0x02
	NIF_TIP          = 0x04
	NIF_INFO         = 0x10
	NIIF_INFO        = 0x01
	SPI_GETWORKAREA  = 0x0030
	SM_CXSMICON      = 49
	FO_DELETE        = 3
	FOF_ALLOWUNDO    = 0x40
	HKEY_CURRENT_USR = 0x80000001
	KEY_QUERY_VALUE  = 0x0001
	KEY_SET_VALUE    = 0x0002
	REG_SZ           = 1

	accentDisabled    = 0
	accentTransparent = 2 // 透明渐变（Win10 原生全透明）
	accentBlurBehind  = 3 // 磨砂毛玻璃
	accentAcrylic     = 4 // Win11 实时毛玻璃

	abmGetState = 0x00000004
	abmSetState = 0x0000000A
	absAutoHide = 0x00000001
)

var HWND_TOPMOST = ^uintptr(0)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modOle32    = syscall.NewLazyDLL("ole32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	modImm32    = syscall.NewLazyDLL("imm32.dll")
	modWinHTTP  = syscall.NewLazyDLL("winhttp.dll")
	modNtdll    = syscall.NewLazyDLL("ntdll.dll")

	pRegisterClassExW              = modUser32.NewProc("RegisterClassExW")
	pCreateWindowExW               = modUser32.NewProc("CreateWindowExW")
	pDefWindowProcW                = modUser32.NewProc("DefWindowProcW")
	pGetMessageW                   = modUser32.NewProc("GetMessageW")
	pTranslateMessage              = modUser32.NewProc("TranslateMessage")
	pDispatchMessageW              = modUser32.NewProc("DispatchMessageW")
	pPostQuitMessage               = modUser32.NewProc("PostQuitMessage")
	pPostMessageW                  = modUser32.NewProc("PostMessageW")
	pSendMessageW                  = modUser32.NewProc("SendMessageW")
	pShowWindow                    = modUser32.NewProc("ShowWindow")
	pSetWindowPos                  = modUser32.NewProc("SetWindowPos")
	pDestroyWindow                 = modUser32.NewProc("DestroyWindow")
	pIsWindow                      = modUser32.NewProc("IsWindow")
	pBeginPaint                    = modUser32.NewProc("BeginPaint")
	pEndPaint                      = modUser32.NewProc("EndPaint")
	pGetWindowRect                 = modUser32.NewProc("GetWindowRect")
	pDrawTextW                     = modUser32.NewProc("DrawTextW")
	pLoadCursorW                   = modUser32.NewProc("LoadCursorW")
	pSetTimer                      = modUser32.NewProc("SetTimer")
	pKillTimer                     = modUser32.NewProc("KillTimer")
	pSetCapture                    = modUser32.NewProc("SetCapture")
	pReleaseCapture                = modUser32.NewProc("ReleaseCapture")
	pTrackMouseEvent               = modUser32.NewProc("TrackMouseEvent")
	pCreatePopupMenu               = modUser32.NewProc("CreatePopupMenu")
	pAppendMenuW                   = modUser32.NewProc("AppendMenuW")
	pTrackPopupMenu                = modUser32.NewProc("TrackPopupMenu")
	pDestroyMenu                   = modUser32.NewProc("DestroyMenu")
	pSetForegroundWindow           = modUser32.NewProc("SetForegroundWindow")
	pGetForegroundWindow           = modUser32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcessId      = modUser32.NewProc("GetWindowThreadProcessId")
	pAttachThreadInput             = modUser32.NewProc("AttachThreadInput")
	pSetFocus                      = modUser32.NewProc("SetFocus")
	pBringWindowToTop              = modUser32.NewProc("BringWindowToTop")
	pGetCursorPos                  = modUser32.NewProc("GetCursorPos")
	pFindWindowW                   = modUser32.NewProc("FindWindowW")
	pFindWindowExW                 = modUser32.NewProc("FindWindowExW")
	pSetWindowLongPtrW             = modUser32.NewProc("SetWindowLongPtrW")
	pMessageBoxW                   = modUser32.NewProc("MessageBoxW")
	pSystemParametersInfoW         = modUser32.NewProc("SystemParametersInfoW")
	pMonitorFromWindow             = modUser32.NewProc("MonitorFromWindow")
	pMonitorFromPoint              = modUser32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW               = modUser32.NewProc("GetMonitorInfoW")
	pGetDpiForSystem               = modUser32.NewProc("GetDpiForSystem")
	pSetProcessDpiAwarenessContext = modUser32.NewProc("SetProcessDpiAwarenessContext")
	pCreateIconIndirect            = modUser32.NewProc("CreateIconIndirect")
	pRegisterWindowMessageW        = modUser32.NewProc("RegisterWindowMessageW")
	pGetDC                         = modUser32.NewProc("GetDC")
	pReleaseDC                     = modUser32.NewProc("ReleaseDC")
	pGetSystemMetrics              = modUser32.NewProc("GetSystemMetrics")
	pUpdateLayeredWindow           = modUser32.NewProc("UpdateLayeredWindow")
	pSetWindowCompositionAttribute = modUser32.NewProc("SetWindowCompositionAttribute")
	pRegisterHotKey                = modUser32.NewProc("RegisterHotKey")
	pUnregisterHotKey              = modUser32.NewProc("UnregisterHotKey")
	pGetKeyState                   = modUser32.NewProc("GetKeyState")
	pOpenClipboard                 = modUser32.NewProc("OpenClipboard")
	pEmptyClipboard                = modUser32.NewProc("EmptyClipboard")
	pSetClipboardData              = modUser32.NewProc("SetClipboardData")
	pGetClipboardData              = modUser32.NewProc("GetClipboardData")
	pCloseClipboard                = modUser32.NewProc("CloseClipboard")

	pCreateCompatibleDC = modGdi32.NewProc("CreateCompatibleDC")
	pSelectObject       = modGdi32.NewProc("SelectObject")
	pDeleteObject       = modGdi32.NewProc("DeleteObject")
	pDeleteDC           = modGdi32.NewProc("DeleteDC")
	pStretchBlt         = modGdi32.NewProc("StretchBlt")
	pSetStretchBltMode  = modGdi32.NewProc("SetStretchBltMode")
	pSetBkMode          = modGdi32.NewProc("SetBkMode")
	pSetTextColor       = modGdi32.NewProc("SetTextColor")
	pCreateFontW        = modGdi32.NewProc("CreateFontW")
	pGetObjectW         = modGdi32.NewProc("GetObjectW")
	pGetDIBits          = modGdi32.NewProc("GetDIBits")
	pCreateDIBSection   = modGdi32.NewProc("CreateDIBSection")
	pCreateBitmap       = modGdi32.NewProc("CreateBitmap")

	pShellNotifyIconW                  = modShell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW                     = modShell32.NewProc("ShellExecuteW")
	pShellExecuteExW                   = modShell32.NewProc("ShellExecuteExW")
	pSHGetKnownFolderPath              = modShell32.NewProc("SHGetKnownFolderPath")
	pSHCreateItemFromParsingName       = modShell32.NewProc("SHCreateItemFromParsingName")
	pSHFileOperationW                  = modShell32.NewProc("SHFileOperationW")
	pDragAcceptFiles                   = modShell32.NewProc("DragAcceptFiles")
	pDragQueryFileW                    = modShell32.NewProc("DragQueryFileW")
	pDragQueryPoint                    = modShell32.NewProc("DragQueryPoint")
	pDragFinish                        = modShell32.NewProc("DragFinish")
	pSHBrowseForFolderW                = modShell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW              = modShell32.NewProc("SHGetPathFromIDListW")
	pILCreateFromPathW                 = modShell32.NewProc("ILCreateFromPathW")
	pILFree                            = modShell32.NewProc("ILFree")
	pSHCreateShellItemArrayFromIDLists = modShell32.NewProc("SHCreateShellItemArrayFromIDLists")
	pSHAppBarMessage                   = modShell32.NewProc("SHAppBarMessage")

	pOleInitialize = modOle32.NewProc("OleInitialize")
	pCoTaskMemFree = modOle32.NewProc("CoTaskMemFree")
	pDoDragDrop    = modOle32.NewProc("DoDragDrop")

	pCreateMutexW                 = modKernel32.NewProc("CreateMutexW")
	pCreateFileMappingW           = modKernel32.NewProc("CreateFileMappingW")
	pMapViewOfFile                = modKernel32.NewProc("MapViewOfFile")
	pUnmapViewOfFile              = modKernel32.NewProc("UnmapViewOfFile")
	pCreateEventW                 = modKernel32.NewProc("CreateEventW")
	pSetEvent                     = modKernel32.NewProc("SetEvent")
	pFindFirstChangeNotificationW = modKernel32.NewProc("FindFirstChangeNotificationW")
	pFindNextChangeNotification   = modKernel32.NewProc("FindNextChangeNotification")
	pWaitForSingleObject          = modKernel32.NewProc("WaitForSingleObject")
	pCloseHandle                  = modKernel32.NewProc("CloseHandle")
	pGetModuleHandleW             = modKernel32.NewProc("GetModuleHandleW")
	pGetCurrentThreadId           = modKernel32.NewProc("GetCurrentThreadId")
	pSetProcessWorkingSetSize     = modKernel32.NewProc("SetProcessWorkingSetSize")
	pWideCharToMultiByte          = modKernel32.NewProc("WideCharToMultiByte")
	pGlobalAlloc                  = modKernel32.NewProc("GlobalAlloc")
	pGlobalLock                   = modKernel32.NewProc("GlobalLock")
	pGlobalUnlock                 = modKernel32.NewProc("GlobalUnlock")
	pGlobalFree                   = modKernel32.NewProc("GlobalFree")

	pImmDisableIME = modImm32.NewProc("ImmDisableIME")

	pWinHttpOpen            = modWinHTTP.NewProc("WinHttpOpen")
	pWinHttpConnect         = modWinHTTP.NewProc("WinHttpConnect")
	pWinHttpOpenRequest     = modWinHTTP.NewProc("WinHttpOpenRequest")
	pWinHttpSetOption       = modWinHTTP.NewProc("WinHttpSetOption")
	pWinHttpSendRequest     = modWinHTTP.NewProc("WinHttpSendRequest")
	pWinHttpReceiveResponse = modWinHTTP.NewProc("WinHttpReceiveResponse")
	pWinHttpQueryHeaders    = modWinHTTP.NewProc("WinHttpQueryHeaders")
	pWinHttpCloseHandle     = modWinHTTP.NewProc("WinHttpCloseHandle")

	pDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")

	pRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	pRegSetValueExW   = modAdvapi32.NewProc("RegSetValueExW")
	pRegDeleteValueW  = modAdvapi32.NewProc("RegDeleteValueW")
	pRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
	pRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")
	pRtlGetVersion    = modNtdll.NewProc("RtlGetVersion")
)

// ---------- 小工具 ----------

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func ptrToString(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Pointer(p + uintptr(n*2))) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(p)), n))
}

func copyUTF16(dst []uint16, s string) {
	u := syscall.StringToUTF16(s)
	copy(dst, u)
	dst[len(dst)-1] = 0
}

func rgb(r, g, b byte) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

func lparamXY(lp uintptr) (int32, int32) {
	return int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func sc(v int) int32 { return int32(float64(v)*scale + 0.5) }

func defProc(hwnd, msg, wp, lp uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func windowRect(hwnd uintptr) RECT {
	var r RECT
	pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

func cursorPos() POINT {
	var p POINT
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return p
}

// forceForeground 将前台与键盘输入焦点可靠交给目标窗口（解决由 NOACTIVATE 叠放栏打开弹窗时无法接收键盘输入的问题）。
func forceForeground(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	fg, _, _ := pGetForegroundWindow.Call()
	curTid, _, _ := pGetCurrentThreadId.Call()
	var fgTid uintptr
	if fg != 0 {
		fgTid, _, _ = pGetWindowThreadProcessId.Call(fg, 0)
	}
	attached := false
	if fgTid != 0 && fgTid != curTid {
		r, _, _ := pAttachThreadInput.Call(curTid, fgTid, 1)
		attached = r != 0
	}
	pBringWindowToTop.Call(hwnd)
	pSetForegroundWindow.Call(hwnd)
	pSetFocus.Call(hwnd)
	if attached {
		pAttachThreadInput.Call(curTid, fgTid, 0)
	}
}

func workAreaFor(hwnd uintptr) RECT {
	mon, _, _ := pMonitorFromWindow.Call(hwnd, 2)
	mi := MONITORINFO{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi.RcWork
}

func workAreaAt(x, y int32) RECT {
	pt := uintptr(uint32(x)) | uintptr(uint32(y))<<32
	mon, _, _ := pMonitorFromPoint.Call(pt, 2)
	mi := MONITORINFO{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi.RcWork
}

func messageBox(text string) {
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16("桌面叠放"))), 0x40)
}

// shellOpen 异步启动外部软件或打开文件，彻底避免办公电脑杀软扫描/Office 启动阻塞 UI 主线程造成卡顿。
type shellOpenReq struct {
	file   string
	params string
}

var (
	shellOpenCh   = make(chan shellOpenReq, 16)
	shellOpenOnce sync.Once
	shellLastMu   sync.Mutex
	shellLastPath string
	shellLastTime time.Time
	pCoInitExSafe = modOle32.NewProc("CoInitializeEx")
	pCoUninitSafe = modOle32.NewProc("CoUninitialize")
)

func ensureShellOpenWorker() {
	shellOpenOnce.Do(func() {
		go func() {
			// 绑定固定 OS 线程并以 STA 初始化 COM，避免多线程并发调 ShellExecuteW 在 shell32/ole32 内部崩掉
			runtime.LockOSThread()
			defer recoverCrash("shellOpenWorker")
			pCoInitExSafe.Call(0, 2) // COINIT_APARTMENTTHREADED
			defer pCoUninitSafe.Call()

			for req := range shellOpenCh {
				verb := u16("open")
				fp := u16(req.file)
				var pp *uint16
				var pAddr uintptr
				if req.params != "" {
					pp = u16(req.params)
					pAddr = uintptr(unsafe.Pointer(pp))
				}
				pShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(fp)), pAddr, 0, SW_SHOWNORMAL)
				runtime.KeepAlive(verb)
				runtime.KeepAlive(fp)
				runtime.KeepAlive(pp)
			}
		}()
	})
}

type lastInputInfo struct {
	CbSize uint32
	DwTime uint32
}

var (
	pGetLastInputInfo = modUser32.NewProc("GetLastInputInfo")
	pGetTickCount     = modKernel32.NewProc("GetTickCount")
)

// systemIdleMs 返回距离上次鼠标/键盘操作的毫秒数（用于在闲置时暂停待办动画，绝不阻止笔记本待机息屏）。
func systemIdleMs() uint32 {
	var lii lastInputInfo
	lii.CbSize = uint32(unsafe.Sizeof(lii))
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii))); r == 0 {
		return 0
	}
	now, _, _ := pGetTickCount.Call()
	return uint32(now) - lii.DwTime
}

func shellOpen(file, params string) {
	if file == "" {
		return
	}
	// 400ms 内同路径防连点去重，避免低配机启动慢时误连点拉起重复实例
	shellLastMu.Lock()
	dup := strings.EqualFold(shellLastPath, file) && params == "" && time.Since(shellLastTime) < 400*time.Millisecond
	if !dup {
		shellLastPath = file
		shellLastTime = time.Now()
	}
	shellLastMu.Unlock()
	if dup {
		return
	}
	ensureShellOpenWorker()
	select {
	case shellOpenCh <- shellOpenReq{file: file, params: params}:
	default:
		// 队列满时异步丢弃避免阻塞主 UI 线程
	}
}

// openWithDialog 呼出 Windows 原生「打开方式」弹窗。
func openWithDialog(path string) {
	shellOpen("rundll32.exe", `shell32.dll,OpenAs_RunDLL `+path)
}

// showFileProperties 呼出 Windows 原生文件/文件夹「属性」弹窗。
func showFileProperties(path string) {
	sei := SHELLEXECUTEINFOW{
		FMask:  0x0000000C, // SEE_MASK_INVOKEIDLIST
		LpVerb: u16("properties"),
		LpFile: u16(path),
		NShow:  SW_SHOWNORMAL,
	}
	sei.CbSize = uint32(unsafe.Sizeof(sei))
	pShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
}

// pickFolderDialog 弹出原生系统目录选择器，返回选中的文件夹路径（取消返回空字符串）。
func pickFolderDialog(owner uintptr, title string) string {
	ensureOLE()
	var disp [260]uint16
	bi := BROWSEINFOW{
		HwndOwner:      owner,
		PszDisplayName: &disp[0],
		LpszTitle:      u16(title),
		UlFlags:        0x00000041, // BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE
	}
	pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer pCoTaskMemFree.Call(pidl)
	var pathBuf [520]uint16
	if r, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0]))); r != 0 {
		return syscall.UTF16ToString(pathBuf[:])
	}
	return ""
}

// copyTextToClipboard 将文本写入 Windows 系统剪贴板（零依赖，用于右键「复制完整路径」）。
func copyTextToClipboard(s string) bool {
	u := syscall.StringToUTF16(s)
	nBytes := uintptr(len(u) * 2)
	hMem, _, _ := pGlobalAlloc.Call(GMEM_MOVEABLE, nBytes)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := pGlobalLock.Call(hMem)
	if ptr == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(u))
	copy(dst, u)
	pGlobalUnlock.Call(hMem)

	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	pEmptyClipboard.Call()
	r, _, _ := pSetClipboardData.Call(CF_UNICODETEXT, hMem)
	pCloseClipboard.Call()
	if r == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	return true
}

// copyFilesToClipboard 将一个或多个真实文件/文件夹以标准 Windows CF_HDROP 格式写入剪贴板，
// 支持直接 Ctrl+V 粘贴/上传到 GitHub、微信、钉钉、飞书、资源管理器等任意软件！
func copyFilesToClipboard(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	var utf16All []uint16
	for _, p := range paths {
		if p == "" {
			continue
		}
		utf16All = append(utf16All, syscall.StringToUTF16(p)...)
	}
	if len(utf16All) == 0 {
		return false
	}
	utf16All = append(utf16All, 0) // 双 NULL 终止

	hdrSize := unsafe.Sizeof(DROPFILES{})
	totalBytes := hdrSize + uintptr(len(utf16All)*2)
	hMem, _, _ := pGlobalAlloc.Call(GMEM_MOVEABLE|GMEM_ZEROINIT, totalBytes)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := pGlobalLock.Call(hMem)
	if ptr == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	hdr := (*DROPFILES)(unsafe.Pointer(ptr))
	hdr.PFiles = uint32(hdrSize)
	hdr.FWide = 1
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr+hdrSize)), len(utf16All))
	copy(dst, utf16All)
	pGlobalUnlock.Call(hMem)

	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	pEmptyClipboard.Call()
	r, _, _ := pSetClipboardData.Call(CF_HDROP, hMem)
	pCloseClipboard.Call()
	if r == 0 {
		pGlobalFree.Call(hMem)
		return false
	}
	return true
}

// readTextFromClipboard 从剪贴板读取纯文本（供内联重命名与搜索框 Ctrl+V 粘贴）。
func readTextFromClipboard() string {
	if r, _, _ := pOpenClipboard.Call(0); r == 0 {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(CF_UNICODETEXT)
	if h == 0 {
		return ""
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	return ptrToString(ptr)
}

func isCtrlDown() bool {
	r, _, _ := pGetKeyState.Call(VK_CONTROL)
	return (uint16(r) & 0x8000) != 0
}

// displayTopologyKey 生成当前显示器拓扑指纹（屏幕数 + 虚拟桌面尺寸 + 主屏分辨率 + DPI + 布局），
// 外接屏拔插、切换分辨率或改 DPI 时自动记忆并还原对应的 Dock 位置。
func displayTopologyKey() string {
	mons, _, _ := pGetSystemMetrics.Call(SM_CMONITORS)
	cx, _, _ := pGetSystemMetrics.Call(SM_CXSCREEN)
	cy, _, _ := pGetSystemMetrics.Call(SM_CYSCREEN)
	vx, _, _ := pGetSystemMetrics.Call(SM_XVIRTUALSCR)
	vy, _, _ := pGetSystemMetrics.Call(SM_YVIRTUALSCR)
	vw, _, _ := pGetSystemMetrics.Call(SM_CXVIRTUALSCR)
	vh, _, _ := pGetSystemMetrics.Call(SM_CYVIRTUALSCR)
	lay := "v"
	if isHorizontal() {
		lay = "h"
	}
	return lay + ":" + itoa(int(mons)) + ":" + itoa(int(cx)) + "x" + itoa(int(cy)) + ":" +
		itoa(int(int32(vx))) + "," + itoa(int(int32(vy))) + ":" + itoa(int(vw)) + "x" + itoa(int(vh)) + "@" + itoa(dpi)
}

// httpHeadLocation 使用系统原生 winhttp.dll 发一次轻量 HTTPS HEAD 请求并读取重定向 Location（免引入 Go net/http 3.7MB 体积，且自动走系统/公司代理）。
func httpHeadLocation(host, path, ua string) string {
	hSes, _, _ := pWinHttpOpen.Call(uintptr(unsafe.Pointer(u16(ua))), 4, 0, 0, 0) // WINHTTP_ACCESS_TYPE_AUTOMATIC_PROXY
	if hSes == 0 {
		return ""
	}
	defer pWinHttpCloseHandle.Call(hSes)
	hCon, _, _ := pWinHttpConnect.Call(hSes, uintptr(unsafe.Pointer(u16(host))), 443, 0)
	if hCon == 0 {
		return ""
	}
	defer pWinHttpCloseHandle.Call(hCon)
	hReq, _, _ := pWinHttpOpenRequest.Call(hCon, uintptr(unsafe.Pointer(u16("HEAD"))), uintptr(unsafe.Pointer(u16(path))), 0, 0, 0, 0x00800000) // WINHTTP_FLAG_SECURE
	if hReq == 0 {
		return ""
	}
	defer pWinHttpCloseHandle.Call(hReq)
	feat := uint32(0x00000002) // WINHTTP_DISABLE_REDIRECTS
	pWinHttpSetOption.Call(hReq, 63, uintptr(unsafe.Pointer(&feat)), 4)
	if r, _, _ := pWinHttpSendRequest.Call(hReq, 0, 0, 0, 0, 0, 0); r == 0 {
		return ""
	}
	if r, _, _ := pWinHttpReceiveResponse.Call(hReq, 0); r == 0 {
		return ""
	}
	var buf [520]uint16
	sz := uint32(len(buf) * 2)
	if r, _, _ := pWinHttpQueryHeaders.Call(hReq, 33, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)), 0); r == 0 { // WINHTTP_QUERY_LOCATION
		return ""
	}
	return syscall.UTF16ToString(buf[:sz/2])
}

// shellRunAsWait 通过 Windows 官方 UAC 提权执行程序并等待结束（用户点取消则返回 false）。
func shellRunAsWait(file, params string) bool {
	sei := SHELLEXECUTEINFOW{
		FMask:        0x00000040, // SEE_MASK_NOCLOSEPROCESS
		LpVerb:       u16("runas"),
		LpFile:       u16(file),
		LpParameters: u16(params),
		NShow:        SW_HIDE,
	}
	sei.CbSize = uint32(unsafe.Sizeof(sei))
	r, _, _ := pShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		return false
	}
	if sei.HProcess != 0 {
		pWaitForSingleObject.Call(sei.HProcess, 30000)
		pCloseHandle.Call(sei.HProcess)
	}
	return true
}

// safeCall 安全调用可能在不同 Windows 版本缺失的可选 DLL 导出函数，杜绝老系统/精简系统直接 panic 闪退。
func safeCall(p *syscall.LazyProc, args ...uintptr) (uintptr, bool) {
	if p == nil || p.Find() != nil {
		return 0, false
	}
	r, _, _ := p.Call(args...)
	return r, true
}

// recoverCrash 兜底捕获 WndProc 或后台协程的意外异常，写入诊断日志而非让程序静默闪退。
func recoverCrash(where string) {
	if r := recover(); r != nil {
		logCrash(where, r, debug.Stack())
	}
}

func logCrash(where string, val any, stack []byte) {
	dir := dataDir
	if dir == "" {
		if base, err := os.UserConfigDir(); err == nil {
			dir = filepath.Join(base, "WinStacks")
		}
	}
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "crash.log")
	// 防止诊断日志无限膨胀（超过 128KB 时重置）
	if info, err := os.Stat(p); err == nil && info.Size() > 128*1024 {
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s (%s) panic: %v\n%s\n", time.Now().Format("2006-01-02 15:04:05"), appVersion, where, val, stack)
}

// moveLayeredWindow 仅通过 DWM 原子更新 WS_EX_LAYERED 窗口屏幕坐标，不重排 Z-order、不触发重绘，拖动彻底零闪烁。
func moveLayeredWindow(hwnd uintptr, x, y int32) {
	if hwnd == 0 {
		return
	}
	pt := POINT{x, y}
	pUpdateLayeredWindow.Call(hwnd, 0, uintptr(unsafe.Pointer(&pt)), 0, 0, 0, 0, 0, 0)
}

const gwlHwndParent = ^uintptr(7) // GWLP_HWNDPARENT (-8)

// desktopIconHost 返回当前承载桌面图标层 (SHELLDLL_DefView) 的顶层宿主窗口（Progman 或 WorkerW）。
// 以它作为叠放栏 Owner，可在启用 Wallpaper Engine / 元气桌面等动态壁纸时始终稳浮在壁纸上方而不被盖住，
// 同时依然保持在普通应用窗口下方且兼容 Win+D 显示桌面。
func desktopIconHost() uintptr {
	progman, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("Progman"))), 0)
	defCls := uintptr(unsafe.Pointer(u16("SHELLDLL_DefView")))
	if progman != 0 {
		if dv, _, _ := pFindWindowExW.Call(progman, 0, defCls, 0); dv != 0 {
			return progman
		}
	}
	workerCls := uintptr(unsafe.Pointer(u16("WorkerW")))
	var w uintptr
	for {
		w, _, _ = pFindWindowExW.Call(0, w, workerCls, 0)
		if w == 0 {
			break
		}
		if dv, _, _ := pFindWindowExW.Call(w, 0, defCls, 0); dv != 0 {
			return w
		}
	}
	return progman
}

// applyBackdrop 为 WS_EX_LAYERED 窗口配置 Win11 原生毛玻璃或纯透明背景。
// tint 格式为 0xAABBGGRR（注意 BBGGRR 顺序）。
func applyBackdrop(hwnd uintptr, accent uint32, tint uint32, rounded bool) {
	if hwnd == 0 {
		return
	}
	noBorder := uint32(0xFFFFFFFE) // DWMWA_COLOR_NONE
	safeCall(pDwmSetWindowAttribute, hwnd, 34, uintptr(unsafe.Pointer(&noBorder)), 4)

	pref := uint32(1) // DWMWCP_DONOTROUND
	if rounded {
		pref = 2 // DWMWCP_ROUND（Win11 原生圆角 + 柔阴影）
	}
	safeCall(pDwmSetWindowAttribute, hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4)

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
	safeCall(pSetWindowCompositionAttribute, hwnd, uintptr(unsafe.Pointer(&data)))
}

func registerClass(name string, style uint32, proc interface{}) *uint16 {
	cls := u16(name)
	cur, _, _ := pLoadCursorW.Call(0, IDC_ARROW)
	wc := WNDCLASSEXW{
		Style:         style,
		LpfnWndProc:   syscall.NewCallback(proc),
		HInstance:     hInstance,
		HCursor:       cur,
		LpszClassName: cls,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	return cls
}

// ---------- 菜单 ----------

type menuItem struct {
	ID       int
	Text     string
	Checked  bool
	Disabled bool
}

func trackMenu(owner uintptr, items []menuItem) int {
	m, _, _ := pCreatePopupMenu.Call()
	for _, it := range items {
		if it.ID == 0 {
			pAppendMenuW.Call(m, MF_SEPARATOR, 0, 0)
			continue
		}
		flags := uintptr(MF_STRING)
		if it.Checked {
			flags |= MF_CHECKED
		}
		if it.Disabled {
			flags |= MF_GRAYED
		}
		pAppendMenuW.Call(m, flags, uintptr(it.ID), uintptr(unsafe.Pointer(u16(it.Text))))
	}
	pt := cursorPos()
	pSetForegroundWindow.Call(owner)
	r, _, _ := pTrackPopupMenu.Call(m, TPM_RETURNCMD|TPM_RIGHTBUTTON|TPM_NONOTIFY, uintptr(pt.X), uintptr(pt.Y), 0, owner, 0)
	pPostMessageW.Call(owner, WM_NULL, 0, 0)
	pDestroyMenu.Call(m)
	return int(r)
}

// ---------- 内存修剪与中文拼音首字母（50 字节零依赖） ----------

func trimMemory() {
	debug.FreeOSMemory()
	// 通知 Windows 修剪本进程空闲物理工作集页，把后台常驻内存压到最低
	pSetProcessWorkingSetSize.Call(^uintptr(0), ^uintptr(0), ^uintptr(0))
}

var gbPinyinBounds = [23]struct {
	code uint16
	ch   byte
}{
	{0xB0A1, 'a'}, {0xB0C5, 'b'}, {0xB2C1, 'c'}, {0xB4EE, 'd'}, {0xB6EA, 'e'},
	{0xB7A2, 'f'}, {0xB8C1, 'g'}, {0xB9FE, 'h'}, {0xBBF7, 'j'}, {0xBFA6, 'k'},
	{0xC0AC, 'l'}, {0xC2E8, 'm'}, {0xC4C3, 'n'}, {0xC5B6, 'o'}, {0xC5BE, 'p'},
	{0xC6DA, 'q'}, {0xC8BB, 'r'}, {0xC8F6, 's'}, {0xCBFA, 't'}, {0xCDDA, 'w'},
	{0xCEF4, 'x'}, {0xD1B9, 'y'}, {0xD4D1, 'z'},
}

// pinyinInitials 将中英文字符串转为小写拼音首字母串（英文和数字原样保留），用于免切输入法秒搜。
func pinyinInitials(s string) string {
	u := syscall.StringToUTF16(s)
	if len(u) <= 1 {
		return ""
	}
	n, _, _ := pWideCharToMultiByte.Call(936, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), 0, 0, 0, 0)
	if n == 0 {
		return strings.ToLower(s)
	}
	buf := make([]byte, n)
	pWideCharToMultiByte.Call(936, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&buf[0])), n, 0, 0)
	var out strings.Builder
	out.Grow(len(buf))
	for i := 0; i < len(buf); {
		b := buf[i]
		if b < 0x80 {
			if b >= 'A' && b <= 'Z' {
				b += 32
			}
			out.WriteByte(b)
			i++
			continue
		}
		if i+1 >= len(buf) {
			break
		}
		code := uint16(b)<<8 | uint16(buf[i+1])
		i += 2
		if code >= 0xB0A1 && code <= 0xD7FA {
			for k := len(gbPinyinBounds) - 1; k >= 0; k-- {
				if code >= gbPinyinBounds[k].code {
					out.WriteByte(gbPinyinBounds[k].ch)
					break
				}
			}
		}
	}
	return out.String()
}

// droppedFiles 解析 WM_DROPFILES 拖入窗口的文件路径列表与精确落点坐标，并释放 HDROP。
func droppedFiles(hDrop uintptr) ([]string, POINT) {
	defer pDragFinish.Call(hDrop)
	var pt POINT
	pDragQueryPoint.Call(hDrop, uintptr(unsafe.Pointer(&pt)))
	cnt, _, _ := pDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
	if cnt == 0 || cnt > 64 {
		return nil, pt
	}
	res := make([]string, 0, cnt)
	var buf [520]uint16
	for i := uintptr(0); i < cnt; i++ {
		n, _, _ := pDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			res = append(res, syscall.UTF16ToString(buf[:n]))
		}
	}
	return res, pt
}
