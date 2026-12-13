# Changelog

All notable changes to **WinStacks** will be documented in this file.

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
