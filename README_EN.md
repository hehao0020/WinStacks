<div align="center">

<img src="docs/images/logo.svg" width="92" height="92" alt="WinStacks Logo"/>

# WinStacks

**macOS-style Desktop Stacks, Wave Dock & Spotlight Search for Windows 10/11 — under 0.5 MB idle RAM**

Pure Go + native Win32 API · **Zero third-party dependencies** · Single `~3.4 MB` portable `.exe` · **0% idle CPU** · 100% offline & ad-free

<p>
  <a href="https://github.com/hehao0020/WinStacks/releases/latest"><img src="https://img.shields.io/github/v/release/hehao0020/WinStacks?style=for-the-badge&color=2563EB&label=Latest" alt="Latest Release"/></a>
  <img src="https://img.shields.io/badge/Platform-Windows%2010%20%2F%2011-0078D6?style=for-the-badge" alt="Platform"/>
  <img src="https://img.shields.io/badge/Idle%20RAM-0.45%20MB-10B981?style=for-the-badge" alt="Idle RAM"/>
  <img src="https://img.shields.io/badge/Go%201.22%2B-Zero%20Deps-00ADD8?style=for-the-badge" alt="Go Zero Deps"/>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-F59E0B?style=for-the-badge" alt="MIT License"/></a>
</p>

<p>
  <b><a href="https://github.com/hehao0020/WinStacks/releases/latest/download/WinStacks.exe">⬇️ Download WinStacks.exe</a></b>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <a href="README.md">简体中文</a>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <b>English</b>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <a href="docs/GUIDE.md">📖 User Guide (中文)</a>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <a href="mailto:hehao2024@163.com">✉️ Contact</a>
</p>

</div>

---

## ✨ Previews (v1.4.0)

<div align="center">
  <img src="docs/images/dock-preview.png" width="840" alt="Apple Liquid Glass Wave Dock"/>
  <br/>
  <sub><b>Apple Liquid Glass Wave Dock</b>: C² cosine-bell magnification (1.54× pop-out), hover glass tooltip pills, mapped folder dots, and drop-anywhere quick launch</sub>
</div>

<br/>

<div align="center">
  <img src="docs/images/popup-preview.png" width="880" alt="Dual-Pane Folder Drawer & Multi-Select Copy"/>
  <br/>
  <sub><b>Side-by-Side Split Folder Drawer & Multi-Select</b>: Instant folder preview drawer, Grid/List toggle, rubber-band & one-handed multi-select, and real <code>CF_HDROP</code> Ctrl+C file copy</sub>
</div>

<br/>

<table>
  <tr>
    <td align="center" width="54%">
      <img src="docs/images/search-preview.png" width="100%" alt="Global Spotlight Search"/>
      <br/>
      <sub><b><code>Alt + Space</code> Global Search</b>: Instant Pinyin & keyword search across all stacks, mapped directories, and pinned apps</sub>
    </td>
    <td align="center" width="46%">
      <img src="docs/images/settings-preview.png" width="90%" alt="Visual Settings Panel"/>
      <br/>
      <sub><b>Visual Settings Panel</b>: Stepless blur & opacity sliders, 3-mode labels, single/double-click open mode, and auto-hide edge bar</sub>
    </td>
  </tr>
</table>

---

## 🎯 Highlights

- **Ultra-Low Footprint (`~0.45 MB` idle private working set, `0%` idle CPU)**
  - Pure Go + native Win32 APIs, zero third-party packages, no Electron or WebView2.
  - Blocks third-party IME DLL injection (`ImmDisableIME`) and isolates heavy Shell COM thumbnail extraction (`IShellItemImageFactory`) inside short-lived worker processes (`-thumb-worker`), keeping the resident process at ~26 core system DLLs.
  - Event-driven filesystem watcher (`FindFirstChangeNotificationW`) with zero polling.
- **Apple Liquid Glass UI, MacBook Wave Dock & Flicker-Free Drag**
  - Custom 3-pass Gaussian Liquid Glass renderer with stepless `0%–100%` Blur & Opacity sliders, fixed-point fast rendering (silky smooth on older office PCs), and **3-mode labels** (hover glass tooltip pill / always / hidden).
  - **Authentic MacBook Wave Magnification & Launch Bounce**: Smooth C² cosine-bell scaling (`1.54×`), tactile press micro-squish, 2-hop launch bounce + `Launching…` pill, async non-blocking `ShellExecuteW`, and atomic DWM layered dragging (`UpdateLayeredWindow`) with zero flicker.
  - **0ms Instant Auto-Hide & Live Wallpaper Safe**: Cached expanded backdrop + generous keep-alive hover zone spanning the Dock and screen edge with a calm **3-second** hide delay; binds natively to the active desktop icon host (`SHELLDLL_DefView`) so it stays visible above Wallpaper Engine.
  - **Built-in Windows 10 / 11 Transparent Taskbar Companion (Zero Extra Downloads)**: Switch anytime in Settings, Dock menu, or Tray between **Default / Full Clear / Frosted Blur / Immersive Auto-Hide**. Supports both Windows 10 and Windows 11 (22H2–25H2) via an embedded 17 KB pure-C XAML TAP spawned through a 40ms worker (`-tap-attach`), keeping the resident process XAML-free (`< 0.5 MB` RAM) and cleanly restoring the native taskbar on switch-off or exit.
  - **Safe First-Run Onboarding**: Never silently moves desktop files on first launch — opens the visual Settings window first so new users pick categories before clicking **Start Organizing**.
- **Side-by-Side Folder Drawer, Multi-Select, Space Preview & Extension-Safe Inline Rename**
  - Click any folder to expand it in a matched Liquid Glass side drawer while keeping the left list intact; toggle **Grid / List View** in one click; choose **Single-click** or **Double-click** open mode in Settings.
  - **Desktop-Style Multi-Select & `Ctrl+C` File Copy**: Rubber-band marquee selection, one-handed **`☑ Select`** mode, `Ctrl+Click`, `Ctrl+A`, native `CF_HDROP` file copy (paste/upload directly into GitHub or chat apps), multi-file `IShellItemArray` drag-out, and drag-in archiving.
  - **Explorer-Grade Inline Rename (`F2`)**: Automatically preserves locked file extensions (e.g., `.lnk`, `.docx`), supports click-to-position caret, `←/→/Home/End`, `Delete`, `Ctrl+A/C/X/V`, and horizontal scrolling.
  - **Spacebar Quick Preview**, **Map Any External Folder** (without moving files), **Global Spotlight Search (`Alt + Space`)**, atomic `.tmp + .bak` config persistence, multi-display position memory, and global crash recovery (`crash.log`).

---

## 📦 Quick Start

### Option 1: One-Line PowerShell Install
```powershell
$d="$env:LOCALAPPDATA\WinStacks"; mkdir $d -Force|Out-Null; irm "https://github.com/hehao0020/WinStacks/releases/latest/download/WinStacks.exe" -OutFile "$d\WinStacks.exe"; Start-Process "$d\WinStacks.exe"
```

### Option 2: Download Portable Binary
Download `WinStacks.exe` (`~3.2 MB`) from [Releases](https://github.com/hehao0020/WinStacks/releases/latest) and double-click to run. No installer or administrator privileges required.

### Option 3: Build from Source (Go 1.22+, Windows, No CGO)
```powershell
git clone https://github.com/hehao0020/WinStacks.git
cd WinStacks
go test -v ./...
go build -trimpath -ldflags "-H windowsgui -s -w" -o WinStacks.exe .
```

---

## ✉️ Contact & License

- **Email**: [hehao2024@163.com](mailto:hehao2024@163.com)
- **Issues & Feature Requests**: [GitHub Issues](https://github.com/hehao0020/WinStacks/issues)
- **License**: Distributed under the [MIT License](LICENSE).
