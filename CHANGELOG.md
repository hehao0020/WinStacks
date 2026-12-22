# Changelog

All notable changes to **WinStacks** will be documented in this file.

## [v1.5.1] - 2026-12-23

### ✨ Improvements
- **Stepless Todo Growth Slider (`成长 0%–100%`)**: Added a smooth real-time slider (`0.2×` to `3.0×`) to control how quickly coins grow larger and vines grow taller over time (still capped safely).
- **Animation Speed Presets (`动画 慢 / 中 / 快`)**: Defaults to crisp `快 (1.65×)` driving Dock magnification damping, Mario block bump rhythm, and vine sway.
- **Custom Todo Zone Position (`最左侧 / 中间 / 最右侧`)**: Place the separated Todo section anywhere on the Dock with clean hairline dividers (removed extra box border and pill label).
- **Reorganized Settings Panel**: Cleanly grouped into **外观与排布**, **待办提醒**, and **交互与收纳** with subtle dividers and descriptions.
- **Left-Click Tray Opens Settings Directly**: Left-click the tray icon for instant Settings access; right-click opens the full menu.

### 🐛 Fixes
- **Vertical Mode Orientation & Instant Flip**: Mario Question Block/Coin and Beanstalk Vine now expand horizontally toward the screen interior in vertical Dock mode, and flip automatically in real time as you drag between left and right screen edges.
- **Fixed Quick-Launch Drag Reorder & Drop Index Under Left/Right Todo Layouts**: Unified index lookups via `dockSlotIndex(dockOrderedSlots())` so dragging/reordering never mismatches coordinates.
- **Fixed Liquid Glass Not Updating Immediately**: Cleared `panelGlassBuf` and forced backdrop recapture when switching themes or adjusting opacity/blur sliders.
- **Fixed Default `TodoStyle` Config Value**: Corrected default from legacy `"both"` to `"coin"`.

## [v1.5.0] - 2026-12-22

### ✨ Major Features
- **3-Zone Dock (`Stacks | Todos | QuickLaunch`)**: Added a dedicated, auto-sorted Todo zone separated by crisp hairline dividers on the Dock so urgent tasks never get buried among apps.
- **Playful Mario-Style Todo Reminders (Per-Item Choice)**:
  - **Question Block & Coin Pop (`撞方块蹦金币`)**: Classic bright-yellow bold-outlined `?` block matching icon width with clear air gap; icon jumps up to bump the block, block bounces independently, and a 3D flipping priority coin (`1` / `2` / `3`) pops out overhead.
  - **Beanstalk Vine (`攀天藤`)**: Slim emerald-green vine with grass tuft base, alternating pointed leaves, calyx cup, and twinkling sparkles that grows taller and slightly thicker over time.
  - **3 Height Presets (`低` / `中` / `高`) + Auto-Escalation (`自动调高`)** with strict safe caps (`1.80×` bounce height, `1.35×` coin size).
- **Zero-Idle-RAM Screenshot Tool (`Ctrl + Shift + A` / fallback `Win + Alt + A`)**:
  - Precomputed dimmed backdrop + offscreen DIBSection + dirty-rectangle `BitBlt` for smooth 60fps capture on high-DPI/multi-monitor screens.
  - Full selection **move** and **8-way edge/corner resize**, inline annotations (**Rect / Arrow / Pen / Undo `Ctrl+Z`**), **Save PNG to Desktop**, and **Copy (`CF_DIB`)** straight to clipboard for instant pasting.

### 🐛 Fixes
- **Fixed Crash on Low-Spec PCs When Launching Two Apps Quickly**: Replaced concurrent unsynchronized `ShellExecuteW` goroutines with a dedicated `LockOSThread` + STA COM (`CoInitializeEx`) serial launch queue, 400ms duplicate-click debounce, and `runtime.KeepAlive` on UTF-16 pointers.

## [v1.3.0] - 2026-12-15

### ✨ Major Features
- **3-Mode Dock Label Display (`Hover` / `Always` / `Never`)**: Default macOS-style floating frosted-glass tooltip pill on hover showing full untruncated names, compact icon-only Dock proportions, plus one-click switching in Settings and right-click menu.
- **Map Any External Folder to Dock (Zero File Moves)**: Map any directory on disk (e.g. `Downloads`, `D:\Projects`) as an independent Dock stack with a sky-blue corner indicator; refreshes on open with 0 background watchers, and unmapping never touches your files.
- **Global Spotlight Instant Search (`Alt + Space` / fallback `Win + Alt + S`)**: Cross-searches all quick-launch apps, desktop stacks, and mapped folders with Chinese Pinyin initials; `Enter` opens, `Ctrl + Enter` or right-click reveals in Explorer, and closes cleanly with 0 residual RAM.
- **Icon / List View One-Click Toggle & Single/Double-Click Open Mode**: Switch both the expanded stack popup and right-side folder drawer between grid view and compact full-filename list view (showing file size + modified time), and choose between **Single-Click Open** or **Double-Click Open (Single-Click Select)** in Settings.
- **Spacebar Quick Preview (QuickLook + Zero-Dep Built-In Preview)**: Press `Space` on any file to invoke QuickLook if installed, or instantly preview HD images (`PNG/JPG/GIF`), 60fps scrollable text/code/Markdown, or high-res Shell covers + metadata inside the right-side glass drawer.
- **Desktop-Style Multi-Select + Real File Copy (`Ctrl+C`) + Multi-File Drag-Out**:
  - Dedicated **`☑ 多选`** top-bar button for one-handed cherry-picking, rubber-band marquee box selection on empty space, `Ctrl + Click`, and `Ctrl + A`.
  - Standard Windows **`CF_HDROP` file copy (`Ctrl + C` / top Copy button)** so selected images/files paste or upload directly into GitHub, WeChat, and File Explorer without opening Explorer.
  - Native **`IShellItemArray` multi-file OLE drag-out**, drag-in file archiving (`WM_DROPFILES` onto popups), and right-click empty space → **New Folder** with instant inline rename.
- **MacBook Tactile Press & Launch Bounce Feedback**: Instant `0.91×` micro-squish on press, classic 2-hop MacBook Dock bounce, pulsing launch dot, floating `正在启动 XXX…` pill, and async non-blocking `ShellExecuteW`.
- **Reliability & Enterprise-Ready Polish**: Atomic `fsync + .tmp + .bak` config persistence with auto-recovery, multi-display topology/DPI position memory, enhanced right-click menu (`Copy Path`, `Open With…`, `Inline Rename`, `Properties`), and on-demand manual **Check for Updates** via native `winhttp.dll` (zero background network, auto corporate proxy support, single exe stays ~3.2 MB, idle RAM **~0.40 MB**).

### ⚡ Performance
- **5×–10× Faster Rendering on Office PCs**: Eliminated per-pixel `math.Hypot` in `sdRoundRect`, added fixed-point fast interior paths for `drawLiquidGlassRect`, interior skipping for `strokeRound` & `drawSoftShadow`, 1:1 non-scaling path in `drawThumb`, persistent Canvas GDI DC, Dock glass pixel caching, and 60fps Settings slider throttling.

## [v1.2.0] - 2026-12-14

### ✨ Features & Polish
- **Authentic MacBook / MyDockFinder Wave Magnification (Dock Only)**: Rewrote Dock magnification with a continuous C² cosine-bell curve computed from continuous pixel distance, liquid damping, floating-point subpixel bilinear thumbnail rendering (`drawThumbFloat`), Z-ordered rendering, and transparent pop-out headroom — icons smoothly magnify up to `1.54×`, push neighbors apart cleanly, and rise above the glass top rim with **zero jitter** and zero background drift. Expanded popups remain calm and stationary.
- **Side-by-Side Split Folder Drawer**: Clicking any folder inside an expanded stack keeps the left folder list intact and opens a matching Apple Liquid Glass side drawer right next to it (auto-flipping left or nudging to fit screen edges). Switch folders in one click without losing context, drill into nested subfolders (`‹ Back` / `Backspace`), search, sort, drag files out, and automatically release all canvas/backdrop memory on close (~0.34 MB idle RAM).
- **Drop-Anywhere Quick-Launch Insertion & Long-Press Drag Reordering**: External drag-and-drop onto the Dock now reads exact drop coordinates (`DragQueryPoint`) to insert into any position of the quick-launch area; long-pressing (~220ms) any quick-launch icon lifts it up with a glowing ring so you can drag left/right (or up/down in vertical mode) to reorder in real time.

### 🐛 Fixes
- Fixed a re-entrant `WM_ACTIVATE` race during `ShowWindow(SW_HIDE)` when switching directly between open Dock stacks, which occasionally caused the newly opened stack popup to display `0 项 / 此文件夹为空`.

## [v1.1.0] - 2026-12-14

### ✨ Features & Polish
- **Stepless Adjustable Gaussian Liquid Glass (`Blur 0%–100%` + `Opacity 0%–100%`)**: Implemented a lightweight 1/4-downsampled backdrop capture + 3-pass O(1) Gaussian box blur with 1.12x color vibrancy boost and automatic bright-background readability protection — true large-radius frosted glass with zero muddy Windows Acrylic grayness and zero idle memory bloat (~0.5 MB Task Manager RAM).
- **In-Panel Subfolder Navigation (`‹ Back`)**: Clicking any folder inside the expanded stack now opens it directly inside WinStacks instead of jumping out to Windows Explorer; supports multi-level drilling, `‹ Back` button, empty-search `Backspace` to go up, and in-folder search/sorting/drag-out.
- **Apple-Style 60fps Hover Magnification**: Smoothly magnifies hovered icons (1.20x main + 1.08x neighbor wave magnification on the Dock bar, 1.18x zoom with lift on the expanded grid) with automatic timer shutdown at rest (0% idle CPU).

## [v1.0.1] - 2026-12-13

### ⚡ Performance
- **Zero-Wait Instant Icon Cache**: Added a two-tier thumbnail cache (160-entry LRU in-memory cache + gzip-compressed local binary disk cache `thumbs.bin`, ~300 KB). Re-opening stacks like Apps/Folders or launching after reboot now renders all icons in **0ms without placeholder flicker**, while keeping idle Task Manager RAM at **~0.5 MB**.
- **Background Viewport Pre-warming**: Silently warms remaining stack icons in the background so smooth scrolling down large stacks (60+ items) stays completely instant.

## [v1.0.0] - 2026-12-13

### ✨ Features
- **Apple Liquid Glass UI**: Pure 32-bit premultiplied alpha anti-aliased rendering with large rounded corners, inner rim refraction glow, dual-diagonal specular borders, and 0%–100% stepless opacity control.
- **Selective Auto-Organizer**: Event-driven (`FindFirstChangeNotificationW`) organizer for Documents, Spreadsheets, Presentations, Images, Videos, Audio, Archives, Installers, Code, and Other/No-Extension files.
- **Optional Apps & Folders Organization**: Supports organizing shortcuts from both User Desktop and Public Desktop (`C:\Users\Public\Desktop`, with official UAC elevation when needed) and regular Desktop folders while protecting the archive folder itself.
- **Quick-Launch Dock Pinning**: Drag & drop any app/file/folder onto the bar or right-click inside a stack to pin direct-launch shortcuts with a clean divider and auto path-sync.
- **Vertical & Horizontal Layouts**: Switch seamlessly between side rail and Dock style, with smart inward popup placement and glitch-free custom window dragging.
- **60fps Popup Interactions**: Pre-rendered background caching, smooth inertia scrolling, instant type-to-filter with blinking caret & zero-dependency Chinese Pinyin initials matching, Time/Name sorting, keyboard navigation (`↑↓←→` + `Enter`), and native OLE drag-out.
- **Auto-Hide & Global Hotkey**: Collapsible 8px edge glow strip on idle and global hotkey (`Alt + \`` / `Win + Alt + D`) to summon stacks above fullscreen apps.
- **Ultra-Low Memory Architecture**: Disabled IME DLL injection (`ImmDisableIME`), isolated ephemeral thumbnail worker processes (`-thumb-worker`), lazy OLE initialization, and automatic working-set trimming (~0.5 MB idle RAM).
- **Safe & Reversible**: Undo history, dissolve stack back to desktop, release disabled categories, file-in-use detection, and 2-minute grace period for newly created items.
