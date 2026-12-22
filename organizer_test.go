package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

func TestOrganizeUndoAndPin(t *testing.T) {
	tmp := t.TempDir()
	desktopDir = filepath.Join(tmp, "desk")
	dataDir = filepath.Join(tmp, "data")
	cfgPath = filepath.Join(dataDir, "config.json")
	os.MkdirAll(desktopDir, 0o755)
	cfg = defaultConfig()
	// Test 中 os.Chtimes 只改修改时间、不改创建时间，把 DelaySeconds 设为 0 来测试分类逻辑
	cfg.DelaySeconds = 0

	writeOld := func(name string) {
		p := filepath.Join(desktopDir, name)
		os.WriteFile(p, []byte("x"), 0o644)
		old := time.Now().Add(-time.Hour)
		os.Chtimes(p, old, old)
	}
	writeOld("报告.docx")
	writeOld("报表.xlsx")
	writeOld("汇报.pptx")
	writeOld("图.png")
	writeOld("工具.exe")
	writeOld("微信.lnk")
	writeOld("~$报告.docx") // Office 锁文件不应移动
	os.MkdirAll(filepath.Join(desktopDir, "自有文件夹"), 0o755)
	// 新建文件处于防误伤保护期内
	os.WriteFile(filepath.Join(desktopDir, "新建 文本文档.txt"), []byte(""), 0o644)

	res := organize(false)
	if len(res.Moved) != 4 {
		t.Fatalf("默认规则应收纳 4 个文件，实际 %d", len(res.Moved))
	}
	if !exists(filepath.Join(archiveDir(), "文档", "报告.docx")) ||
		!exists(filepath.Join(archiveDir(), "表格", "报表.xlsx")) ||
		!exists(filepath.Join(archiveDir(), "演示", "汇报.pptx")) ||
		!exists(filepath.Join(archiveDir(), "图片", "图.png")) {
		t.Fatalf("分类目录缺少文件")
	}
	for _, keep := range []string{"工具.exe", "微信.lnk", "~$报告.docx", "自有文件夹", "新建 文本文档.txt"} {
		if !exists(filepath.Join(desktopDir, keep)) {
			t.Fatalf("%s 不应该被移动", keep)
		}
	}

	// 同名冲突自动加 (2)
	writeOld("报告.docx")
	res2 := organize(false)
	if len(res2.Moved) != 1 || !exists(filepath.Join(archiveDir(), "文档", "报告 (2).docx")) {
		t.Fatalf("重名冲突处理失败: %+v", res2.Moved)
	}

	// 撤销上次整理：应把 报告 (2).docx 放回桌面并加入 pinned，再次整理不会被立刻收走
	n, ok := undoLast()
	if !ok || n != 1 || !exists(filepath.Join(desktopDir, "报告.docx")) {
		t.Fatalf("撤销失败: n=%d ok=%v", n, ok)
	}
	res3 := organize(true)
	if len(res3.Moved) != 0 {
		t.Fatalf("撤销后文件应保持在桌面，但又被收纳了: %+v", res3.Moved)
	}
}

func TestSelectiveAppsFoldersAndRelease(t *testing.T) {
	tmp := t.TempDir()
	desktopDir = filepath.Join(tmp, "desk")
	dataDir = filepath.Join(tmp, "data")
	cfgPath = filepath.Join(dataDir, "config.json")
	os.MkdirAll(desktopDir, 0o755)
	cfg = defaultConfig()
	cfg.DelaySeconds = 0

	writeFile := func(name string) {
		os.WriteFile(filepath.Join(desktopDir, name), []byte("x"), 0o644)
	}
	writeFile("Cursor.lnk")
	writeFile("博客.url")
	writeFile("setup.exe")
	writeFile("main.py")
	writeFile("readme.xyz")
	writeFile("downloading.crdownload")
	os.MkdirAll(filepath.Join(desktopDir, "项目A"), 0o755)
	os.WriteFile(filepath.Join(desktopDir, "项目A", "a.txt"), []byte("hi"), 0o644)

	// 1. 开启「其他文件」但关闭「应用」和「文件夹」：绝不误收 .lnk/.url、文件夹和下载临时文件
	cfg.OrganizeOther = true
	cfg.OrganizeApps = false
	cfg.OrganizeFolders = false
	res := organize(true)
	if len(res.Moved) != 3 { // setup.exe, main.py, readme.xyz -> 其他
		t.Fatalf("期望收纳 3 项到其他，实际 %d: %+v", len(res.Moved), res.Moved)
	}
	for _, keep := range []string{"Cursor.lnk", "博客.url", "项目A", "downloading.crdownload"} {
		if !exists(filepath.Join(desktopDir, keep)) {
			t.Fatalf("未启用对应开关时不应移动 %s", keep)
		}
	}

	// 2. 开启「应用」和「文件夹」，验证收纳且不套娃移动自身 桌面收纳 目录
	cfg.OrganizeApps = true
	cfg.OrganizeFolders = true
	res2 := organize(true)
	if len(res2.Moved) != 3 {
		t.Fatalf("期望收纳 2 应用 + 1 文件夹，实际 %d: %+v", len(res2.Moved), res2.Moved)
	}
	if !exists(filepath.Join(archiveDir(), catApps, "Cursor.lnk")) ||
		!exists(filepath.Join(archiveDir(), catApps, "博客.url")) ||
		!exists(filepath.Join(archiveDir(), catFolders, "项目A", "a.txt")) {
		t.Fatalf("应用或文件夹未正确收纳")
	}
	if !exists(archiveDir()) {
		t.Fatalf("自身收纳目录不能被移动")
	}

	// 验证 .lnk 展示名自动隐藏后缀
	items := listItems(filepath.Join(archiveDir(), catApps))
	foundClean := false
	for _, it := range items {
		if it.Name == "Cursor" {
			foundClean = true
		}
	}
	if !foundClean {
		t.Fatalf("快捷方式展示名未隐藏 .lnk 后缀: %+v", items)
	}

	// 3. 一键解散「文件夹」叠放：应移回桌面并自动关闭 OrganizeFolders
	released := releaseStack(catFolders)
	if released != 1 || cfg.OrganizeFolders || !exists(filepath.Join(desktopDir, "项目A", "a.txt")) {
		t.Fatalf("解散文件夹叠放失败: released=%d flag=%v", released, cfg.OrganizeFolders)
	}

	// 4. 取消勾选「应用」并调用 releaseDisabledStacks：应把两个应用放回桌面
	cfg.OrganizeApps = false
	n2 := releaseDisabledStacks()
	if n2 != 2 || !exists(filepath.Join(desktopDir, "Cursor.lnk")) || !exists(filepath.Join(desktopDir, "博客.url")) {
		t.Fatalf("放回未启用项失败: n=%d", n2)
	}
}

func TestPublicDesktopAndNoExtFiles(t *testing.T) {
	tmp := t.TempDir()
	desktopDir = filepath.Join(tmp, "user_desk")
	publicDesktopDir = filepath.Join(tmp, "public_desk")
	dataDir = filepath.Join(tmp, "data")
	cfgPath = filepath.Join(dataDir, "config.json")
	os.MkdirAll(desktopDir, 0o755)
	os.MkdirAll(publicDesktopDir, 0o755)
	defer func() { publicDesktopDir = "" }()

	cfg = defaultConfig()
	cfg.DelaySeconds = 0
	cfg.OrganizeApps = true
	cfg.OrganizeOther = true

	// 公用桌面放一个应用快捷方式 + 用户桌面放一个完全没有后缀的文件
	os.WriteFile(filepath.Join(publicDesktopDir, "QQ.lnk"), []byte("lnk"), 0o644)
	os.WriteFile(filepath.Join(desktopDir, "README"), []byte("noext"), 0o644)

	res := organize(true)
	if len(res.Moved) != 2 {
		t.Fatalf("期望收纳公用桌面应用 + 无后缀文件共 2 项，实际 %d: %+v", len(res.Moved), res.Moved)
	}
	if !exists(filepath.Join(archiveDir(), catApps, "QQ.lnk")) {
		t.Fatalf("公用桌面应用 QQ.lnk 未收纳进应用叠放")
	}
	if !exists(filepath.Join(archiveDir(), catOther, "README")) {
		t.Fatalf("无后缀文件 README 未收纳进其他叠放")
	}

	// 撤销时，原来自公用桌面的 QQ.lnk 应放回用户桌面（可见且无需提权）
	n, ok := undoLast()
	if !ok || n != 2 || !exists(filepath.Join(desktopDir, "QQ.lnk")) || !exists(filepath.Join(desktopDir, "README")) {
		t.Fatalf("撤销公用桌面与无后缀项失败: n=%d ok=%v", n, ok)
	}
}

func TestPinyinInitials(t *testing.T) {
	cases := map[string]string{
		"鱼骨图模板":  "ygtmb",
		"微信":     "wx",
		"腾讯会议":   "txhy",
		"Chrome": "chrome",
	}
	for in, want := range cases {
		if got := pinyinInitials(in); got != want {
			t.Fatalf("pinyinInitials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestThumbDiskCacheAndLRU(t *testing.T) {
	tmp := t.TempDir()
	dataDir = tmp
	thumbMu.Lock()
	thumbCache = map[string]*Thumb{}
	thumbDirty = true
	thumbCache["a|1|1|62"] = &Thumb{pixels: []uint32{0xFF112233, 0xFF445566, 0xFF778899, 0xFFAABBCC}, w: 2, h: 2, opaque: true, lastUsed: 1}
	thumbCache["b|2|2|62"] = &Thumb{pixels: []uint32{0x80102030}, w: 1, h: 1, opaque: false, lastUsed: 5}
	thumbCache["c|3|3|62"] = &Thumb{pixels: []uint32{0xFF010203}, w: 1, h: 1, opaque: true, lastUsed: 9}
	thumbMu.Unlock()

	// 验证 LRU 淘汰最旧的 key "a"
	trimThumbCache(2)
	thumbMu.Lock()
	if _, ok := thumbCache["a|1|1|62"]; ok {
		thumbMu.Unlock()
		t.Fatalf("LRU 应淘汰最旧的条目 a")
	}
	thumbDirty = true
	thumbMu.Unlock()

	// 写入磁盘缓存并重新加载验证
	saveThumbDiskCacheAsync()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !exists(thumbCachePath()) {
		time.Sleep(20 * time.Millisecond)
	}
	if !exists(thumbCachePath()) {
		t.Fatalf("磁盘缩略图缓存文件未生成")
	}
	thumbMu.Lock()
	thumbCache = map[string]*Thumb{}
	thumbMu.Unlock()
	loadThumbDiskCache()
	thumbMu.Lock()
	defer thumbMu.Unlock()
	tb := thumbCache["b|2|2|62"]
	tc := thumbCache["c|3|3|62"]
	if tb == nil || tc == nil || tb.w != 1 || tb.pixels[0] != 0x80102030 || !tc.opaque {
		t.Fatalf("磁盘缓存恢复数据不一致: tb=%+v tc=%+v", tb, tc)
	}
}

func TestQuickLaunchInsertAndReorder(t *testing.T) {
	tmp := t.TempDir()
	desktopDir = filepath.Join(tmp, "Desktop")
	publicDesktopDir = ""
	dataDir = filepath.Join(tmp, "Data")
	os.MkdirAll(desktopDir, 0o755)
	cfg = defaultConfig()

	a := filepath.Join(desktopDir, "A.lnk")
	b := filepath.Join(desktopDir, "B.lnk")
	c := filepath.Join(desktopDir, "C.lnk")
	d := filepath.Join(desktopDir, "D.lnk")
	for _, p := range []string{a, b, c, d} {
		os.WriteFile(p, []byte("x"), 0o644)
	}

	// 追加 A、C
	if n, _ := addQuickLaunchAt(0, a); n != 1 {
		t.Fatalf("插入 A 失败")
	}
	if n, _ := addQuickLaunchAt(1, c); n != 1 {
		t.Fatalf("插入 C 失败")
	}
	// 在中间位置 1 插入 B → [A, B, C]
	if n, _ := addQuickLaunchAt(1, b); n != 1 {
		t.Fatalf("中间插入 B 失败")
	}
	// 在最前面位置 0 插入 D → [D, A, B, C]
	if n, _ := addQuickLaunchAt(0, d); n != 1 {
		t.Fatalf("头部插入 D 失败")
	}
	want := []string{d, a, b, c}
	for i, w := range want {
		if cfg.QuickLaunch[i] != w {
			t.Fatalf("插入顺序不符: got=%v want=%v", cfg.QuickLaunch, want)
		}
	}
	// 拖入已存在的 C 到位置 1 → [D, C, A, B]
	if added, moved := addQuickLaunchAt(1, c); added != 0 || moved != 1 {
		t.Fatalf("移动已有项失败: added=%d moved=%d", added, moved)
	}
	want2 := []string{d, c, a, b}
	for i, w := range want2 {
		if cfg.QuickLaunch[i] != w {
			t.Fatalf("移动顺序不符: got=%v want=%v", cfg.QuickLaunch, want2)
		}
	}
}

func TestMappedDirsAtomicConfigRenameAndPreview(t *testing.T) {
	tmp := t.TempDir()
	desktopDir = filepath.Join(tmp, "Desktop")
	publicDesktopDir = ""
	dataDir = filepath.Join(tmp, "Data")
	cfgPath = filepath.Join(dataDir, "config.json")
	os.MkdirAll(desktopDir, 0o755)
	os.MkdirAll(dataDir, 0o755)
	cfg = defaultConfig()

	// 1. 映射外部硬盘目录（不搬原文件，取消映射也保留原文件）
	extDir := filepath.Join(tmp, "WorkProjects")
	os.MkdirAll(extDir, 0o755)
	note := filepath.Join(extDir, "hello.md")
	os.WriteFile(note, []byte("# 标题\n这是测试文本内容\n"), 0o644)

	if !addMappedDir(extDir) {
		t.Fatalf("addMappedDir 失败")
	}
	foundMapped := false
	for _, s := range visible {
		if s.Mapped && s.Dir == extDir && len(s.Items) == 1 {
			foundMapped = true
		}
	}
	if !foundMapped {
		t.Fatalf("映射目录未出现在 visible 叠放中")
	}

	// 2. 内置文本空格快速预览
	pd := buildPreviewData(note)
	if pd == nil || pd.kind != previewText || len(pd.lines) < 2 {
		t.Fatalf("文本快速预览解析失败: %+v", pd)
	}

	// 3. 安全重命名并验证非法文件名拦截
	if _, err := renamePath(note, "bad/name.md"); err == nil {
		t.Fatalf("应拒绝含斜杠的非法文件名")
	}
	newNote, err := renamePath(note, "renamed.md")
	if err != nil || !exists(newNote) || exists(note) {
		t.Fatalf("安全重命名失败: new=%q err=%v", newNote, err)
	}

	// 4. 原子配置落盘 + 损坏主文件自动从 .bak 恢复
	cfg.ViewMode = "list"
	saveConfig() // 首次写 config.json
	cfg.LabelMode = "never"
	saveConfig() // 第二次写触发生成 .bak（含 ViewMode=list）
	os.WriteFile(cfgPath, []byte("{corrupted json"), 0o644)
	if !loadConfig() || cfg.ViewMode != "list" {
		t.Fatalf("主配置损坏时未能从 .bak 自动恢复: ViewMode=%q", cfg.ViewMode)
	}

	// 5. 取消映射后原目录与原文件完好无损
	removeMappedDir(extDir)
	if !exists(newNote) {
		t.Fatalf("取消映射不应删除硬盘原文件")
	}

	// 6. 框选多选命中与收集路径测试
	items := []*StackItem{
		{Path: `C:\tmp\a.png`, Name: "a.png"},
		{Path: `C:\tmp\b.png`, Name: "b.png"},
		{Path: `C:\tmp\c.png`, Name: "c.png"},
	}
	g := popupGeom{cols: 4, rows: 1, visRows: 1, cellW: 108, cellH: 122, header: 54, pad: 16, w: 472, h: 192}
	cfg.ViewMode = "grid"
	sel := updateMarqueeSelection(items, g, 0, marqueeRect(10, 60, 210, 170), nil)
	got := collectSelectedPaths(items, sel, -1)
	if len(got) != 2 || got[0] != items[0].Path || got[1] != items[1].Path {
		t.Fatalf("框选多选结果不符: got=%v", got)
	}

	// 7. 面板新建文件夹与拖入文件归档（含防套娃保护）
	targetDir := filepath.Join(tmp, "DropTarget")
	os.MkdirAll(targetDir, 0o755)
	newSub, err := createNewFolderIn(targetDir)
	if err != nil || !isDirPath(newSub) {
		t.Fatalf("createNewFolderIn 失败: %v", err)
	}
	dropSrc := filepath.Join(tmp, "incoming.txt")
	os.WriteFile(dropSrc, []byte("ok"), 0o644)
	// 拖入正常文件应成功移入，拖入父目录自身应被跳过防套娃
	if moved := importDroppedFilesToDir(newSub, []string{dropSrc, targetDir}); moved != 1 {
		t.Fatalf("importDroppedFilesToDir 计数异常: got=%d want=1", moved)
	}
	if !exists(filepath.Join(newSub, "incoming.txt")) || exists(dropSrc) {
		t.Fatalf("拖入文件未正确移入目标子文件夹")
	}
}

func TestRenameEditorAndAutoHideKeepAlive(t *testing.T) {
	// 1. 文件后缀分离与自动保护
	s, e := splitRenameStemExt("微信.lnk", false)
	if s != "微信" || e != ".lnk" {
		t.Fatalf("splitRenameStemExt(微信.lnk) = (%q, %q)", s, e)
	}
	if got := combineRenameResult("企业微信", ".lnk"); got != "企业微信.lnk" {
		t.Fatalf("combineRenameResult 自动补尾缀失败: %q", got)
	}
	if got := combineRenameResult("企业微信.lnk", ".lnk"); got != "企业微信.lnk" {
		t.Fatalf("combineRenameResult 去重尾缀失败: %q", got)
	}
	// 文件夹不拆分尾缀
	fs, fe := splitRenameStemExt("项目.2026", true)
	if fs != "项目.2026" || fe != "" {
		t.Fatalf("文件夹不应拆分尾缀: (%q, %q)", fs, fe)
	}
	// 隐藏文件 .gitignore 保留完整编辑
	hs, he := splitRenameStemExt(".gitignore", false)
	if hs != ".gitignore" || he != "" {
		t.Fatalf("隐藏文件拆分异常: (%q, %q)", hs, he)
	}

	// 2. 光标左右移动、Home/End、中间插入与 Delete/Backspace（含中文多字节）
	tmp := t.TempDir()
	lnk := filepath.Join(tmp, "微信.lnk")
	os.WriteFile(lnk, []byte("x"), 0o644)
	var ed renameEditor
	ed.open(lnk)
	if !ed.active() || ed.text != "微信" || ed.ext != ".lnk" || !ed.selAll || ed.cursor != 2 {
		t.Fatalf("renameEditor.open 初始态异常: %+v", ed)
	}
	// 向右取消全选光标停末尾，向左移 1 格到「微|信」中间插入「小」→「微小信」
	ed.moveRight()
	ed.moveLeft()
	ed.insert("小")
	if ed.text != "微小信" || ed.cursor != 2 {
		t.Fatalf("中间插入异常: text=%q cursor=%d", ed.text, ed.cursor)
	}
	// Home + Delete 删除「微」→「小信」，再 End + Backspace 删除「信」→「小」
	ed.moveHome()
	ed.del()
	if ed.text != "小信" || ed.cursor != 0 {
		t.Fatalf("Home+Delete 异常: text=%q cursor=%d", ed.text, ed.cursor)
	}
	ed.moveEnd()
	ed.backspace()
	if ed.resultName() != "小.lnk" {
		t.Fatalf("最终文件名异常: %q", ed.resultName())
	}
	// Ctrl+A 后直接输入应整段替换且尾缀仍在
	ed.selectAll()
	ed.insert("工作微信")
	if ed.resultName() != "工作微信.lnk" {
		t.Fatalf("全选替换失败: %q", ed.resultName())
	}

	// 3. 自动隐藏宽裕保活热区：应覆盖 Dock 下方到任务栏边缘的全部空隙与上方跃出区
	wa := RECT{0, 0, 1920, 1040}
	glass := RECT{600, 820, 1320, 890} // 模拟离底边有一定距离的横排 Dock
	keep := panelKeepAliveRect(glass, wa, true)
	if !inRect(keep, 960, 1020) {
		t.Fatalf("保活热区应覆盖 Dock 与任务栏之间的底部区域: keep=%+v", keep)
	}
	if !inRect(keep, 960, 760) {
		t.Fatalf("保活热区应覆盖 Dock 上方放大图标与气泡区域: keep=%+v", keep)
	}
	if inRect(keep, 960, 500) {
		t.Fatalf("鼠标移到屏幕中部时应离开保活热区: keep=%+v", keep)
	}

	// 4. 负数坐标 itoa 校验（多屏左侧副屏虚拟桌面坐标）与默认横排 Dock 配置
	if itoa(-1920) != "-1920" || itoa(0) != "0" || itoa(144) != "144" {
		t.Fatalf("itoa 格式化异常: %q %q %q", itoa(-1920), itoa(0), itoa(144))
	}
	if def := defaultConfig(); def.Layout != "horizontal" || def.TaskbarMode != "off" {
		t.Fatalf("默认配置异常: Layout=%q TaskbarMode=%q", def.Layout, def.TaskbarMode)
	}
	// 5. 原生任务栏模式归一化与 Windows Build 号探测
	if normalizeTaskbarMode("clear") != "clear" || normalizeTaskbarMode("blur") != "blur" ||
		normalizeTaskbarMode("autohide") != "autohide" || normalizeTaskbarMode("unknown") != "off" {
		t.Fatalf("normalizeTaskbarMode 异常")
	}
	if winBuildNumber() < 10240 {
		t.Fatalf("winBuildNumber 探测异常: %d", winBuildNumber())
	}
	// 6. 内置 Win11 透明任务栏 TAP DLL 完整性与共享内存结构对齐校验
	if len(embeddedTapDLL) < 4096 || embeddedTapDLL[0] != 'M' || embeddedTapDLL[1] != 'Z' {
		t.Fatalf("内置 Win11 TAP DLL 异常: len=%d", len(embeddedTapDLL))
	}
	if sz := unsafe.Sizeof(tapSharedCtl{}); sz != tapShmBytes {
		t.Fatalf("tapSharedCtl 大小不匹配: got %d want %d", sz, tapShmBytes)
	}
	// 7. Dock 待办提醒优先级、递增弹跳高度与完成停止校验
	cfg = defaultConfig()
	p := `C:\Users\demo\report.docx`
	setQuickTodo(p, 1)
	it := getTodo(p)
	if it == nil || it.Priority != 1 || it.Done {
		t.Fatalf("setQuickTodo 异常: %+v", it)
	}
	if f0 := todoEscalationFactor(it, time.Unix(it.AddedAt, 0)); f0 >= 0.7 {
		t.Fatalf("初始递增倍率异常: %v", f0)
	}
	if f1 := todoEscalationFactor(it, time.Unix(it.AddedAt+3600, 0)); f1 != 1.80 {
		t.Fatalf("超时递增应封顶于临界上限 1.80: %v", f1)
	}
	if s1 := todoSizeFactor(it, time.Unix(it.AddedAt+3600, 0)); s1 != 1.35 {
		t.Fatalf("金币尺寸递增应封顶于临界上限 1.35: %v", s1)
	}
	if normalizeTodoStyle("unknown") != "coin" || normalizeTodoStyle("vine") != "vine" || normalizeTodoStyle("coin") != "coin" {
		t.Fatalf("normalizeTodoStyle 异常")
	}
	// 验证单个待办项可独立二选一设置样式
	setQuickTodoStyle(p, "vine")
	if itemTodoStyle(getTodo(p)) != "vine" {
		t.Fatalf("setQuickTodoStyle(vine) 未生效")
	}
	setQuickTodoStyle(p, "coin")
	if itemTodoStyle(getTodo(p)) != "coin" {
		t.Fatalf("setQuickTodoStyle(coin) 未生效")
	}
	toggleQuickTodoDone(p)
	if b := todoBounceOffset(p, time.Now()); b != 0 {
		t.Fatalf("已完成待办不应再弹跳: %v", b)
	}
	if todoMaxBouncePx("high") <= todoMaxBouncePx("medium") || todoMaxBouncePx("medium") <= todoMaxBouncePx("low") {
		t.Fatalf("弹跳高度三档递增异常")
	}
	if normalizeTodoBounceHeight("super") != "high" {
		t.Fatalf("旧配置 super 应兼容映射到 high")
	}
	// 验证待办区稳定排在快捷应用区之前，便于分隔线切出「叠放 | 待办 | 快捷应用」
	quickItems = []StackItem{
		{Path: `C:\Users\demo\app1.lnk`, Name: "app1"},
		{Path: p, Name: "report.docx"},
		{Path: `C:\Users\demo\app2.lnk`, Name: "app2"},
	}
	sortQuickTodosFirst()
	if todoQuickCount() != 1 || quickItems[0].Path != p {
		t.Fatalf("sortQuickTodosFirst 分区异常: count=%d first=%q", todoQuickCount(), quickItems[0].Path)
	}
	// 验证待办区支持 left / center / right 自定义位置且仅待办区返回 [todoStart, todoEnd)
	cfg.TodoPosition = "left"
	slL, _, tsL, teL := dockOrderedSlots()
	if tsL != 0 || teL != 1 || len(slL) == 0 || !slL[0].isQuick || slL[0].index != 0 {
		t.Fatalf("待办区 left 位置异常: ts=%d te=%d", tsL, teL)
	}
	// 回归断言：待办区在最左侧时，slotRect(0) 必须精准返回叠放区第 0 项坐标，而非待办区第 0 项
	visible = []*Stack{{Name: "演示", Dir: `C:\Users\demo\演示`}}
	slL2, _, _, _ := dockOrderedSlots()
	sr := slotRect(0)
	fL := computeDockFrame()
	wantIdx := dockSlotIndex(slL2, false, 0)
	wantCX := int32(fL.items[wantIdx].cx)
	if sr.Left > wantCX || sr.Right < wantCX {
		t.Fatalf("slotRect(0) 锚定错位: got=[%d,%d] wantCX=%d", sr.Left, sr.Right, wantCX)
	}
	visible = nil
	cfg.TodoPosition = "right"
	slR, _, tsR, teR := dockOrderedSlots()
	if teR != len(slR) || tsR != teR-1 {
		t.Fatalf("待办区 right 位置异常: ts=%d te=%d total=%d", tsR, teR, len(slR))
	}
	cfg.TodoPosition = "center"
}
