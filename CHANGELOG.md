# Changelog

All notable changes to **WinStacks** will be documented in this file.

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
