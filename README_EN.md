<div align="center">

<img src="docs/images/logo.svg" width="96" height="96" alt="WinStacks Logo"/>

# WinStacks

**Ultra-lightweight (~0.5 MB idle RAM), Apple Liquid Glass desktop stacks & quick-launch Dock for Windows 10/11**

Pure Go + native Win32 API · **Zero dependencies** · Single ~2.7 MB `.exe` · **0% idle CPU** · No Electron / No WebView2

<p>
  <a href="https://github.com/hehao0020/WinStacks/releases"><img src="https://img.shields.io/github/v/release/hehao0020/WinStacks?style=flat-square&color=2563EB&label=Release" alt="Release"/></a>
  <img src="https://img.shields.io/badge/Platform-Windows%2010%20%2F%2011-0078D6?style=flat-square" alt="Platform"/>
  <img src="https://img.shields.io/badge/Go-1.22%2B%20Zero%20Deps-00ADD8?style=flat-square" alt="Go"/>
  <img src="https://img.shields.io/badge/Idle%20RAM-~0.5%20MB-10B981?style=flat-square" alt="Idle RAM"/>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square" alt="License"/></a>
</p>

[简体中文](README.md) | **English** | [📖 Detailed Guide (中文)](docs/GUIDE.md)

</div>

---

## ✨ Previews

<div align="center">
  <img src="docs/images/dock-preview.png" width="760" alt="Liquid Glass Horizontal Dock"/>
  <br/>
  <sub>Apple Liquid Glass horizontal Dock (supports Vertical Sidebar, Frameless Transparent, Dark Glass, and 0%–100% stepless opacity)</sub>
</div>

<br/>

<div align="center">
  <img src="docs/images/popup-preview.png" width="720" alt="Expanded Stack Popup with Instant Search"/>
  <br/>
  <sub>Instant 0ms popup expansion: 60fps smooth scrolling, type-to-filter (with Chinese Pinyin initials), sort by time/name, and native drag-out to any app</sub>
</div>

<br/>

<div align="center">
  <img src="docs/images/settings-preview.png" width="520" alt="Visual Settings Window"/>
  <br/>
  <sub>Visual Settings Panel: toggle Apps/Folders/10+ file categories, stepless opacity slider, auto-hide edge bar, and global hotkey</sub>
</div>

---

## 🎯 Highlights

- **Ultra-Low Footprint (`~0.5 MB` idle private working set, `0%` idle CPU)**
  - Pure Go + Win32 APIs, zero third-party packages, no Electron/WebView2.
  - Disables third-party IME DLL injection (`ImmDisableIME`) and isolates heavy Shell COM thumbnail extraction (`IShellItemImageFactory`) into ephemeral short-lived worker processes so the resident process never leaks COM/IE/Direct2D heaps.
  - Event-driven filesystem watcher (`FindFirstChangeNotificationW`) with zero polling.
- **Selective Auto-Organization (Real Folders, 100% Reversible)**
  - Categorizes **Documents, Spreadsheets, Presentations, Images, Videos, Audio, Archives, Installers, Code, and Other/No-Extension files** into real folders under `Desktop\桌面收纳\`.
  - Optional switches to include **Desktop Shortcuts/Apps** (both User Desktop & Public Desktop `C:\Users\Public\Desktop`, with `.lnk` extensions hidden cleanly) and **Desktop Folders**.
  - Safely ignores active/locked files, browser download temp files (`.crdownload`, `.part`, `.tmp`), newly created items (2-minute rename grace period), and the archive root itself.
  - Built-in **Undo Last Organize**, **Dissolve Stack back to Desktop**, and **Release Disabled Categories**.
- **Apple Liquid Glass UI & MacBook Wave Dock**
  - Custom 3-pass Gaussian Liquid Glass blur with stepless `0%–100%` Blur & Opacity sliders, large rounded corners, soft inner rim refraction glow, dual-diagonal specular borders, and bright-background readability boost.
  - **Authentic MacBook Wave Magnification (Dock Only)**: Continuous C² cosine-bell scaling (`1.54×` smooth pop-out above the glass rim), dynamic neighbor flow spacing, and floating-point subpixel rendering with zero jitter.
  - **Drop-Anywhere Quick-Launch & Long-Press Reorder**: Drag any app/file/folder to any spot in the quick-launch section to insert right there; long-press (`~220ms`) any pinned app to lift and drag left/right to reorder in real time.
  - **Vertical Sidebar / Horizontal Dock**, **Auto-Hide Edge Strip**, and **Global Hotkey (`Alt + \``)** to summon stacks above fullscreen apps.
- **Side-by-Side Split Folder Drawer & 60fps Popup Interactions**
  - Click any folder in the expanded stack to keep the left folder list visible while opening a matching Liquid Glass side drawer right next to it (auto edge-aware placement, instant folder switching, nested subfolder drilling with `‹ Back` / `Backspace`).
  - Instant type-to-filter with blinking caret & Pinyin initials matching, arrow-key + `Enter` navigation, smooth inertia scrolling, one-click Time/Name sorting, and native OLE drag-out to chat/browser windows.

---

## 📦 Installation & Build

### Download Binary
Download the standalone `WinStacks.exe` (~2.7 MB) from [Releases](https://github.com/hehao0020/WinStacks/releases) and double-click to run. No installer or admin rights required.

### Build from Source (Go 1.22+, Windows)
No CGO or C compiler required:

```powershell
git clone https://github.com/hehao0020/WinStacks.git
cd WinStacks
go test -v ./...
go build -trimpath -ldflags "-H windowsgui -s -w" -o WinStacks.exe .
```

---

## 📄 License

Distributed under the [MIT License](LICENSE).
