<div align="center">

<img src="docs/images/logo.svg" width="96" height="96" alt="WinStacks Logo"/>

# WinStacks · 桌面叠放

**极轻、无广告、苹果 Liquid Glass 液态玻璃质感的 Windows 桌面自动叠放与快捷启动 Dock**

纯 Go + 原生 Win32 API 编写 · **零第三方依赖** · 单文件 ~2.7 MB · **后台常驻内存 < 1 MB** · 待机 0% CPU

<p>
  <a href="https://github.com/hehao0020/WinStacks/releases"><img src="https://img.shields.io/github/v/release/hehao0020/WinStacks?style=flat-square&color=2563EB&label=Release" alt="Release"/></a>
  <img src="https://img.shields.io/badge/Platform-Windows%2010%20%2F%2011-0078D6?style=flat-square" alt="Platform"/>
  <img src="https://img.shields.io/badge/Go-1.22%2B%20Zero%20Deps-00ADD8?style=flat-square" alt="Go"/>
  <img src="https://img.shields.io/badge/Idle%20RAM-~0.5%20MB-10B981?style=flat-square" alt="Idle RAM"/>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square" alt="License"/></a>
</p>

**简体中文** | [English](README_EN.md) | [📖 保姆级完整使用教程](docs/GUIDE.md)

</div>

---

## ✨ 效果预览

<div align="center">
  <img src="docs/images/dock-preview.png" width="760" alt="Liquid Glass 横排 Dock 预览"/>
  <br/>
  <sub>苹果 Liquid Glass 清透大圆角横排 Dock（同时支持竖排侧边栏、纯透明无框、深色玻璃及 0%~100% 无级浓度调节）</sub>
</div>

<br/>

<div align="center">
  <img src="docs/images/popup-preview.png" width="720" alt="展开面板与拼音首字母秒搜预览"/>
  <br/>
  <sub>点击任意叠放 0ms 瞬开：60fps 平滑惯性滚动、直接打字筛选（支持中文拼音首字母）、一键按时间/名称排序、拖拽文件到微信/浏览器</sub>
</div>

<br/>

<div align="center">
  <img src="docs/images/settings-preview.png" width="520" alt="收纳设置窗口预览"/>
  <br/>
  <sub>全可视化「收纳设置」：自由开关应用/文件夹/10+ 文件类型、无级透明度滑块、自动贴边收起与全局快捷键呼出</sub>
</div>

---

## 🚀 为什么选择 WinStacks？

市面上的桌面整理工具要么基于 Electron / 浏览器内核动辄占用 **150~400 MB 内存**，要么捆绑弹窗与推广。**WinStacks** 从零使用原生 Go 与 Win32 API 打造，把“轻量、克制、好看、安全可逆”做到极致：

| 对比维度 | 传统商业/Electron 桌面整理软件 | **WinStacks（桌面叠放）** |
| :--- | :--- | :--- |
| **后台常驻内存** | 150 MB ~ 400 MB+ | **~0.5 MB ~ 2 MB**（任务管理器实测） |
| **空闲 CPU 占用** | 持续轮询 / 后台常驻多进程 | **0% CPU**（系统底层文件事件唤醒） |
| **安装体积** | 80 MB ~ 300 MB | **单个绿色 `.exe`（~2.7 MB），免安装** |
| **广告 / 联网 / 弹窗** | 常见推广弹窗与静默更新 | **100% 离线纯净，零联网、零广告** |
| **文件安全性** | 虚拟映射或私有数据库，退出易乱 | **真实分类文件夹 + 历史撤销 + 一键解散还原** |
| **视觉风格** | 灰黑方框或沉重毛玻璃 | **苹果 Liquid Glass 大圆角清透立体玻璃，0~100% 无级调透** |

---

## 🎯 核心功能一览

- **🗂️ 灵活自主的自动收纳**：
  - 支持自由勾选：**文档 / 表格 / 演示 / 图片 / 视频 / 音频 / 压缩包 / 安装包 / 代码 / 其他与无后缀文件**；
  - 可选开启 **应用与快捷方式**（同时收纳当前用户桌面 + 公用桌面 `Public\Desktop` 的全部 `.lnk` / `.url` 软件图标，并自动隐藏 `.lnk` 后缀）；
  - 可选开启 **桌面文件夹**（严格保护收纳目录本身绝不套娃，刚新建的文件/文件夹自动保留 2 分钟改名保护期）；
  - 自动跳过正在被 Office 编辑、正在下载的 `.crdownload` / `.part` / `.tmp` 临时文件以及隐藏/系统文件。
- **🧊 苹果 Liquid Glass 可调毛玻璃美学**：
  - 彻底告别发灰发脏的系统模糊，自研 3-Pass 真高斯柔焦模糊 + 鲜活色彩增益 + 大圆角清透立体折射高光，支持 **`模糊 0% ~ 100%`** 与 **`浓度 0% ~ 100%`** 双滑块无级调节，亮白背景自动护眼提对比，字迹清晰锐利；
  - 支持 **液态毛玻璃 / 纯透明无框 / 深色磨砂** 三种外观，**竖排（侧边栏） / 横排（Dock 样式）** 自由切换。
- **📂 双栏分屏展开子文件夹（免跳系统窗口）**：
  - 在展开面板（如「文件夹」）点选任意文件夹，**左侧列表保持不动并高亮**，紧挨着右侧自动弹出同款液态毛玻璃分栏直接展示里面的所有文件与子文件夹（靠近屏幕边缘自动贴左或智能微调）；点左侧其他文件夹一秒切内容，右侧支持多层子目录钻入（`‹ 返回` / `Backspace`）、独立搜索、排序与直接拖出文件。
- **✨ 正宗 MacBook 连续余弦波浪放大（零抖动）**：
  - 鼠标滑过桌面 Dock 栏时按连续像素距离触发 C² 余弦波浪联动放大（主图标丝滑放大至 `1.54×` 轻盈跃出玻璃顶边、相邻图标自然流式推开、亚像素浮点零抖动渲染），展开面板与右侧分栏内保持稳重静止；动画停稳自动销毁定时器，空闲绝对 0% CPU。
- **📌 常用软件任意位置拖入 + 长按拖动自由调序（Dock 快捷区）**：
  - 把常用软件（微信、Chrome、VS Code 等）**拖到快捷区任意位置松手即可精准插入该处**，也可在展开面板中右键固定；**长按快捷应用图标约 0.22 秒浮起后，左右/上下拖动即可实时丝滑调序**，单击依然零延迟直达启动。
- **⚡ 60fps 丝滑展开交互**：
  - **直接打字秒搜（支持中文拼音首字母）**：点开叠放直接敲键盘（如 `wx` 找微信、`txhy` 找腾讯会议、`yg` 找鱼骨图），免切输入法，支持 `↑↓←→` 方向键与 `Enter` 回车直接打开；
  - **平滑惯性滚动**、**按时间 / 按名称一键排序**、**直接从面板拖拽文件到微信/邮件/浏览器上传框**。
- **🎛️ 隐身贴边 & 全局呼出**：
  - **自动贴边收起**：平时缩成屏幕边缘一条 `8px` 极细微光胶囊（0 遮挡壁纸），鼠标滑过瞬间浮出；
  - **全局快捷键呼出（默认 `Alt + \``）**：全屏写文档、刷网页时不用切回桌面，按一下叠放栏立刻浮到最前，拿完文件自动退回桌面底层。
- **🛡️ 随时后悔、绝对安全**：
  - 所有文件都老老实实保存在 `桌面\桌面收纳\<分类>\` 真实目录里，退出软件文件也不会丢；
  - 支持托盘 **「撤销上次整理」**、右键任意叠放 **「解散此叠放（全部放回桌面）」**、以及设置窗 **「放回未启用项」**。

---

## 📦 快速开始

### 方式一：AI 助手 / PowerShell 一行极速安装（推荐）
直接把下面这句话发给 **WorkBuddy / 豆包** 等 AI 助手，或直接粘贴命令到 Windows PowerShell 即可 3 秒自动下载并启动：

```powershell
$d="$env:LOCALAPPDATA\WinStacks"; mkdir $d -Force|Out-Null; irm "https://github.com/hehao0020/WinStacks/releases/latest/download/WinStacks.exe" -OutFile "$d\WinStacks.exe"; Start-Process "$d\WinStacks.exe"
```

### 方式二：直接下载绿色单文件
1. 前往本仓库右侧的 **[Releases](https://github.com/hehao0020/WinStacks/releases)** 页面，下载最新版 `WinStacks.exe`；
2. 放到任意固定目录（例如 `D:\Tools\WinStacks.exe`），**双击即可运行**（无需安装、无需管理员权限）；
3. 首次启动会自动：
   - 在右下角系统托盘生成蓝色叠放小图标；
   - 按默认规则收纳桌面上散落的办公文档/表格/PPT/图片/压缩包（默认不动你的快捷方式和原有文件夹）；
   - 开启当前用户的开机自动启动（可随时在托盘菜单取消勾选）。

### 方式二：从源码编译（需要 Go 1.22+）
本程序**零第三方依赖**、**无需 CGO / GCC**，在 Windows 下 3 秒即可编译出单文件：

```powershell
git clone https://github.com/hehao0020/WinStacks.git
cd WinStacks

# 运行单元测试
go test -v ./...

# 编译无黑框绿色单文件（约 2.7 MB）
go build -trimpath -ldflags "-H windowsgui -s -w" -o WinStacks.exe .
```

---

## 📖 基础使用速览

> 更详尽的图文步骤、自定义新分类、公用桌面授权与彻底卸载方法，请参阅 **[📖 完整使用教程 (docs/GUIDE.md)](docs/GUIDE.md)**。

| 想要做的事 | 操作方法 |
| :--- | :--- |
| **打开收纳设置** | 在桌面叠放栏或右下角托盘图标点 **右键 →「收纳设置…」** |
| **收纳应用 / 文件夹** | 打开「收纳设置…」，打开顶部 **「应用与快捷方式」** 或 **「桌面文件夹」** 拨动开关，点 **「应用并整理」** |
| **切换横排 / 竖排** | 右键叠放栏选 **「排布：横排 / 竖排」**，或在「收纳设置…」里切换；按住叠放栏可拖动到屏幕任意位置 |
| **无级调节毛玻璃透明度** | 打开「收纳设置…」→ 拖动 **「浓度 (0%~100%)」** 滑块，桌面实时预览 |
| **固定常用软件一键启动** | 把软件图标直接**拖到叠放栏上松手**，或点开「应用」叠放后**右键软件 →「固定到叠放栏」** |
| **在几十个文件里秒找目标** | 点开叠放后**直接敲键盘**（支持英文、数字和中文拼音首字母，如 `wx`、`qq`），按 `Enter` 打开，`Esc` 清除 |
| **全屏工作时随时呼出** | 按 **`Alt + \``**（Tab 键上方，如冲突会自动回退为 `Win + Alt + D`），再按一次或按 `Esc` 退回底层 |
| **把某个文件/整个叠放放回桌面** | 单个文件：展开后右键 → **「放回桌面（保持不收纳）」**；整个分类：右键叠放栏对应卡片 → **「解散此叠放」** |

---

## 🧠 架构黑科技：为什么能做到后台内存 `< 1 MB`？

1. **纯 Go + 零第三方库 + 零浏览器内核**：所有 Win32 窗口、32 位预乘 Alpha 抗锯齿圆角、苹果 Liquid Glass 光影与文字微阴影均直接操作内存 DIB，无需 Electron / WebView2 / Qt / WPF。
2. **彻底阻断输入法寄生注入**：启动创窗前调用 `ImmDisableIME(0xFFFFFFFF)`，杜绝第三方中文输入法（如搜狗等）向本进程注入 `30 MB+` 模块；同时使用仅 50 字节的 Windows GBK 边界表实现零依赖中文拼音首字母秒搜。
3. **短命异步缩略图 Worker 进程隔离**：Windows `IShellItemImageFactory` COM 引擎会往调用进程永久加载 `windows.storage` / `ieframe` / `d2d1` 等约 `40 MB` 堆内存。WinStacks 将缩略图提取完全剥离到极短命的子进程（`-thumb-worker`），通过内存管道异步分批传回像素后子进程秒退，操作系统 100% 物理回收全部 COM 内存，主进程永远只加载约 `27` 个最精简系统模块！
4. **背景预渲染缓存 + 自动工作集修剪**：玻璃底图预渲染缓存复用（60fps 滚动/悬停单帧 `< 1 ms`），关闭展开面板或设置窗后立即释放大图缓存并触发 `SetProcessWorkingSetSize(-1, -1)` 归还空闲物理页。

---

## ❓ 常见问题 FAQ

<details>
<summary><b>1. 如果以后不想用了，我的文件会丢吗？怎么彻底还原？</b></summary>

完全不会丢！所有文件都在你桌面的 `桌面收纳` 文件夹下按真实子目录存着。
- 想一键全放回桌面：在「收纳设置…」里取消勾选所有分类，点 **「放回未启用项」**（或右键每个叠放选 **「解散此叠放」**）；
- 然后在右下角托盘取消勾选 **「开机自动启动」** 并点 **「退出」**，删除 `WinStacks.exe` 即可彻底清理干净，无任何系统残留。
</details>

<details>
<summary><b>2. 为什么开启「应用与快捷方式」时偶尔会弹出 Windows UAC 授权提示？</b></summary>

Windows 桌面上的软件图标分为「当前用户桌面」和「公用桌面（`C:\Users\Public\Desktop`）」。公用桌面部分由安装程序创建的图标受系统管理员权限保护。当你主动点击「应用并整理」或「立即整理桌面」且遇到受保护的公用桌面图标时，WinStacks 会通过 Windows 官方 UAC 提权一次性搬运它们；平时后台自动监控绝不会突然弹 UAC 打扰你。
</details>

<details>
<summary><b>3. 如何添加自定义文件后缀或新增自己的分类？</b></summary>

右键托盘或打开「收纳设置…」→ 点左下角 **「高级规则(JSON)」**，记事本会打开 `%APPDATA%\WinStacks\config.json`。按格式在 `categories` 中新增分类或添加后缀（例如 `.fig`、`.sketch`、`.blend`），保存后在托盘点 **「重新加载规则」** 立即生效。详情见 [docs/GUIDE.md](docs/GUIDE.md)。
</details>

<details>
<summary><b>4. 如何从任务栏/桌面快捷找回隐藏的叠放栏？</b></summary>

点击屏幕右下角系统托盘里的蓝色叠放图标，勾选 **「显示桌面叠放栏」**；如果你开启了 **「自动贴边收起」**，把鼠标移到屏幕最底/最右侧的细微光条上，或直接按 **`Alt + \``** 即可唤出。
</details>

---

## 🤝 参与贡献与开源协议

欢迎提交 Issue 反馈问题、提出创意建议，或直接发起 Pull Request！

本项目基于 **[MIT License](LICENSE)** 开源，可自由使用、修改与分发。如果它帮你的 Windows 桌面变得清爽了，欢迎点一颗 **Star ⭐** 支持一下！
