<div align="center">

<img src="docs/images/logo.svg" width="92" height="92" alt="WinStacks Logo"/>

# WinStacks · 桌面叠放

**把 macOS 的「叠放 + 波浪 Dock + 聚焦搜索」搬进 Windows，后台常驻不到 0.5 MB**

纯 Go + 原生 Win32 API 从零手写 · **零第三方依赖** · 单文件绿色版 `~3.4 MB` · **待机 0% CPU** · 零广告、零静默联网

<p>
  <a href="https://github.com/hehao0020/WinStacks/releases/latest"><img src="https://img.shields.io/github/v/release/hehao0020/WinStacks?style=for-the-badge&color=2563EB&label=最新版本" alt="Latest Release"/></a>
  <img src="https://img.shields.io/badge/系统-Windows%2010%20%2F%2011-0078D6?style=for-the-badge" alt="Platform"/>
  <img src="https://img.shields.io/badge/常驻内存-0.45%20MB-10B981?style=for-the-badge" alt="Idle RAM"/>
  <img src="https://img.shields.io/badge/Go%201.22%2B-Zero%20Deps-00ADD8?style=for-the-badge" alt="Go Zero Deps"/>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-F59E0B?style=for-the-badge" alt="MIT License"/></a>
</p>

<p>
  <b><a href="https://github.com/hehao0020/WinStacks/releases/latest/download/WinStacks.exe">⬇️ 立即下载最新版 WinStacks.exe</a></b>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <b>简体中文</b>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <a href="README_EN.md">English</a>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <a href="docs/GUIDE.md">📖 保姆级使用教程</a>
  &nbsp;&nbsp;·&nbsp;&nbsp;
  <a href="mailto:hehao2024@163.com">✉️ 联系作者</a>
</p>

</div>

---

## ✨ 实机界面预览（v1.4.0 最新版）

<div align="center">
  <img src="docs/images/dock-preview.png" width="840" alt="WinStacks MacBook 波浪放大 Liquid Glass Dock"/>
  <br/>
  <sub><b>苹果 Liquid Glass 液态毛玻璃 Dock</b>：C² 连续余弦波浪放大（1.54× 跃出顶边）· 悬停名称气泡 · 外部目录映射蓝点 · 快捷启动区长按自由调序</sub>
</div>

<br/>

<div align="center">
  <img src="docs/images/popup-preview.png" width="880" alt="WinStacks 左右双栏分屏展开与多选复制"/>
  <br/>
  <sub><b>左右双栏分屏展开 & 框选多选复制</b>：左侧点文件夹右侧秒展内容 · 一键切换 ☰ 列表/⊞ 图标 · ☑ 单手多选 / 框选 · Ctrl+C 直接粘贴上传到微信/GitHub</sub>
</div>

<br/>

<table>
  <tr>
    <td align="center" width="54%">
      <img src="docs/images/search-preview.png" width="100%" alt="Alt + Space 全局秒搜弹窗"/>
      <br/>
      <sub><b><code>Alt + Space</code> 全局秒搜</b>：跨全部叠放、映射目录与快捷软件，免切输入法拼音首字母直达</sub>
    </td>
    <td align="center" width="46%">
      <img src="docs/images/settings-preview.png" width="90%" alt="全可视化液态毛玻璃收纳设置"/>
      <br/>
      <sub><b>全可视化收纳设置</b>：模糊/浓度双滑块 · 名称三态 · 单/双击打开 · 自动贴边收起</sub>
    </td>
  </tr>
</table>

---

## ⚡ 极轻体验：和传统桌面整理软件的对比

市面上的桌面整理工具大多基于 Electron 或重型桌面框架，动辄吃掉 **150~400 MB 内存**，还常伴随弹窗广告、云端登录与卡顿。**WinStacks** 从底层 Win32 API 出发，把 **「极致轻盈、果味美学、丝滑交互、100% 安全可逆」** 做到极致：

| 对比维度 | 传统桌面整理软件 | **WinStacks（桌面叠放）** |
| :--- | :--- | :--- |
| **后台常驻内存** | `150 MB ~ 400 MB+` | **`~0.45 MB`**（任务管理器专用工作集实测） |
| **空闲 CPU 占用** | 持续轮询 / 多进程驻留 | **`0% CPU`**（底层文件系统事件按需唤醒） |
| **程序体积与安装** | `80 MB ~ 300 MB` 安装包 | **单个绿色 `.exe`（`~3.4 MB`），双击即用免安装** |
| **纯净度与隐私** | 常见推广弹窗、强制登录、后台上报 | **100% 本地离线纯净，无广告、无账号、待机零联网** |
| **文件安全与可逆** | 虚拟桌面/私有数据库，卸载易乱 | **真实分类文件夹 + 撤销上次整理 + 一键解散还原** |
| **低配办公电脑流畅度** | 模糊特效吃满核显，拖动卡顿闪烁 | **定点加速渲染 + DWM 原子拖动零闪烁，老电脑也丝滑** |

---

## 🎯 核心特性一览

### 1. 🧊 苹果 Liquid Glass 液态毛玻璃 & 正宗 MacBook 波浪 Dock
- **双滑块无级调教**：自研 3-Pass 真高斯柔焦模糊 + 色彩鲜活增益 + 清透边缘高光，支持 **`模糊 0%~100%`** 与 **`浓度 0%~100%`** 实时调节；提供 **液态毛玻璃 / 纯透明无框 / 深色磨砂** 三种风格，**横排 Dock / 竖排侧边栏** 自由切换。
- **零抖动波浪放大 + 启动弹跳反馈**：鼠标滑过触发 C² 连续余弦波浪放大（`1.54×` 跃出顶边）；点击软件立刻给出按压微缩、**MacBook 双跳弹跳**、发光指示点与 `正在启动…` 气泡，同时异步拉起进程绝不卡顿界面。
- **三态名称显示**：自由切换 **悬停气泡（MacBook 风格）/ 始终显示 / 极简纯图标**。
- **快捷启动区任意插位 & 长按调序**：拖入常用软件到快捷栏任意位置精准落位，长按 `0.22s` 浮起后左右/上下丝滑拖动重排。

### 2. 📂 左右双栏分屏 · 框选多选 · 空格快看 · 智能重命名
- **双栏联动浏览**：点选文件夹时左侧目录保持不动并高亮，右侧紧挨弹出同款液态毛玻璃分栏，支持多级子目录钻入与一键返回；顶栏一键切换 **`☰ 列表` / `⊞ 图标`** 视图。
- **自定义打开方式**：支持在设置中自由选择 **「单击直接打开」** 或 **「双击打开（单击选中）」**，完全贴合你的日常操作习惯。
- **桌面级多选 & 真文件复制**：空白处拉框多选、顶栏 **`☑ 多选`** 单手挑着选、`Ctrl+A` 全选；选中后 **`Ctrl+C`** 写入系统原生文件剪贴板（`CF_HDROP`），**直接去微信、钉钉、飞书、GitHub 网页 `Ctrl+V` 粘贴上传**，也支持多文件一键拖出与拖入归档。
- **空格键快速预览（`Space`）**：本机装了 QuickLook 自动联动，未装则直接在右侧分栏零依赖秒看高清原图、60fps 滚动阅读文本/代码/Markdown 或文件封面详情。
- **原生级内联重命名（`F2` / 右键）**：自动分离并**保护文件扩展名**（例如改 `微信.lnk` 只改 `微信`，右侧锁住 `.lnk` 绝不误删），支持鼠标点击任意字符定位光标、`←/→/Home/End`、`Delete` 与 `Ctrl+A/C/X/V`。

### 3. 🔍 全局秒搜 · 硬盘目录映射 · 0ms 贴边自动收起
- **全局秒搜（`Alt + Space`）**：类 macOS Spotlight 悬浮搜框，一键跨所有叠放、外部映射文件夹与快捷启动软件按**中文拼音首字母**直达，`Enter` 打开、`Ctrl+Enter` 定位所在文件夹。
- **映射任意硬盘目录（不搬原文件）**：把「下载」、`D:\工作项目` 等常用目录直接挂到 Dock 作为独立叠放（左下角天蓝圆点标识），原文件路径纹丝不动，点开即时刷新。
- **丝滑自动贴边收起**：平时缩成屏幕边缘一条极细发光胶囊（零遮挡壁纸），鼠标滑到边缘 **0ms 瞬时浮出**；展开后拥有覆盖 Dock 及周边贴边空隙的**宽裕防误隐热区**，移开超过 **3 秒**才从容收起。
- **全屏呼出（`Alt + \``）**：写文档、看网页时按一下立刻把叠放栏浮到最前，拿完文件自动退回桌面底层。
- **内置 Windows 10 / 11 真透明任务栏配套（自定义开关，单文件零外链）**：在「收纳设置 → 任务栏」或托盘/Dock 右键菜单中一键切换 **`系统默认` / `全透明` / `磨砂` / `沉浸隐藏`**。Win10 走原生透明接口，Win11（22H2 / 23H2 / 24H2 / 25H2）通过内置仅 `17 KB` 原生 XAML 模块彻底去除底板与顶部边线，实现 100% 真全透明或无边框轻磨砂；主进程不加载 XAML 库、待机内存依然低于 `0.5 MB`，切回默认或退出程序时无损还原原生任务栏。

### 4. 🛡️ 100% 安全可逆 · 低配机稳定加固
- **智能整理不误伤**：自由勾选 10+ 文件类型，可选开启 **应用与快捷方式（含公用桌面）** 与 **桌面文件夹**；自动跳过 Office 占用中文件、下载临时文件（`.crdownload` / `.part` / `.tmp`），新创建文件默认保留 2 分钟改名保护期。
- **新用户零惊吓 & 兼容动态壁纸**：首次启动**绝不擅自搬动桌面文件**，先弹出设置页让你勾选分类再点「开始整理」；默认采用直观的底部横排 Dock，并原生兼容 Wallpaper Engine 等动态壁纸防遮挡。
- **随时后悔**：所有文件真实存放在 `桌面\桌面收纳\`，支持 **撤销上次整理**、**右键解散单个叠放**、**放回未启用项**；配置文件采用原子落盘 + `.bak` 自动容灾备份，并按多显示器拓扑/DPI 独立记忆 Dock 位置。
- **全版本兼容 & 零静默闪退**：自动适配不同版本 Windows 10/11 API，内置异常自愈保护与 `%APPDATA%\WinStacks\crash.log` 诊断日志；仅在主动点击「检查更新」时通过系统 `winhttp.dll` 轻查新版。

---

## 📦 快速开始

### 方式一：PowerShell / AI 助手一行命令极速安装（推荐）
将以下命令粘贴到 Windows PowerShell（或直接发给 **WorkBuddy / 豆包** 等 AI 助手执行），3 秒自动下载并启动最新版：

```powershell
$d="$env:LOCALAPPDATA\WinStacks"; mkdir $d -Force|Out-Null; irm "https://github.com/hehao0020/WinStacks/releases/latest/download/WinStacks.exe" -OutFile "$d\WinStacks.exe"; Start-Process "$d\WinStacks.exe"
```

### 方式二：手动下载单文件绿色版
1. 点击顶部或右侧 **[Releases](https://github.com/hehao0020/WinStacks/releases/latest)** 下载最新版 `WinStacks.exe`；
2. 放到任意固定位置（如 `D:\Tools\WinStacks.exe`），**双击即可运行**（免安装、无需管理员权限）；
- **首次运行零突袭**：首次运行会先打开「收纳设置」让你确认勾选要收纳的分类，点击 **「开始整理」** 才会开始整理桌面（默认不动你的快捷方式和文件夹），并开启当前用户开机自启（托盘可随时关闭）。

### 方式三：从源码编译（Go 1.22+）
零第三方依赖、无需 CGO / GCC，3 秒出包：

```powershell
git clone https://github.com/hehao0020/WinStacks.git
cd WinStacks

# 运行单元测试
go test -v ./...

# 编译无黑框绿色单文件（约 3.2 MB）
go build -trimpath -ldflags "-H windowsgui -s -w" -o WinStacks.exe .
```

---

## ⌨️ 高频快捷键与操作速查

> 更多进阶技巧、自定义 JSON 分类与彻底卸载指南，详见 **[📖 保姆级完整使用教程 (docs/GUIDE.md)](docs/GUIDE.md)**。

| 场景 | 快捷操作 |
| :--- | :--- |
| **全局跨目录秒搜** | **`Alt + Space`**（冲突自动回退 `Win + Alt + S`），直接敲拼音首字母如 `wx`、`xm` |
| **全屏工作时呼出 Dock** | **`Alt + \``**（Tab 键上方，冲突自动回退 `Win + Alt + D`），再按或 `Esc` 退回底层 |
| **空格快速预览文件** | 展开面板选中/悬停文件后按 **`Space`**（优先联动 QuickLook，否则内置毛玻璃秒看） |
| **保护后缀重命名** | 选中文件按 **`F2`** 或右键「重命名」（自动锁尾缀，支持鼠标点选光标与方向键） |
| **多选 & 复制上传** | 空白处拉框 / 点顶栏 **`☑ 多选`** / **`Ctrl+A`** → **`Ctrl+C`** 直接去微信/GitHub 粘贴 |
| **固定/调序常用软件** | 拖入快捷区任意位置即插入；**长按 0.22 秒**浮起后左右拖动自由调序 |
| **移动 Dock / 调外观** | 按住 Dock 任意处丝滑拖动（零闪烁）；右键 Dock 或托盘 → **「收纳设置…」** |

---

## 🧠 架构揭秘：为什么后台常驻能压到 `0.45 MB`？

1. **纯 Go + 原生 Win32，零浏览器内核**：所有圆角、高斯毛玻璃、文字微阴影均直接操作内存 32-bit 预乘 Alpha DIB，彻底告别 Electron / WebView2 / Qt 的百兆开销。
2. **阻断输入法寄生注入**：创窗前调用 `ImmDisableIME(0xFFFFFFFF)`，拦截第三方中文输入法注入 `30 MB+` 模块；内建仅 50 字节 GBK 边界表实现零依赖拼音首字母检索。
3. **短命 Worker 进程隔离 COM 缩略图**：Windows `IShellItemImageFactory` 会在宿主进程永久滞留 `~40 MB` Shell/COM 堆内存。WinStacks 将提取任务剥离到短命 `-thumb-worker` 子进程，管道回传并落盘极速缓存（`thumbs.bin`）后子进程秒退，操作系统 100% 回收全部内存，主进程永远仅加载 `~26` 个最精简系统 DLL！
4. **帧级像素缓存 + 闲时工作集修剪**：玻璃底座像素缓存复用与定点双线性加速渲染，关窗即释放大画布并调用 `SetProcessWorkingSetSize(-1, -1)` 归还空闲物理页。

---

## ❓ 常见问题 FAQ

<details>
<summary><b>1. 以后不想用了，文件会丢吗？怎么一键全部放回桌面？</b></summary>

完全不会丢！所有文件都在 `桌面\桌面收纳\` 的真实子目录中。
- 打开「收纳设置…」取消勾选所有分类，点 **「放回未启用项」**（或右键每个叠放选 **「解散此叠放」**），所有文件瞬间还原回桌面；
- 在右下角托盘取消勾选 **「开机自动启动」** 并点 **「退出」**，删除 `WinStacks.exe` 即可彻底清理，零注册表/系统垃圾残留。
</details>

<details>
<summary><b>2. 为什么收纳「应用与快捷方式」时偶尔会弹出 UAC 授权提示？</b></summary>

Windows 桌面图标分为当前用户桌面与公用桌面（`C:\Users\Public\Desktop`），部分安装程序创建的公用桌面图标需要管理员权限移动。只有当你主动点击「应用并整理」或「立即整理桌面」且遇到受保护图标时才会弹一次系统官方 UAC；平时后台自动整理绝不打扰。
</details>

<details>
<summary><b>3. 如何添加自定义分类或新文件后缀？</b></summary>

打开「收纳设置…」点左下角 **「高级规则(JSON)」** 编辑 `%APPDATA%\WinStacks\config.json`，在 `categories` 中增改扩展名（如 `.fig`、`.psd`、`.blend`），保存后在托盘点 **「重新加载规则」** 立即生效。
</details>

<details>
<summary><b>4. 遇到问题或有好点子怎么反馈？</b></summary>

欢迎直接提交 [GitHub Issue](https://github.com/hehao0020/WinStacks/issues) 或发送邮件至 **hehao2024@163.com**。若遇到异常情况，可顺手附上 `%APPDATA%\WinStacks\crash.log`（如有），能帮助我第一时间定位修复。
</details>

---

## ✉️ 联系作者与开源协议

- **反馈建议 / 问题汇报 / 交流合作**：[hehao2024@163.com](mailto:hehao2024@163.com)
- **问题追踪与功能投票**：[GitHub Issues](https://github.com/hehao0020/WinStacks/issues)
- **开源协议**：本项目基于 **[MIT License](LICENSE)** 开源，欢迎自由使用、分享、二次开发与提交 PR。

如果 **WinStacks** 让你的 Windows 桌面变得清爽顺手，欢迎顺手点一颗 **Star ⭐** 支持一下！
