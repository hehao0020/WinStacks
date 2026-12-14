package main

// 收纳引擎：按用户勾选的规则把桌面上的文件、应用快捷方式、文件夹移动到「桌面收纳\分类」里，
// 记录历史以便一键撤销，并支持一键解散整个叠放或释放未启用分类回桌面。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type Batch struct {
	Time  time.Time `json:"time"`
	Moves []Move    `json:"moves"`
}

type organizeResult struct {
	Moved    []Move
	Cats     map[string]int
	Order    []string
	Pending  int
	RetryMs  int
	NeedAuth int
}

type StackItem struct {
	Path      string
	Name      string // 展示名（.lnk/.url 自动隐藏后缀）
	SearchKey string // 小写名称 + 拼音首字母，用于免切输入法秒搜
	ModTime   time.Time
	Size      int64
}

type Stack struct {
	Name  string
	Dir   string
	Items []StackItem
}

var (
	desktopDir       string
	publicDesktopDir string
	dataDir          string
	stacks           []*Stack
	visible          []*Stack
	quickItems       []StackItem // 固定在叠放栏上的常用软件/文件快捷启动项
	tempExts         = map[string]bool{
		".tmp":        true,
		".temp":       true,
		".crdownload": true,
		".part":       true,
		".download":   true,
		".partial":    true,
	}
)

func archiveDir() string       { return filepath.Join(desktopDir, cfg.ArchiveFolder) }
func historyPath() string      { return filepath.Join(dataDir, "history.json") }
func baseName(p string) string { return filepath.Base(p) }

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func isHiddenOrSystem(path string) bool {
	a, err := syscall.GetFileAttributes(u16(path))
	return err == nil && a&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM) != 0
}

// fileInUse：能否以独占方式打开文件。正在被 Word/Excel 编辑或正在复制/下载的文件会返回 true。
func fileInUse(path string) bool {
	h, err := syscall.CreateFile(u16(path), syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return true
	}
	syscall.CloseHandle(h)
	return false
}

func uniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	if !exists(p) {
		return p
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if !exists(p) {
			return p
		}
	}
}

func (r *organizeResult) retry(d time.Duration) {
	r.Pending++
	ms := int(d / time.Millisecond)
	if ms < 1000 {
		ms = 1000
	}
	if r.RetryMs == 0 || ms < r.RetryMs {
		r.RetryMs = ms
	}
}

func classifyEntry(name string, isDir bool, extMap map[string]string) (string, bool) {
	if strings.HasPrefix(name, "~$") || strings.HasPrefix(name, ".") || strings.EqualFold(name, "desktop.ini") {
		return "", false
	}
	if isDir {
		// 严格保护自身收纳根目录不被套娃移动
		if strings.EqualFold(name, cfg.ArchiveFolder) {
			return "", false
		}
		if cfg.OrganizeFolders {
			return catFolders, true
		}
		return "", false
	}
	ext := strings.ToLower(filepath.Ext(name))
	if tempExts[ext] {
		return "", false
	}
	// 应用快捷方式单独受 OrganizeApps 控制，未勾选时即使开启「其他文件」也不误收
	if appExts[ext] {
		if cfg.OrganizeApps {
			return catApps, true
		}
		return "", false
	}
	if cat, ok := extMap[ext]; ok {
		return cat, true
	}
	if cfg.OrganizeOther {
		return catOther, true
	}
	return "", false
}

// moveFileOrDir 优先原子重命名；若是跨盘符的普通文件则安全复制后再删除源文件。
func moveFileOrDir(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	info, statErr := os.Lstat(src)
	if statErr != nil || info.IsDir() {
		return err
	}
	// 尝试判断是否为跨卷移动（非权限错误时才走复制+删除）
	if os.IsPermission(err) {
		return err
	}
	data, rerr := os.ReadFile(src)
	if rerr != nil {
		return err
	}
	if werr := os.WriteFile(dst, data, info.Mode()); werr != nil {
		return err
	}
	_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
	if derr := os.Remove(src); derr != nil {
		// 删除源文件需要权限：删掉刚复制的副本，返回权限错误交给提权搬运
		_ = os.Remove(dst)
		return derr
	}
	return nil
}

type elevateTask struct {
	Moves  []Move `json:"moves"`
	Result string `json:"result"`
}

// runElevatedMoveWorker 作为 UAC 提权子进程运行：逐个搬运公用桌面应用并把成功项写回结果文件。
func runElevatedMoveWorker(taskPath string) {
	data, err := os.ReadFile(taskPath)
	if err != nil {
		return
	}
	var task elevateTask
	if json.Unmarshal(data, &task) != nil {
		return
	}
	moved := make([]Move, 0, len(task.Moves))
	for _, m := range task.Moves {
		if !exists(m.From) {
			continue
		}
		if os.MkdirAll(filepath.Dir(m.To), 0o755) != nil {
			continue
		}
		dst := uniquePath(filepath.Dir(m.To), baseName(m.To))
		if moveFileOrDir(m.From, dst) == nil {
			moved = append(moved, Move{From: m.From, To: dst})
		}
	}
	if out, err := json.Marshal(moved); err == nil && task.Result != "" {
		_ = os.WriteFile(task.Result, out, 0o644)
	}
}

func runElevatedMoves(pending []Move) []Move {
	if len(pending) == 0 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	os.MkdirAll(dataDir, 0o755)
	taskFile := filepath.Join(dataDir, "elevate_task.json")
	resFile := filepath.Join(dataDir, "elevate_result.json")
	_ = os.Remove(resFile)
	defer os.Remove(taskFile)
	defer os.Remove(resFile)

	data, err := json.Marshal(elevateTask{Moves: pending, Result: resFile})
	if err != nil || os.WriteFile(taskFile, data, 0o644) != nil {
		return nil
	}
	if !shellRunAsWait(exe, `-elevate-move "`+taskFile+`"`) {
		return nil
	}
	out, err := os.ReadFile(resFile)
	if err != nil {
		return nil
	}
	var moved []Move
	_ = json.Unmarshal(out, &moved)
	return moved
}

func organize(manual bool) organizeResult {
	res := organizeResult{Cats: map[string]int{}}
	extMap := cfg.extMap()
	pinned := map[string]bool{}
	for _, p := range cfg.Pinned {
		pinned[strings.ToLower(p)] = true
	}
	present := map[string]bool{}
	cfgChanged := false
	delay := time.Duration(cfg.DelaySeconds) * time.Second
	now := time.Now()
	var needElevate []Move

	scanDir := func(dir string, publicOnlyApps bool) {
		if dir == "" {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			lname := strings.ToLower(name)
			present[lname] = true

			if pinned[lname] {
				continue
			}
			var cat string
			var ok bool
			if publicOnlyApps {
				// 公用桌面只收纳应用快捷方式，避免误碰共享目录或未知文件
				if e.IsDir() || strings.HasPrefix(name, ".") || strings.EqualFold(name, "desktop.ini") {
					continue
				}
				ext := strings.ToLower(filepath.Ext(name))
				if cfg.OrganizeApps && appExts[ext] {
					cat, ok = catApps, true
				}
			} else {
				cat, ok = classifyEntry(name, e.IsDir(), extMap)
			}
			if !ok {
				continue
			}
			full := filepath.Join(dir, name)
			if isHiddenOrSystem(full) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			// 刚从展开面板拖回桌面的文件/文件夹：说明用户想把它留在桌面
			if recentDragName != "" && strings.EqualFold(name, recentDragName) && now.Sub(recentDragTime) < 2*time.Minute {
				pin(name)
				pinned[lname] = true
				cfgChanged = true
				continue
			}
			newest := info.ModTime()
			if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
				if ct := time.Unix(0, d.CreationTime.Nanoseconds()); ct.After(newest) {
					newest = ct
				}
			}
			age := now.Sub(newest)
			// 右键「新建」出来的文件或文件夹，用户很可能正在改名，给 2 分钟保护期
			if (strings.HasPrefix(name, "新建") || strings.HasPrefix(lname, "new ")) && age < 2*time.Minute {
				res.retry(2*time.Minute - age + time.Second)
				continue
			}
			if !manual && age < delay {
				res.retry(delay - age + time.Second)
				continue
			}
			if !e.IsDir() && !publicOnlyApps && fileInUse(full) {
				res.retry(10 * time.Second)
				continue
			}
			dstDir := filepath.Join(archiveDir(), cat)
			if os.MkdirAll(dstDir, 0o755) != nil {
				continue
			}
			dst := uniquePath(dstDir, name)
			if err := moveFileOrDir(full, dst); err != nil {
				if publicOnlyApps {
					needElevate = append(needElevate, Move{From: full, To: dst})
				} else {
					res.retry(10 * time.Second)
				}
				continue
			}
			res.Moved = append(res.Moved, Move{From: full, To: dst})
			if res.Cats[cat] == 0 {
				res.Order = append(res.Order, cat)
			}
			res.Cats[cat]++
		}
	}

	scanDir(desktopDir, false)
	if cfg.OrganizeApps && publicDesktopDir != "" && !strings.EqualFold(publicDesktopDir, desktopDir) {
		scanDir(publicDesktopDir, true)
	}

	// 公用桌面应用若受 UAC 权限保护：仅在用户主动点整理时请求一次官方 UAC 授权搬运
	if len(needElevate) > 0 {
		if manual && !testMode {
			elevMoved := runElevatedMoves(needElevate)
			for _, m := range elevMoved {
				res.Moved = append(res.Moved, m)
				if res.Cats[catApps] == 0 {
					res.Order = append(res.Order, catApps)
				}
				res.Cats[catApps]++
			}
			if len(elevMoved) < len(needElevate) {
				res.NeedAuth = len(needElevate) - len(elevMoved)
			}
		} else {
			res.NeedAuth = len(needElevate)
		}
	}

	// 清理已经不在桌面上的「保持在桌面」记录
	keep := cfg.Pinned[:0:0]
	for _, p := range cfg.Pinned {
		if present[strings.ToLower(p)] {
			keep = append(keep, p)
		}
	}
	if len(keep) != len(cfg.Pinned) {
		cfg.Pinned = keep
		cfgChanged = true
	}
	if cfgChanged {
		saveConfig()
	}
	if len(res.Moved) > 0 {
		// 如果固定在快捷栏的某个软件/文件被整理移动了位置，自动同步更新其路径永不失效
		qlUpdated := false
		for _, m := range res.Moved {
			for i, q := range cfg.QuickLaunch {
				if strings.EqualFold(q, m.From) {
					cfg.QuickLaunch[i] = m.To
					qlUpdated = true
				}
			}
		}
		if qlUpdated {
			saveConfig()
		}
		h := loadHistory()
		h = append(h, Batch{Time: now, Moves: res.Moved})
		if len(h) > 30 {
			h = h[len(h)-30:]
		}
		saveHistory(h)
	}
	return res
}

func (r organizeResult) summary() string {
	if len(r.Moved) == 1 {
		return fmt.Sprintf("已收纳「%s」→ %s", baseName(r.Moved[0].From), r.Order[0])
	}
	parts := []string{}
	for _, c := range r.Order {
		parts = append(parts, fmt.Sprintf("%s %d", c, r.Cats[c]))
	}
	return fmt.Sprintf("已收纳 %d 项：%s", len(r.Moved), strings.Join(parts, " · "))
}

func loadHistory() []Batch {
	var h []Batch
	if data, err := os.ReadFile(historyPath()); err == nil {
		json.Unmarshal(data, &h)
	}
	return h
}

func saveHistory(h []Batch) {
	os.MkdirAll(dataDir, 0o755)
	if data, err := json.MarshalIndent(h, "", "  "); err == nil {
		os.WriteFile(historyPath(), data, 0o644)
	}
}

// undoLast 把最近一次整理的项目放回桌面，并把它们标记为「保持在桌面」。
func undoLast() (int, bool) {
	h := loadHistory()
	if len(h) == 0 {
		return 0, false
	}
	b := h[len(h)-1]
	h = h[:len(h)-1]
	n := 0
	for _, m := range b.Moves {
		if !exists(m.To) {
			continue
		}
		// 原来自公用桌面的快捷方式撤销时直接放回用户桌面（立即在桌面可见，且无需 UAC 弹窗）
		targetDir := filepath.Dir(m.From)
		if publicDesktopDir != "" && strings.EqualFold(targetDir, publicDesktopDir) {
			targetDir = desktopDir
		}
		dst := filepath.Join(targetDir, baseName(m.From))
		if exists(dst) {
			dst = uniquePath(targetDir, baseName(m.From))
		}
		if moveFileOrDir(m.To, dst) == nil {
			pin(baseName(dst))
			n++
		}
	}
	saveConfig()
	saveHistory(h)
	return n, true
}

func moveBackToDesktop(path string) {
	dst := uniquePath(desktopDir, baseName(path))
	if os.Rename(path, dst) == nil {
		pin(baseName(dst))
		saveConfig()
	}
}

// disableCategory 关闭某个叠放对应的收纳开关，防止放回桌面后又被自动收回去。
func disableCategory(name string) {
	switch name {
	case catApps:
		cfg.OrganizeApps = false
	case catFolders:
		cfg.OrganizeFolders = false
	case catOther:
		cfg.OrganizeOther = false
	default:
		for i := range cfg.Categories {
			if cfg.Categories[i].Name == name {
				cfg.Categories[i].setEnabled(false)
			}
		}
	}
}

// releaseDir 把一个分类目录中的所有项移回桌面，并在空目录时删除该分类目录。
func releaseDir(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		if strings.EqualFold(name, "desktop.ini") {
			continue
		}
		src := filepath.Join(dir, name)
		dst := uniquePath(desktopDir, name)
		if os.Rename(src, dst) == nil {
			n++
		}
	}
	// 如果已空，顺手移除空分类目录
	if rem, err := os.ReadDir(dir); err == nil && len(rem) == 0 {
		os.Remove(dir)
	}
	return n
}

// releaseStack 解散指定叠放：关闭该分类开关，并将里面全部内容放回桌面。
func releaseStack(name string) int {
	disableCategory(name)
	saveConfig()
	return releaseDir(filepath.Join(archiveDir(), name))
}

// releaseDisabledStacks 将所有“当前未勾选启用”但目录里仍有文件的分类放回桌面。
func releaseDisabledStacks() int {
	total := 0
	for _, name := range cfg.allStackNames() {
		if !cfg.isCategoryEnabled(name) {
			total += releaseDir(filepath.Join(archiveDir(), name))
		}
	}
	return total
}

func hasDisabledItems() bool {
	for _, s := range visible {
		if !cfg.isCategoryEnabled(s.Name) {
			return true
		}
	}
	return false
}

func recycle(path string) {
	from := syscall.StringToUTF16(path)
	from = append(from, 0) // 双 0 结尾
	op := SHFILEOPSTRUCTW{Hwnd: popupHwnd, WFunc: FO_DELETE, PFrom: &from[0], FFlags: FOF_ALLOWUNDO}
	pSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
}

// ---------- 叠放数据 ----------

func displayNameFor(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if appExts[ext] {
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	return name
}

func listItems(dir string) []StackItem {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	items := make([]StackItem, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "~$") || strings.EqualFold(name, "desktop.ini") {
			continue
		}
		full := filepath.Join(dir, name)
		if isHiddenOrSystem(full) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		dname := displayNameFor(name)
		items = append(items, StackItem{
			Path:      full,
			Name:      dname,
			SearchKey: strings.ToLower(dname) + " " + pinyinInitials(dname),
			ModTime:   info.ModTime(),
			Size:      info.Size(),
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ModTime.After(items[j].ModTime) })
	return items
}

func refreshStacks() {
	byName := map[string]*Stack{}
	for _, s := range stacks {
		byName[s.Name] = s
	}
	valid := map[string]bool{}
	names := cfg.allStackNames()
	list := make([]*Stack, 0, len(names))
	vis := []*Stack{}
	for _, name := range names {
		s := byName[name]
		if s == nil {
			s = &Stack{Name: name}
		}
		s.Dir = filepath.Join(archiveDir(), name)
		s.Items = listItems(s.Dir)
		for i := range s.Items {
			valid[itemKeyBase(&s.Items[i])] = true
		}
		list = append(list, s)
		if len(s.Items) > 0 {
			vis = append(vis, s)
		}
	}
	stacks, visible = list, vis

	// 刷新快捷启动栏项目（支持自动去重并保留有效路径）
	qi := make([]StackItem, 0, len(cfg.QuickLaunch))
	for _, p := range cfg.QuickLaunch {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		dname := displayNameFor(filepath.Base(p))
		it := StackItem{
			Path:    p,
			Name:    dname,
			ModTime: info.ModTime(),
			Size:    info.Size(),
		}
		valid[itemKeyBase(&it)] = true
		qi = append(qi, it)
	}
	quickItems = qi
	sweepThumbs(valid)
}

func addQuickLaunch(paths ...string) int {
	added, _ := addQuickLaunchAt(len(cfg.QuickLaunch), paths...)
	return added
}

// addQuickLaunchAt 在快捷启动区的指定索引位置插入（或移动已有）常用软件，支持拖放到任意位置插入。
func addQuickLaunchAt(insertAt int, paths ...string) (int, int) {
	if insertAt < 0 {
		insertAt = 0
	}
	if insertAt > len(cfg.QuickLaunch) {
		insertAt = len(cfg.QuickLaunch)
	}
	added, moved := 0, 0
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || !exists(p) {
			continue
		}
		oldIdx := -1
		for i, q := range cfg.QuickLaunch {
			if strings.EqualFold(q, p) {
				oldIdx = i
				break
			}
		}
		if oldIdx >= 0 {
			// 已在快捷栏里：直接移动到目标位置
			item := cfg.QuickLaunch[oldIdx]
			cfg.QuickLaunch = append(cfg.QuickLaunch[:oldIdx], cfg.QuickLaunch[oldIdx+1:]...)
			if oldIdx < insertAt {
				insertAt--
			}
			if insertAt < 0 {
				insertAt = 0
			}
			if insertAt > len(cfg.QuickLaunch) {
				insertAt = len(cfg.QuickLaunch)
			}
			cfg.QuickLaunch = append(cfg.QuickLaunch, "")
			copy(cfg.QuickLaunch[insertAt+1:], cfg.QuickLaunch[insertAt:])
			cfg.QuickLaunch[insertAt] = item
			if oldIdx != insertAt {
				moved++
			}
			insertAt++
			continue
		}
		cfg.QuickLaunch = append(cfg.QuickLaunch, "")
		copy(cfg.QuickLaunch[insertAt+1:], cfg.QuickLaunch[insertAt:])
		cfg.QuickLaunch[insertAt] = p
		insertAt++
		added++
	}
	if added > 0 || moved > 0 {
		saveConfig()
		refreshAll()
	}
	return added, moved
}

// syncQuickLaunchOrder 将内存中拖拽重排后的 quickItems 顺序同步回 cfg.QuickLaunch 并保存。
func syncQuickLaunchOrder() {
	out := make([]string, 0, len(quickItems))
	for _, it := range quickItems {
		out = append(out, it.Path)
	}
	cfg.QuickLaunch = out
	saveConfig()
}

func removeQuickLaunch(path string) {
	out := cfg.QuickLaunch[:0:0]
	for _, q := range cfg.QuickLaunch {
		if !strings.EqualFold(q, path) {
			out = append(out, q)
		}
	}
	cfg.QuickLaunch = out
	saveConfig()
	refreshAll()
}

func moveQuickLaunch(path string, delta int) {
	idx := -1
	for i, q := range cfg.QuickLaunch {
		if strings.EqualFold(q, path) {
			idx = i
			break
		}
	}
	ni := idx + delta
	if idx < 0 || ni < 0 || ni >= len(cfg.QuickLaunch) {
		return
	}
	cfg.QuickLaunch[idx], cfg.QuickLaunch[ni] = cfg.QuickLaunch[ni], cfg.QuickLaunch[idx]
	saveConfig()
	refreshAll()
}
