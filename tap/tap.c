// WinStacks native Windows 11 taskbar transparency TAP (pure C, zero external deps, ~17 KB)
// Uses public Windows SDK xamlOM.h + WinRT IUIElement / VisualTreeHelper COM interfaces
// to control Taskbar.TaskbarBackground -> BackgroundFill & BackgroundStroke strictly on
// Explorer's XAML UI thread via a message-only HWND.
// Modes:
//   0 = System default (restore original Opacity & Visibility)
//   1 = Crystal clear  (hide BackgroundFill & BackgroundStroke)
//   2 = Frosted blur   (translucent BackgroundFill at 0.46 opacity, borderless)
// License: MIT

#define WIN32_LEAN_AND_MEAN
#include <windows.h>

typedef wchar_t *BSTR;
typedef void *HSTRING;
typedef unsigned long long InstanceHandle;
typedef const GUID *REFIID_C;
typedef const GUID *REFCLSID_C;

#ifndef E_POINTER
#define E_POINTER     ((HRESULT)0x80004003L)
#endif
#ifndef E_NOINTERFACE
#define E_NOINTERFACE ((HRESULT)0x80004002L)
#endif
#ifndef E_FAIL
#define E_FAIL        ((HRESULT)0x80004005L)
#endif
#ifndef E_OUTOFMEMORY
#define E_OUTOFMEMORY ((HRESULT)0x8007000EL)
#endif
#ifndef CLASS_E_NOAGGREGATION
#define CLASS_E_NOAGGREGATION ((HRESULT)0x80040110L)
#endif
#ifndef CLASS_E_CLASSNOTAVAILABLE
#define CLASS_E_CLASSNOTAVAILABLE ((HRESULT)0x80040111L)
#endif
#ifndef STDMETHODCALLTYPE
#define STDMETHODCALLTYPE __stdcall
#endif
#ifndef HWND_MESSAGE
#define HWND_MESSAGE ((HWND)-3)
#endif

#define WM_WINSTACKS_APPLY (WM_APP + 1)
#define TIMER_KEEP_STYLE   1

typedef struct IUnknown_C IUnknown_C;
typedef struct IUnknownVtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IUnknown_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IUnknown_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IUnknown_C *This);
} IUnknownVtbl_C;
struct IUnknown_C { const IUnknownVtbl_C *lpVtbl; };

typedef struct IInspectable_C IInspectable_C;
typedef struct IInspectableVtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IInspectable_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IInspectable_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IInspectable_C *This);
    HRESULT (STDMETHODCALLTYPE *GetIids)(IInspectable_C *This, ULONG *iidCount, GUID **iids);
    HRESULT (STDMETHODCALLTYPE *GetRuntimeClassName)(IInspectable_C *This, HSTRING *className);
    HRESULT (STDMETHODCALLTYPE *GetTrustLevel)(IInspectable_C *This, int *trustLevel);
} IInspectableVtbl_C;
struct IInspectable_C { const IInspectableVtbl_C *lpVtbl; };

typedef struct IClassFactory_C IClassFactory_C;
typedef struct IClassFactoryVtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IClassFactory_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IClassFactory_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IClassFactory_C *This);
    HRESULT (STDMETHODCALLTYPE *CreateInstance)(IClassFactory_C *This, IUnknown_C *pOuter, REFIID_C riid, void **ppv);
    HRESULT (STDMETHODCALLTYPE *LockServer)(IClassFactory_C *This, BOOL fLock);
} IClassFactoryVtbl_C;
struct IClassFactory_C { const IClassFactoryVtbl_C *lpVtbl; };

// Dynamic combase.dll WinRT helpers (zero import lib deps)
typedef HRESULT (WINAPI *PFN_WindowsCreateString)(const wchar_t *, UINT32, HSTRING *);
typedef HRESULT (WINAPI *PFN_WindowsDeleteString)(HSTRING);
typedef const wchar_t *(WINAPI *PFN_WindowsGetStringRawBuffer)(HSTRING, UINT32 *);
typedef HRESULT (WINAPI *PFN_RoGetActivationFactory)(HSTRING, REFIID_C, void **);

static PFN_WindowsCreateString       g_pWinCreateStr = NULL;
static PFN_WindowsDeleteString       g_pWinDeleteStr = NULL;
static PFN_WindowsGetStringRawBuffer g_pWinGetStrRaw = NULL;
static PFN_RoGetActivationFactory    g_pRoGetFactory = NULL;

static void ensureRuntimeFuncs(void) {
    if (!g_pRoGetFactory) {
        HMODULE h = GetModuleHandleW(L"combase.dll");
        if (!h) h = LoadLibraryW(L"combase.dll");
        if (h) {
            g_pWinCreateStr = (PFN_WindowsCreateString)GetProcAddress(h, "WindowsCreateString");
            g_pWinDeleteStr = (PFN_WindowsDeleteString)GetProcAddress(h, "WindowsDeleteString");
            g_pWinGetStrRaw = (PFN_WindowsGetStringRawBuffer)GetProcAddress(h, "WindowsGetStringRawBuffer");
            g_pRoGetFactory = (PFN_RoGetActivationFactory)GetProcAddress(h, "RoGetActivationFactory");
        }
    }
}

static UINT32 wlen(const wchar_t *s) {
    UINT32 n = 0;
    if (s) while (s[n]) n++;
    return n;
}

typedef struct SourceInfo {
    BSTR FileName;
    unsigned int LineNumber;
    unsigned int ColumnNumber;
    unsigned int CharPosition;
    BSTR Hash;
} SourceInfo;

typedef struct ParentChildRelation {
    InstanceHandle Parent;
    InstanceHandle Child;
    unsigned int ChildIndex;
} ParentChildRelation;

typedef struct VisualElement {
    InstanceHandle Handle;
    SourceInfo SrcInfo;
    BSTR Type;
    BSTR Name;
    unsigned int NumChildren;
} VisualElement;

typedef struct IVisualTreeServiceCallback2_C IVisualTreeServiceCallback2_C;
typedef struct IVisualTreeService2_C IVisualTreeService2_C;
typedef struct IXamlDiagnostics_C IXamlDiagnostics_C;
typedef struct IObjectWithSite_C IObjectWithSite_C;

typedef struct IVisualTreeServiceCallback2Vtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IVisualTreeServiceCallback2_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IVisualTreeServiceCallback2_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IVisualTreeServiceCallback2_C *This);
    HRESULT (STDMETHODCALLTYPE *OnVisualTreeChange)(
        IVisualTreeServiceCallback2_C *This,
        const ParentChildRelation *relation,
        const VisualElement *element,
        int mutationType);
    HRESULT (STDMETHODCALLTYPE *OnElementStateChanged)(
        IVisualTreeServiceCallback2_C *This,
        InstanceHandle element,
        int elementState,
        LPCWSTR context);
} IVisualTreeServiceCallback2Vtbl_C;
struct IVisualTreeServiceCallback2_C { const IVisualTreeServiceCallback2Vtbl_C *lpVtbl; };

typedef struct IVisualTreeService2Vtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IVisualTreeService2_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IVisualTreeService2_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IVisualTreeService2_C *This);
    HRESULT (STDMETHODCALLTYPE *AdviseVisualTreeChange)(IVisualTreeService2_C *This, IVisualTreeServiceCallback2_C *pCallback);
    HRESULT (STDMETHODCALLTYPE *UnadviseVisualTreeChange)(IVisualTreeService2_C *This, IVisualTreeServiceCallback2_C *pCallback);
} IVisualTreeService2Vtbl_C;
struct IVisualTreeService2_C { const IVisualTreeService2Vtbl_C *lpVtbl; };

typedef struct IXamlDiagnosticsVtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IXamlDiagnostics_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IXamlDiagnostics_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IXamlDiagnostics_C *This);
    HRESULT (STDMETHODCALLTYPE *GetDispatcher)(IXamlDiagnostics_C *This, IInspectable_C **ppDisp);
    HRESULT (STDMETHODCALLTYPE *GetUiLayer)(IXamlDiagnostics_C *This, IInspectable_C **ppLayer);
    HRESULT (STDMETHODCALLTYPE *GetApplication)(IXamlDiagnostics_C *This, IInspectable_C **ppApp);
    HRESULT (STDMETHODCALLTYPE *GetIInspectableFromHandle)(IXamlDiagnostics_C *This, InstanceHandle h, IInspectable_C **ppInst);
    HRESULT (STDMETHODCALLTYPE *GetHandleFromIInspectable)(IXamlDiagnostics_C *This, IInspectable_C *pInst, InstanceHandle *pHandle);
    HRESULT (STDMETHODCALLTYPE *HitTest)(IXamlDiagnostics_C *This, RECT rc, unsigned int *pCount, InstanceHandle **ppHandles);
    HRESULT (STDMETHODCALLTYPE *RegisterInstance)(IXamlDiagnostics_C *This, IInspectable_C *pInst, InstanceHandle *pHandle);
    HRESULT (STDMETHODCALLTYPE *GetInitializationData)(IXamlDiagnostics_C *This, BSTR *pData);
} IXamlDiagnosticsVtbl_C;
struct IXamlDiagnostics_C { const IXamlDiagnosticsVtbl_C *lpVtbl; };

typedef struct IObjectWithSiteVtbl_C {
    HRESULT (STDMETHODCALLTYPE *QueryInterface)(IObjectWithSite_C *This, REFIID_C riid, void **ppv);
    ULONG   (STDMETHODCALLTYPE *AddRef)(IObjectWithSite_C *This);
    ULONG   (STDMETHODCALLTYPE *Release)(IObjectWithSite_C *This);
    HRESULT (STDMETHODCALLTYPE *SetSite)(IObjectWithSite_C *This, IUnknown_C *pUnkSite);
    HRESULT (STDMETHODCALLTYPE *GetSite)(IObjectWithSite_C *This, REFIID_C riid, void **ppvSite);
} IObjectWithSiteVtbl_C;
struct IObjectWithSite_C { const IObjectWithSiteVtbl_C *lpVtbl; };

// Verified Windows SDK 10.0.16299.0 vtable signatures
typedef HRESULT (STDMETHODCALLTYPE *PFN_VTH_GetChild)(IInspectable_C *, IUnknown_C *, INT32, IInspectable_C **);
typedef HRESULT (STDMETHODCALLTYPE *PFN_VTH_GetChildrenCount)(IInspectable_C *, IUnknown_C *, INT32 *);
typedef HRESULT (STDMETHODCALLTYPE *PFN_FE_GetName)(IInspectable_C *, HSTRING *);
typedef HRESULT (STDMETHODCALLTYPE *PFN_UIE_GetOpacity)(IInspectable_C *, double *);
typedef HRESULT (STDMETHODCALLTYPE *PFN_UIE_PutOpacity)(IInspectable_C *, double);
typedef HRESULT (STDMETHODCALLTYPE *PFN_UIE_GetVisibility)(IInspectable_C *, INT32 *);
typedef HRESULT (STDMETHODCALLTYPE *PFN_UIE_PutVisibility)(IInspectable_C *, INT32);

// WinStacks TAP CLSID: {7B94A2FC-6C3D-4E58-9A1B-3F82D4C6E90F}
static const GUID CLSID_WinStacksTAP =
    {0x7b94a2fc, 0x6c3d, 0x4e58, {0x9a, 0x1b, 0x3f, 0x82, 0xd4, 0xc6, 0xe9, 0x0f}};
static const GUID IID_IUnknown_C =
    {0x00000000, 0x0000, 0x0000, {0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const GUID IID_IClassFactory_C =
    {0x00000001, 0x0000, 0x0000, {0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const GUID IID_IObjectWithSite_C =
    {0xfc4801a3, 0x2ba9, 0x11cf, {0xa2, 0x29, 0x00, 0xaa, 0x00, 0x3d, 0x73, 0x52}};
static const GUID IID_IVisualTreeServiceCallback_C =
    {0xaa7a8931, 0x80e4, 0x4fec, {0x8f, 0x3b, 0x55, 0x3f, 0x87, 0xb4, 0x96, 0x6e}};
static const GUID IID_IVisualTreeServiceCallback2_C =
    {0xbad9eb88, 0xae77, 0x4397, {0xb9, 0x48, 0x5f, 0xa2, 0xdb, 0x0a, 0x19, 0xea}};
static const GUID IID_IVisualTreeService2_C =
    {0x130f5136, 0xec43, 0x4f61, {0x89, 0xc7, 0x98, 0x01, 0xa3, 0x6d, 0x2e, 0x95}};
static const GUID IID_IXamlDiagnostics_C =
    {0x18c9e2b6, 0x3f43, 0x4116, {0x9f, 0x2b, 0xff, 0x93, 0x5d, 0x77, 0x70, 0xd2}};
static const GUID IID_IVisualTreeHelperStatics_C =
    {0xe75758c4, 0xd25d, 0x4b1d, {0x97, 0x1f, 0x59, 0x6f, 0x17, 0xf1, 0x2b, 0xaa}};
static const GUID IID_IFrameworkElement_C =
    {0xa391d09b, 0x4a99, 0x4b7c, {0x9d, 0x8d, 0x6f, 0xa5, 0xd0, 0x1f, 0x6f, 0xbf}};
static const GUID IID_IUIElement_C =
    {0x676d0be9, 0xb65c, 0x41c6, {0xba, 0x40, 0x58, 0xcf, 0x87, 0xf2, 0x01, 0xc1}};
static const GUID IID_IDependencyObject_C =
    {0x5c526665, 0xf60e, 0x4912, {0xaf, 0x59, 0x5f, 0xe0, 0x68, 0x0f, 0x08, 0x9d}};

static int guidEqual(const GUID *a, const GUID *b) {
    const unsigned int *pa = (const unsigned int *)a;
    const unsigned int *pb = (const unsigned int *)b;
    return pa[0] == pb[0] && pa[1] == pb[1] && pa[2] == pb[2] && pa[3] == pb[3];
}

static int wstrEq(const wchar_t *a, const wchar_t *b) {
    if (!a || !b) return 0;
    while (*a && *b) {
        if (*a != *b) return 0;
        a++; b++;
    }
    return *a == 0 && *b == 0;
}

static int wstrContains(const wchar_t *hay, const wchar_t *needle) {
    if (!hay || !needle || !*needle) return 0;
    for (const wchar_t *p = hay; *p; p++) {
        const wchar_t *a = p, *b = needle;
        while (*a && *b && *a == *b) { a++; b++; }
        if (*b == 0) return 1;
    }
    return 0;
}

// Fixed 64-byte shared memory control block mapped by WinStacks.exe
// mode: 0 = default (restore), 1 = crystal clear, 2 = frosted translucent blur
typedef struct SharedControl {
    volatile LONG mode;         // 0
    volatile LONG targetCount;  // 4
    volatile LONG active;       // 8
    volatile LONG explorerPid;  // 12
    volatile LONG frameCount;   // 16
    volatile LONG applyCount;   // 20
    volatile LONG lastHr;       // 24
    volatile LONG reserved[9];  // 28..63
} SharedControl;

#define SHARED_MEM_NAME  L"Local\\WinStacks.TBStateV1"
#define SHARED_EVT_NAME  L"Local\\WinStacks.TBCtlV1"
#define SHARED_MEM_BYTES 64

#define MAX_SESSIONS 16
#define MAX_TARGETS  64

typedef struct TargetElem {
    InstanceHandle handle;
    IInspectable_C *uiElem; // IUIElement*, owned & accessed ONLY on session's XAML UI thread
    double origOpacity;
    INT32 origVis;
    int isStroke;           // 1 = BackgroundStroke, 0 = BackgroundFill
    int savedOrig;
    int modified;
} TargetElem;

typedef struct TapSession TapSession;

typedef struct CallbackObj {
    IVisualTreeServiceCallback2_C iface;
    LONG refCount;
    TapSession *sess;
} CallbackObj;

struct TapSession {
    int inUse;
    IVisualTreeService2_C *vts;
    IXamlDiagnostics_C *xd;
    CallbackObj *cb;
    HWND msgHwnd;
    DWORD uiTid;
    int timerOn;
    TargetElem targets[MAX_TARGETS];
    int targetCount;
    int frameCount;
};

static HINSTANCE g_hInst = NULL;
static CRITICAL_SECTION g_cs;
static LONG g_dllRefs = 0;
static TapSession *g_sessions[MAX_SESSIONS];
static int g_wndClassReg = 0;

static HANDLE g_hMap = NULL;
static SharedControl *g_ctl = NULL;
static HANDLE g_hEvent = NULL;
static HANDLE g_hStopEvent = NULL;
static HANDLE g_hWorker = NULL;

static void openSharedControl(void) {
    if (!g_hMap) {
        g_hMap = OpenFileMappingW(FILE_MAP_ALL_ACCESS, FALSE, SHARED_MEM_NAME);
        if (g_hMap) {
            g_ctl = (SharedControl *)MapViewOfFile(g_hMap, FILE_MAP_ALL_ACCESS, 0, 0, SHARED_MEM_BYTES);
        }
    }
    if (!g_hEvent) {
        g_hEvent = OpenEventW(SYNCHRONIZE, FALSE, SHARED_EVT_NAME);
    }
}

static void updateSharedStatsLocked(void) {
    openSharedControl();
    if (!g_ctl) return;
    LONG tc = 0, fc = 0, act = 0;
    for (int i = 0; i < MAX_SESSIONS; i++) {
        TapSession *s = g_sessions[i];
        if (s && s->inUse) {
            act = 1;
            tc += s->targetCount;
            fc += s->frameCount;
        }
    }
    InterlockedExchange(&g_ctl->targetCount, tc);
    InterlockedExchange(&g_ctl->frameCount, fc);
    InterlockedExchange(&g_ctl->explorerPid, (LONG)GetCurrentProcessId());
    InterlockedExchange(&g_ctl->active, act);
}

static LONG currentDesiredMode(void) {
    openSharedControl();
    if (g_ctl) return g_ctl->mode;
    return 0;
}

// Runs STRICTLY on the XAML UI thread that owns t->uiElem.
static void applyTargetOnUI(TargetElem *t, LONG mode) {
    if (!t || !t->uiElem) return;
    void **vt = *(void ***)t->uiElem;
    PFN_UIE_GetOpacity    fnGetOp  = (PFN_UIE_GetOpacity)vt[9];
    PFN_UIE_PutOpacity    fnPutOp  = (PFN_UIE_PutOpacity)vt[10];
    PFN_UIE_GetVisibility fnGetVis = (PFN_UIE_GetVisibility)vt[21];
    PFN_UIE_PutVisibility fnPutVis = (PFN_UIE_PutVisibility)vt[22];

    if (mode == 1 || mode == 2) {
        if (!t->savedOrig) {
            double op = 1.0;
            INT32 vis = 0;
            if (SUCCEEDED(fnGetOp(t->uiElem, &op))) t->origOpacity = op; else t->origOpacity = 1.0;
            if (SUCCEEDED(fnGetVis(t->uiElem, &vis))) t->origVis = vis; else t->origVis = 0;
            t->savedOrig = 1;
        }
        HRESULT hr1 = S_OK, hr2 = S_OK;
        if (mode == 1 || t->isStroke) {
            // Crystal clear (or border hairline in blur mode): fully hide
            hr1 = fnPutOp(t->uiElem, 0.0);
            hr2 = fnPutVis(t->uiElem, 1); // Visibility.Collapsed
        } else {
            // Mode 2 (frosted blur) on BackgroundFill: translucent native Acrylic backdrop
            hr1 = fnPutVis(t->uiElem, 0); // Visibility.Visible
            hr2 = fnPutOp(t->uiElem, 0.44);
        }
        t->modified = 1;
        if (g_ctl) {
            InterlockedExchange(&g_ctl->lastHr, (LONG)(FAILED(hr1) ? hr1 : hr2));
            InterlockedIncrement(&g_ctl->applyCount);
        }
    } else if (t->modified) {
        double op = t->savedOrig ? t->origOpacity : 1.0;
        INT32 vis = t->savedOrig ? t->origVis : 0;
        HRESULT hr1 = fnPutVis(t->uiElem, vis);
        HRESULT hr2 = fnPutOp(t->uiElem, op);
        t->modified = 0;
        if (g_ctl) {
            InterlockedExchange(&g_ctl->lastHr, (LONG)(FAILED(hr1) ? hr1 : hr2));
            InterlockedIncrement(&g_ctl->applyCount);
        }
    }
}

static void applySessionOnUI(TapSession *s, LONG mode) {
    if (!s || !s->inUse) return;
    for (int i = 0; i < s->targetCount; i++) {
        applyTargetOnUI(&s->targets[i], mode);
    }
    if (s->msgHwnd) {
        if ((mode == 1 || mode == 2) && !s->timerOn) {
            SetTimer(s->msgHwnd, TIMER_KEEP_STYLE, 800, NULL);
            s->timerOn = 1;
        } else if (mode == 0 && s->timerOn) {
            KillTimer(s->msgHwnd, TIMER_KEEP_STYLE);
            s->timerOn = 0;
        }
    }
    EnterCriticalSection(&g_cs);
    updateSharedStatsLocked();
    LeaveCriticalSection(&g_cs);
}

static LRESULT CALLBACK tapMsgWndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    if (msg == WM_WINSTACKS_APPLY || msg == WM_TIMER) {
        TapSession *s = (TapSession *)GetWindowLongPtrW(hwnd, GWLP_USERDATA);
        if (s && s->inUse) {
            LONG mode = (msg == WM_WINSTACKS_APPLY) ? (LONG)wp : currentDesiredMode();
            applySessionOnUI(s, mode);
        }
        return 0;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

static void ensureMsgWindowOnUI(TapSession *s) {
    if (!s || s->msgHwnd) return;
    EnterCriticalSection(&g_cs);
    if (!g_wndClassReg) {
        WNDCLASSEXW wc;
        ZeroMemory(&wc, sizeof(wc));
        wc.cbSize = sizeof(wc);
        wc.lpfnWndProc = tapMsgWndProc;
        wc.hInstance = g_hInst;
        wc.lpszClassName = L"WinStacksTapMsgV1";
        RegisterClassExW(&wc);
        g_wndClassReg = 1;
    }
    LeaveCriticalSection(&g_cs);

    HWND h = CreateWindowExW(0, L"WinStacksTapMsgV1", L"", 0, 0, 0, 0, 0, HWND_MESSAGE, NULL, g_hInst, NULL);
    if (h) {
        SetWindowLongPtrW(h, GWLP_USERDATA, (LONG_PTR)s);
        EnterCriticalSection(&g_cs);
        s->msgHwnd = h;
        s->uiTid = GetCurrentThreadId();
        LeaveCriticalSection(&g_cs);
    }
}

static void addTargetOnUI(TapSession *s, InstanceHandle h, int isStroke, IInspectable_C *objOpt) {
    if (!s || !h) return;
    ensureMsgWindowOnUI(s);

    for (int i = 0; i < s->targetCount; i++) {
        if (s->targets[i].handle == h) {
            s->targets[i].isStroke = isStroke;
            applyTargetOnUI(&s->targets[i], currentDesiredMode());
            return;
        }
    }
    if (s->targetCount >= MAX_TARGETS) return;

    IInspectable_C *insp = objOpt;
    int needReleaseInsp = 0;
    if (!insp && s->xd) {
        if (SUCCEEDED(s->xd->lpVtbl->GetIInspectableFromHandle(s->xd, h, &insp)) && insp) {
            needReleaseInsp = 1;
        }
    }
    if (!insp) return;

    IInspectable_C *uiElem = NULL;
    HRESULT hr = insp->lpVtbl->QueryInterface(insp, &IID_IUIElement_C, (void **)&uiElem);
    if (needReleaseInsp) insp->lpVtbl->Release(insp);
    if (FAILED(hr) || !uiElem) return;

    EnterCriticalSection(&g_cs);
    int idx = s->targetCount++;
    TargetElem *t = &s->targets[idx];
    t->handle = h;
    t->uiElem = uiElem;
    t->origOpacity = 1.0;
    t->origVis = 0;
    t->isStroke = isStroke;
    t->savedOrig = 0;
    t->modified = 0;
    updateSharedStatsLocked();
    LeaveCriticalSection(&g_cs);

    LONG m = currentDesiredMode();
    applyTargetOnUI(t, m);
    if ((m == 1 || m == 2) && s->msgHwnd && !s->timerOn) {
        SetTimer(s->msgHwnd, TIMER_KEEP_STYLE, 800, NULL);
        s->timerOn = 1;
    }
}

static void removeTargetOnUI(TapSession *s, InstanceHandle h) {
    if (!s || !h) return;
    IInspectable_C *toRelease = NULL;
    EnterCriticalSection(&g_cs);
    for (int i = 0; i < s->targetCount; i++) {
        if (s->targets[i].handle == h) {
            toRelease = s->targets[i].uiElem;
            s->targets[i] = s->targets[s->targetCount - 1];
            s->targetCount--;
            updateSharedStatsLocked();
            break;
        }
    }
    LeaveCriticalSection(&g_cs);
    if (toRelease) toRelease->lpVtbl->Release(toRelease);
}

// Worker thread NEVER touches COM or XAML directly: it only waits for WinStacks.TBCtlV1
// and posts WM_WINSTACKS_APPLY to each session's UI-thread message-only HWND.
static DWORD WINAPI controlThreadProc(LPVOID param) {
    (void)param;
    LONG lastMode = -1;
    for (;;) {
        openSharedControl();
        LONG m = currentDesiredMode();
        if (m != lastMode) {
            lastMode = m;
            HWND hwnds[MAX_SESSIONS];
            int n = 0;
            EnterCriticalSection(&g_cs);
            for (int i = 0; i < MAX_SESSIONS; i++) {
                if (g_sessions[i] && g_sessions[i]->inUse && g_sessions[i]->msgHwnd) {
                    hwnds[n++] = g_sessions[i]->msgHwnd;
                }
            }
            updateSharedStatsLocked();
            LeaveCriticalSection(&g_cs);
            for (int i = 0; i < n; i++) {
                PostMessageW(hwnds[i], WM_WINSTACKS_APPLY, (WPARAM)m, 0);
            }
        }

        HANDLE waits[2];
        DWORD cnt = 1;
        waits[0] = g_hStopEvent;
        if (g_hEvent) {
            waits[1] = g_hEvent;
            cnt = 2;
        }
        DWORD r = WaitForMultipleObjects(cnt, waits, FALSE, 1000);
        if (r == WAIT_OBJECT_0) break;
    }
    return 0;
}

static void ensureWorkerLocked(void) {
    if (!g_hStopEvent) g_hStopEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
    if (!g_hWorker && g_hStopEvent) g_hWorker = CreateThread(NULL, 0, controlThreadProc, NULL, 0, NULL);
}

static IInspectable_C *getVthStatics(void) {
    ensureRuntimeFuncs();
    if (!g_pWinCreateStr || !g_pRoGetFactory) return NULL;
    const wchar_t *cls = L"Windows.UI.Xaml.Media.VisualTreeHelper";
    HSTRING hs = NULL;
    if (FAILED(g_pWinCreateStr(cls, wlen(cls), &hs)) || !hs) return NULL;
    IInspectable_C *vth = NULL;
    g_pRoGetFactory(hs, &IID_IVisualTreeHelperStatics_C, (void **)&vth);
    if (g_pWinDeleteStr) g_pWinDeleteStr(hs);
    return vth;
}

static void scanBackgroundSubtree(TapSession *s, IInspectable_C *vth, IInspectable_C *node, int depth) {
    if (!node || depth > 5) return;
    IInspectable_C *fe = NULL;
    if (SUCCEEDED(node->lpVtbl->QueryInterface(node, &IID_IFrameworkElement_C, (void **)&fe)) && fe) {
        void **feVtbl = *(void ***)fe;
        HSTRING hName = NULL;
        if (SUCCEEDED(((PFN_FE_GetName)feVtbl[33])(fe, &hName)) && hName) {
            UINT32 nl = 0;
            const wchar_t *nm = g_pWinGetStrRaw ? g_pWinGetStrRaw(hName, &nl) : NULL;
            if (nm) {
                int isFill = wstrEq(nm, L"BackgroundFill");
                int isStroke = wstrEq(nm, L"BackgroundStroke");
                if (isFill || isStroke) {
                    InstanceHandle h = 0;
                    if (s->xd) {
                        if (FAILED(s->xd->lpVtbl->GetHandleFromIInspectable(s->xd, node, &h)) || !h) {
                            s->xd->lpVtbl->RegisterInstance(s->xd, node, &h);
                        }
                    }
                    if (h) addTargetOnUI(s, h, isStroke, node);
                }
            }
            if (g_pWinDeleteStr) g_pWinDeleteStr(hName);
        }
        fe->lpVtbl->Release(fe);
    }

    IUnknown_C *dep = NULL;
    if (FAILED(node->lpVtbl->QueryInterface(node, &IID_IDependencyObject_C, (void **)&dep)) || !dep) return;
    void **vthVtbl = *(void ***)vth;
    INT32 cnt = 0;
    if (SUCCEEDED(((PFN_VTH_GetChildrenCount)vthVtbl[11])(vth, dep, &cnt)) && cnt > 0) {
        if (cnt > 16) cnt = 16;
        for (INT32 i = 0; i < cnt; i++) {
            IInspectable_C *ch = NULL;
            if (SUCCEEDED(((PFN_VTH_GetChild)vthVtbl[10])(vth, dep, i, &ch)) && ch) {
                scanBackgroundSubtree(s, vth, ch, depth + 1);
                ch->lpVtbl->Release(ch);
            }
        }
    }
    dep->lpVtbl->Release(dep);
}

static void scanFromHandle(TapSession *s, InstanceHandle h) {
    if (!s || !s->xd || !h) return;
    IInspectable_C *vth = getVthStatics();
    if (!vth) return;
    IInspectable_C *cur = NULL;
    if (SUCCEEDED(s->xd->lpVtbl->GetIInspectableFromHandle(s->xd, h, &cur)) && cur) {
        scanBackgroundSubtree(s, vth, cur, 0);
        cur->lpVtbl->Release(cur);
    }
    vth->lpVtbl->Release(vth);
}

static HRESULT STDMETHODCALLTYPE cb_QueryInterface(IVisualTreeServiceCallback2_C *This, REFIID_C riid, void **ppv) {
    if (!ppv) return E_POINTER;
    if (guidEqual(riid, &IID_IUnknown_C) ||
        guidEqual(riid, &IID_IVisualTreeServiceCallback_C) ||
        guidEqual(riid, &IID_IVisualTreeServiceCallback2_C)) {
        *ppv = This;
        This->lpVtbl->AddRef(This);
        return S_OK;
    }
    *ppv = NULL;
    return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE cb_AddRef(IVisualTreeServiceCallback2_C *This) {
    CallbackObj *o = (CallbackObj *)This;
    return (ULONG)InterlockedIncrement(&o->refCount);
}

static ULONG STDMETHODCALLTYPE cb_Release(IVisualTreeServiceCallback2_C *This) {
    CallbackObj *o = (CallbackObj *)This;
    LONG r = InterlockedDecrement(&o->refCount);
    if (r == 0) {
        HeapFree(GetProcessHeap(), 0, o);
        InterlockedDecrement(&g_dllRefs);
    }
    return (ULONG)r;
}

static HRESULT STDMETHODCALLTYPE cb_OnVisualTreeChange(
    IVisualTreeServiceCallback2_C *This,
    const ParentChildRelation *rel,
    const VisualElement *elem,
    int mutationType)
{
    CallbackObj *o = (CallbackObj *)This;
    if (!o || !o->sess || !rel || !elem || !elem->Handle) return S_OK;
    TapSession *s = o->sess;
    if (!s->inUse) return S_OK;

    if (mutationType == 0) {
        if (elem->Name) {
            int isFill = wstrEq(elem->Name, L"BackgroundFill");
            int isStroke = wstrEq(elem->Name, L"BackgroundStroke");
            if (isFill || isStroke) {
                addTargetOnUI(s, elem->Handle, isStroke, NULL);
                return S_OK;
            }
        }
        if ((elem->Type && (wstrContains(elem->Type, L"TaskbarFrame") || wstrContains(elem->Type, L"TaskbarBackground"))) ||
            (elem->Name && (wstrEq(elem->Name, L"TaskbarFrame") || wstrEq(elem->Name, L"BackgroundControl")))) {
            EnterCriticalSection(&g_cs);
            s->frameCount++;
            updateSharedStatsLocked();
            LeaveCriticalSection(&g_cs);
            scanFromHandle(s, elem->Handle);
        }
    } else if (mutationType == 1) {
        removeTargetOnUI(s, elem->Handle);
    }
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE cb_OnElementStateChanged(
    IVisualTreeServiceCallback2_C *This,
    InstanceHandle element,
    int elementState,
    LPCWSTR context)
{
    (void)This; (void)element; (void)elementState; (void)context;
    return S_OK;
}

static const IVisualTreeServiceCallback2Vtbl_C g_cbVtbl = {
    cb_QueryInterface,
    cb_AddRef,
    cb_Release,
    cb_OnVisualTreeChange,
    cb_OnElementStateChanged
};

typedef struct TapObj {
    IObjectWithSite_C iface;
    LONG refCount;
    IUnknown_C *site;
} TapObj;

static HRESULT STDMETHODCALLTYPE tap_QueryInterface(IObjectWithSite_C *This, REFIID_C riid, void **ppv) {
    if (!ppv) return E_POINTER;
    if (guidEqual(riid, &IID_IUnknown_C) || guidEqual(riid, &IID_IObjectWithSite_C)) {
        *ppv = This;
        This->lpVtbl->AddRef(This);
        return S_OK;
    }
    *ppv = NULL;
    return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE tap_AddRef(IObjectWithSite_C *This) {
    TapObj *o = (TapObj *)This;
    return (ULONG)InterlockedIncrement(&o->refCount);
}

static ULONG STDMETHODCALLTYPE tap_Release(IObjectWithSite_C *This) {
    TapObj *o = (TapObj *)This;
    LONG r = InterlockedDecrement(&o->refCount);
    if (r == 0) {
        if (o->site) { o->site->lpVtbl->Release(o->site); o->site = NULL; }
        HeapFree(GetProcessHeap(), 0, o);
        InterlockedDecrement(&g_dllRefs);
    }
    return (ULONG)r;
}

static HRESULT STDMETHODCALLTYPE tap_SetSite(IObjectWithSite_C *This, IUnknown_C *pUnkSite) {
    TapObj *o = (TapObj *)This;
    if (o->site) { o->site->lpVtbl->Release(o->site); o->site = NULL; }
    if (!pUnkSite) return S_OK;

    o->site = pUnkSite;
    o->site->lpVtbl->AddRef(o->site);

    IVisualTreeService2_C *vts = NULL;
    IXamlDiagnostics_C *xd = NULL;
    if (FAILED(pUnkSite->lpVtbl->QueryInterface(pUnkSite, &IID_IVisualTreeService2_C, (void **)&vts)) || !vts) {
        return E_FAIL;
    }
    pUnkSite->lpVtbl->QueryInterface(pUnkSite, &IID_IXamlDiagnostics_C, (void **)&xd);

    TapSession *s = (TapSession *)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(TapSession));
    CallbackObj *cb = (CallbackObj *)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(CallbackObj));
    if (!s || !cb) {
        if (s) HeapFree(GetProcessHeap(), 0, s);
        if (cb) HeapFree(GetProcessHeap(), 0, cb);
        if (xd) xd->lpVtbl->Release(xd);
        vts->lpVtbl->Release(vts);
        return E_OUTOFMEMORY;
    }
    cb->iface.lpVtbl = &g_cbVtbl;
    cb->refCount = 1;
    cb->sess = s;
    InterlockedIncrement(&g_dllRefs);

    s->inUse = 1;
    s->vts = vts;
    s->xd = xd;
    s->cb = cb;

    EnterCriticalSection(&g_cs);
    for (int i = 0; i < MAX_SESSIONS; i++) {
        if (!g_sessions[i]) { g_sessions[i] = s; break; }
    }
    ensureWorkerLocked();
    updateSharedStatsLocked();
    LeaveCriticalSection(&g_cs);

    vts->lpVtbl->AdviseVisualTreeChange(vts, &cb->iface);
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE tap_GetSite(IObjectWithSite_C *This, REFIID_C riid, void **ppvSite) {
    TapObj *o = (TapObj *)This;
    if (!ppvSite) return E_POINTER;
    if (!o->site) { *ppvSite = NULL; return E_FAIL; }
    return o->site->lpVtbl->QueryInterface(o->site, riid, ppvSite);
}

static const IObjectWithSiteVtbl_C g_tapVtbl = {
    tap_QueryInterface,
    tap_AddRef,
    tap_Release,
    tap_SetSite,
    tap_GetSite
};

typedef struct FactoryObj { IClassFactory_C iface; } FactoryObj;

static HRESULT STDMETHODCALLTYPE cf_QueryInterface(IClassFactory_C *This, REFIID_C riid, void **ppv) {
    if (!ppv) return E_POINTER;
    if (guidEqual(riid, &IID_IUnknown_C) || guidEqual(riid, &IID_IClassFactory_C)) {
        *ppv = This;
        return S_OK;
    }
    *ppv = NULL;
    return E_NOINTERFACE;
}
static ULONG STDMETHODCALLTYPE cf_AddRef(IClassFactory_C *This) { (void)This; return 2; }
static ULONG STDMETHODCALLTYPE cf_Release(IClassFactory_C *This) { (void)This; return 1; }
static HRESULT STDMETHODCALLTYPE cf_CreateInstance(IClassFactory_C *This, IUnknown_C *pOuter, REFIID_C riid, void **ppv) {
    (void)This;
    if (!ppv) return E_POINTER;
    *ppv = NULL;
    if (pOuter) return CLASS_E_NOAGGREGATION;
    TapObj *o = (TapObj *)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(TapObj));
    if (!o) return E_OUTOFMEMORY;
    o->iface.lpVtbl = &g_tapVtbl;
    o->refCount = 1;
    InterlockedIncrement(&g_dllRefs);
    HRESULT hr = o->iface.lpVtbl->QueryInterface(&o->iface, riid, ppv);
    o->iface.lpVtbl->Release(&o->iface);
    return hr;
}
static HRESULT STDMETHODCALLTYPE cf_LockServer(IClassFactory_C *This, BOOL fLock) {
    (void)This;
    if (fLock) InterlockedIncrement(&g_dllRefs);
    else InterlockedDecrement(&g_dllRefs);
    return S_OK;
}
static const IClassFactoryVtbl_C g_cfVtbl = {
    cf_QueryInterface, cf_AddRef, cf_Release, cf_CreateInstance, cf_LockServer
};
static FactoryObj g_factory = { { &g_cfVtbl } };

__declspec(dllexport) HRESULT STDMETHODCALLTYPE DllGetClassObject(REFCLSID_C rclsid, REFIID_C riid, LPVOID *ppv) {
    if (!ppv) return E_POINTER;
    *ppv = NULL;
    if (!guidEqual(rclsid, &CLSID_WinStacksTAP)) return CLASS_E_CLASSNOTAVAILABLE;
    return g_factory.iface.lpVtbl->QueryInterface(&g_factory.iface, riid, ppv);
}

__declspec(dllexport) HRESULT STDMETHODCALLTYPE DllCanUnloadNow(void) {
    return S_FALSE;
}

BOOL WINAPI DllMain(HINSTANCE hInst, DWORD reason, LPVOID reserved) {
    (void)reserved;
    if (reason == DLL_PROCESS_ATTACH) {
        g_hInst = hInst;
        DisableThreadLibraryCalls(hInst);
        InitializeCriticalSection(&g_cs);
    }
    return TRUE;
}
