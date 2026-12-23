package main

// 桌面叠放待办提醒模块（零额外窗口、零第三方依赖、无待办时 0% CPU）：
// 支持三区分隔（叠放 | 待办 | 快捷应用），每个待办可独立二选一提醒样式：
//   - coin（撞方块蹦金币）：图标与问号方块保持明显距离；图标先起跳撞击方块 → 方块被撞单独弹起 → 正上方弹出 3D 翻面立体金币（内含优先级 1/2/3）。
//   - vine（攀天藤）：图标正上方生长波浪翠绿藤蔓+交替叶片+顶部金币，随时间长高并轻柔摇曳。

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type TodoItem struct {
	Priority int    `json:"priority"`           // 1=最急, 2=重要, 3=一般, 0=普通
	Done     bool   `json:"done,omitempty"`     // 已完成后停止动画并显示 ✓
	AddedAt  int64  `json:"addedAt,omitempty"`  // 创建/重设时间戳（秒），用于随时间渐高渐大
	Escalate *bool  `json:"escalate,omitempty"` // 单独覆盖是否随时间自动调高（nil=跟随全局）
	Style    string `json:"style,omitempty"`    // 单项独立样式：coin(撞方块蹦金币) / vine(攀天藤)；空=跟随全局默认
}

func normalizeTodoStyle(s string) string {
	if s == "vine" {
		return "vine"
	}
	return "coin"
}

func normalizeAnimSpeed(s string) string {
	switch s {
	case "slow", "normal", "fast":
		return s
	default:
		return "fast"
	}
}

func animSpeedMode() string {
	if cfg == nil {
		return "fast"
	}
	return normalizeAnimSpeed(cfg.AnimSpeed)
}

// animSpeedFactor 返回动画速度倍率（同时作用于 Dock 放大阻尼、撞方块蹦金币、攀天藤摇曳）。
func animSpeedFactor() float64 {
	switch animSpeedMode() {
	case "slow":
		return 0.72
	case "normal":
		return 1.0
	default: // "fast"
		return 1.65
	}
}

func setAnimSpeed(mode string) {
	mode = normalizeAnimSpeed(mode)
	if cfg == nil || animSpeedMode() == mode {
		return
	}
	cfg.AnimSpeed = mode
	saveConfig()
	if settingsVisible {
		renderSettings()
	}
}

func normalizeTodoPosition(p string) string {
	switch p {
	case "left", "center", "right":
		return p
	default:
		return "center"
	}
}

func todoPositionMode() string {
	if cfg == nil {
		return "center"
	}
	return normalizeTodoPosition(cfg.TodoPosition)
}

func setTodoPosition(pos string) {
	pos = normalizeTodoPosition(pos)
	if cfg == nil || todoPositionMode() == pos {
		return
	}
	cfg.TodoPosition = pos
	saveConfig()
	if panelHwnd != 0 {
		updatePanel()
	}
	if settingsVisible {
		renderSettings()
	}
}

// dockOrderedSlots 按用户自定义待办区位置（left / center / right）生成统一槽位映射，
// 返回的 sepBreaks 是需要绘制细分隔线的槽位索引（最多 2 个），todoStart/todoEnd 是待办区范围。
func dockOrderedSlots() (slots []slotHit, sepBreaks []int, todoStart, todoEnd int) {
	nv := len(visible)
	nt := todoQuickCount()
	na := len(quickItems) - nt
	slots = make([]slotHit, 0, nv+nt+na)
	todoStart, todoEnd = -1, -1

	appendStacks := func() {
		for i := 0; i < nv; i++ {
			slots = append(slots, slotHit{isQuick: false, index: i})
		}
	}
	appendTodos := func() {
		if nt > 0 {
			todoStart = len(slots)
			for i := 0; i < nt; i++ {
				slots = append(slots, slotHit{isQuick: true, index: i})
			}
			todoEnd = len(slots)
		}
	}
	appendApps := func() {
		for i := nt; i < nt+na; i++ {
			slots = append(slots, slotHit{isQuick: true, index: i})
		}
	}

	var order [3]func()
	switch todoPositionMode() {
	case "left":
		order = [3]func(){appendTodos, appendStacks, appendApps}
	case "right":
		order = [3]func(){appendStacks, appendApps, appendTodos}
	default:
		order = [3]func(){appendStacks, appendTodos, appendApps}
	}

	for _, fn := range order {
		before := len(slots)
		fn()
		if before > 0 && len(slots) > before {
			sepBreaks = append(sepBreaks, before)
		}
	}
	return
}

func todoStyleMode() string {
	if cfg == nil {
		return "coin"
	}
	return normalizeTodoStyle(cfg.TodoStyle)
}

// itemTodoStyle 返回指定待办项实际生效的提醒样式（支持每项独立二选一）。
func itemTodoStyle(it *TodoItem) string {
	if it != nil && (it.Style == "coin" || it.Style == "vine") {
		return it.Style
	}
	return todoStyleMode()
}

func normalizeTodoBounceHeight(h string) string {
	switch h {
	case "low", "medium", "high":
		return h
	case "super":
		return "high"
	default:
		return "medium"
	}
}

func todoBounceHeightMode() string {
	if cfg == nil {
		return "medium"
	}
	return normalizeTodoBounceHeight(cfg.TodoBounceHeight)
}

func todoGlobalEscalate() bool {
	if cfg == nil || cfg.TodoEscalate == nil {
		return true
	}
	return *cfg.TodoEscalate
}

func todoMaxBouncePx(mode string) float64 {
	switch normalizeTodoBounceHeight(mode) {
	case "low":
		return 10
	case "high":
		return 28
	default: // "medium"
		return 18
	}
}

func todoKey(path string) string {
	return strings.ToLower(strings.TrimSpace(path))
}

func getTodo(path string) *TodoItem {
	if cfg == nil || cfg.Todos == nil || path == "" {
		return nil
	}
	return cfg.Todos[todoKey(path)]
}

func isTodoEscalateOn(it *TodoItem) bool {
	if it != nil && it.Escalate != nil {
		return *it.Escalate
	}
	return todoGlobalEscalate()
}

func todoGrowthSpeedVal() int {
	if cfg == nil || cfg.TodoGrowthSpeed == nil {
		return 50
	}
	v := *cfg.TodoGrowthSpeed
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// todoGrowthFactor 将 0%~100% 滑块无级映射为超快成长速度倍率：
// 0% = 0.15×（极慢）, 50% = 2.0×（适中）, 100% = 60.0×（几秒内肉眼可见飞速长满）。
func todoGrowthFactor() float64 {
	v := float64(todoGrowthSpeedVal()) / 50.0
	if v <= 1.0 {
		return 0.15 + 1.85*v
	}
	// 50% -> 100% 平滑猛加速曲线，100% 达到 60.0×
	t := v - 1.0
	return 2.0 + 58.0*t*t
}

func setTodoGrowthSpeed(v int) {
	if cfg == nil {
		return
	}
	if v < 0 {
		v = 0
	} else if v > 100 {
		v = 100
	}
	if cfg.TodoGrowthSpeed != nil && *cfg.TodoGrowthSpeed == v {
		return
	}
	cfg.TodoGrowthSpeed = &v
	if panelHwnd != 0 {
		renderPanel()
	}
	if settingsVisible {
		renderSettings()
	}
}

// todoVineMaxPx 返回攀天藤在 Dock 透明区内允许生长的最高临界像素。
// 日常极轻模式保持紧凑（不撑大窗口浪费内存）；仅主动开启「速生演示」时拉高到 220px！
func todoVineMaxPx() float64 {
	s := float64(sc(100)) / 100.0
	if todoGrowSeconds() <= 0 {
		switch todoBounceHeightMode() {
		case "low":
			return 44 * s
		case "high":
			return 86 * s
		default:
			return 64 * s
		}
	}
	switch todoBounceHeightMode() {
	case "low":
		return 96 * s
	case "high":
		return 220 * s
	default:
		return 150 * s
	}
}

// todoCurrentVineLen 计算当前时刻指定藤蔓待办的实际生长长度。
func todoCurrentVineLen(it *TodoItem, now time.Time) float64 {
	s := float64(sc(100)) / 100.0
	esc := todoEscalationFactor(it, now) // 0.55 ~ 1.80
	// 归一化到 0..1 进度，让攀天藤从 32px 平滑长到 todoVineMaxPx()（最高 260px！）
	prog := (esc - 0.55) / (1.80 - 0.55)
	if prog < 0 {
		prog = 0
	} else if prog > 1 {
		prog = 1
	}
	minLen := 32.0 * s
	maxLen := todoVineMaxPx()
	return minLen + prog*(maxLen-minLen)
}

func todoGrowSeconds() int {
	if cfg == nil {
		return 0
	}
	if cfg.TodoGrowSeconds == 10 || cfg.TodoGrowSeconds == 30 {
		return cfg.TodoGrowSeconds
	}
	return 0
}

func setTodoGrowSeconds(sec int) {
	if cfg == nil {
		return
	}
	if sec != 10 && sec != 30 {
		sec = 0
	}
	cfg.TodoGrowSeconds = sec
	// 重置未完成待办的起始时间，点了立即从头演示冲天 + 绕屏「回」字！
	nowUnix := time.Now().Unix()
	if cfg.Todos != nil {
		for _, it := range cfg.Todos {
			if it != nil && !it.Done {
				it.AddedAt = nowUnix
			}
		}
	}
	saveConfig()
	syncTodoTimer()
	if panelHwnd != 0 {
		updatePanel()
	}
	syncVineBorder()
	if settingsVisible {
		renderSettings()
	}
}

func resetActiveTodoGrowth() {
	if cfg == nil || cfg.Todos == nil {
		return
	}
	nowUnix := time.Now().Unix()
	for _, it := range cfg.Todos {
		if it != nil && it.Priority > 0 && !it.Done {
			it.AddedAt = nowUnix
		}
	}
}

// todoEscalationFactor 计算「随时间渐高」倍率（毫秒级平滑连续生长，严格设置临界上限 1.80×）：
func todoEscalationFactor(it *TodoItem, now time.Time) float64 {
	if it == nil || !isTodoEscalateOn(it) {
		return 1.0
	}
	if gs := todoGrowSeconds(); gs > 0 {
		elapsed := float64(now.UnixMilli()-it.AddedAt*1000) / 1000.0
		if elapsed <= 0 {
			return 0.55
		}
		ramp := float64(gs) * 0.25
		if ramp < 1.5 {
			ramp = 1.5
		}
		p := elapsed / ramp
		if p > 1.0 {
			p = 1.0
		}
		return 0.55 + p*(1.80-0.55)
	}
	elapsed := float64(now.UnixMilli()-it.AddedAt*1000) / 1000.0
	if it.AddedAt <= 0 || elapsed <= 0 {
		return 0.55
	}
	f := 0.55 + (elapsed/60.0)*0.08*todoGrowthFactor()
	if f > 1.80 {
		f = 1.80
	}
	return f
}

// todoSizeFactor 计算金币随时间轻微变大的倍率（毫秒级平滑连续生长，封顶 1.35×）。
func todoSizeFactor(it *TodoItem, now time.Time) float64 {
	if it == nil || it.Done || !isTodoEscalateOn(it) {
		return 1.0
	}
	elapsed := float64(now.UnixMilli()-it.AddedAt*1000) / 1000.0
	if it.AddedAt <= 0 || elapsed <= 0 {
		return 1.0
	}
	s := 1.0 + (elapsed/60.0)*0.025*todoGrowthFactor()
	if s > 1.35 {
		s = 1.35
	}
	return s
}

func todoCycleParams(prio int) (periodMs, hopMs float64) {
	spd := animSpeedFactor()
	if prio == 1 {
		return 1550.0 / spd, 520.0 / spd
	} else if prio == 2 {
		return 1950.0 / spd, 520.0 / spd
	}
	return 2350.0 / spd, 520.0 / spd
}

// todoCoinGap 返回图标顶边与悬空问号方块底边之间的清晰间距。
func todoCoinGap() float64 {
	return float64(sc(16))
}

// marioCollisionState 精确解算「图标起跳 → 撞到方块 → 图标回落 & 方块独立弹起 → 金币蹦出」的物理相位：
//   - t = 0..170ms   : 图标加速起跳至 gap 高度（正好撞击方块底边），方块静止，金币隐藏在方块内
//   - t = 170..340ms : 图标自然下落回底座；方块受撞独立向上弹起再落回；金币开始向上高速蹦出
//   - t = 340..820ms : 金币沿抛物线飞到高点并 3D 翻面旋转闪光后落回方块
func marioCollisionState(it *TodoItem, now time.Time) (iconLift, blockLift, coinLift, coinFlipCos float64, coinVisible bool) {
	if it == nil || it.Priority <= 0 || it.Done {
		return 0, 0, 0, 1.0, false
	}
	gap := todoCoinGap()
	periodMs, _ := todoCycleParams(it.Priority)
	spd := animSpeedFactor()
	ms := float64(now.UnixMilli() % int64(periodMs))

	hitMs := 170.0 / spd
	fallMs := 350.0 / spd
	blockDur := 190.0 / spd
	coinStart := hitMs
	coinDur := 640.0 / spd

	// 1. 图标先起跳撞击方块，再落回原位
	switch {
	case ms < hitMs:
		// 起跳冲刺（加速撞向方块）
		p := ms / hitMs
		iconLift = gap * (1.0 - (1.0-p)*(1.0-p))
	case ms < fallMs:
		// 撞完回落
		p := (ms - hitMs) / (fallMs - hitMs)
		iconLift = gap * (1.0 - p*p)
	default:
		iconLift = 0
	}

	// 2. 问号方块只有被撞到的那一瞬间才独立向上弹起并落回！
	if ms >= hitMs && ms < hitMs+blockDur {
		p := (ms - hitMs) / blockDur
		blockLift = math.Sin(math.Pi*p) * float64(sc(9))
	}

	// 3. 金币在撞击后从方块正上方弹出抛物线并 3D 翻面
	if ms >= coinStart && ms < coinStart+coinDur {
		p := (ms - coinStart) / coinDur
		basePx := todoMaxBouncePx(todoBounceHeightMode()) * float64(sc(100)) / 100.0
		amp := basePx * todoEscalationFactor(it, now)
		if amp < float64(sc(14)) {
			amp = float64(sc(14))
		}
		coinLift = math.Sin(math.Pi*p) * amp
		// 空中快速旋转 1.5 圈，落地前后恢复正面清晰展示数字
		coinFlipCos = math.Cos(p * math.Pi * 3.0)
		coinVisible = true
	}
	return
}

// todoBounceOffset 保留给单元测试与高度查询（返回金币在抛物线顶峰或当前时刻的弹跳偏移）。
func todoBounceOffset(path string, now time.Time) float64 {
	it := getTodo(path)
	if it == nil || it.Priority <= 0 || it.Done {
		return 0
	}
	_, _, coinLift, _, _ := marioCollisionState(it, now)
	return coinLift
}

// todoIconJumpOffset 返回马里奥撞方块模式中图标本体的独立起跳距离（仅 coin 样式跳起撞击）。
func todoIconJumpOffset(path string, now time.Time) float64 {
	it := getTodo(path)
	if it == nil || it.Priority <= 0 || it.Done || itemTodoStyle(it) != "coin" {
		return 0
	}
	iconLift, _, _, _, _ := marioCollisionState(it, now)
	return iconLift
}

func isTodoQuick(path string) bool {
	it := getTodo(path)
	return it != nil && it.Priority > 0
}

// todoQuickCount 返回当前 Dock 快捷栏中已标记为待办的项目数。
// 通过 sortQuickTodosFirst 保证所有待办项始终稳定聚集在 quickItems 最前段，
// 从而在 Dock 上形成清晰的「叠放 | 待办 | 快捷应用」三区结构。
func todoQuickCount() int {
	n := 0
	for _, qi := range quickItems {
		if isTodoQuick(qi.Path) {
			n++
		}
	}
	return n
}

// sortQuickTodosFirst 将待办项稳定移到 quickItems 前段（保持各自内部相对顺序不变）。
func sortQuickTodosFirst() {
	if len(quickItems) <= 1 {
		return
	}
	todos := make([]StackItem, 0, len(quickItems))
	apps := make([]StackItem, 0, len(quickItems))
	for _, qi := range quickItems {
		if isTodoQuick(qi.Path) {
			todos = append(todos, qi)
		} else {
			apps = append(apps, qi)
		}
	}
	copy(quickItems, todos)
	copy(quickItems[len(todos):], apps)
}

func hasActiveTodoBounce() bool {
	if cfg == nil || len(cfg.Todos) == 0 {
		return false
	}
	for _, qi := range quickItems {
		if it := getTodo(qi.Path); it != nil && it.Priority > 0 && !it.Done {
			return true
		}
	}
	return false
}

func hasTodoStyleActive(style string) bool {
	for _, qi := range quickItems {
		if it := getTodo(qi.Path); it != nil && it.Priority > 0 && !it.Done && itemTodoStyle(it) == style {
			return true
		}
	}
	return false
}

func setQuickTodo(path string, prio int) {
	if cfg == nil || path == "" || prio <= 0 {
		return
	}
	if cfg.Todos == nil {
		cfg.Todos = map[string]*TodoItem{}
	}
	k := todoKey(path)
	var esc *bool
	style := todoStyleMode()
	if old := cfg.Todos[k]; old != nil {
		esc = old.Escalate
		if old.Style == "coin" || old.Style == "vine" {
			style = old.Style
		}
	}
	cfg.Todos[k] = &TodoItem{
		Priority: prio,
		Done:     false,
		AddedAt:  time.Now().Unix(),
		Escalate: esc,
		Style:    style,
	}
	sortQuickTodosFirst()
	saveConfig()
	syncTodoTimer()
	if panelHwnd != 0 {
		updatePanel()
		return
	}
	renderPanel()
}

func setQuickTodoStyle(path, style string) {
	it := getTodo(path)
	if it == nil || it.Priority <= 0 {
		return
	}
	it.Style = normalizeTodoStyle(style)
	saveConfig()
	syncTodoTimer()
	if panelHwnd != 0 {
		updatePanel()
		return
	}
	renderPanel()
}

func toggleQuickTodoDone(path string) {
	it := getTodo(path)
	if it == nil || it.Priority <= 0 {
		return
	}
	it.Done = !it.Done
	if !it.Done {
		it.AddedAt = time.Now().Unix()
	}
	saveConfig()
	syncTodoTimer()
	renderPanel()
}

func toggleQuickTodoEscalate(path string) {
	it := getTodo(path)
	if it == nil || it.Priority <= 0 {
		return
	}
	next := !isTodoEscalateOn(it)
	it.Escalate = boolPtr(next)
	saveConfig()
	syncTodoTimer()
	renderPanel()
}

func clearQuickTodo(path string) {
	if cfg == nil || cfg.Todos == nil || path == "" {
		return
	}
	delete(cfg.Todos, todoKey(path))
	sortQuickTodosFirst()
	saveConfig()
	syncTodoTimer()
	if panelHwnd != 0 {
		updatePanel()
		return
	}
	renderPanel()
}

func setTodoStyle(mode string) {
	mode = normalizeTodoStyle(mode)
	if cfg == nil || todoStyleMode() == mode {
		return
	}
	cfg.TodoStyle = mode
	saveConfig()
	syncTodoTimer()
	if panelHwnd != 0 {
		updatePanel()
	}
	if settingsVisible {
		renderSettings()
	}
}

func setTodoBounceHeight(mode string) {
	mode = normalizeTodoBounceHeight(mode)
	if cfg == nil || todoBounceHeightMode() == mode {
		return
	}
	cfg.TodoBounceHeight = mode
	panelGlassBuf = nil
	saveConfig()
	syncTodoTimer()
	if panelHwnd != 0 {
		updatePanel()
	}
	if settingsVisible {
		renderSettings()
	}
}

func setTodoEscalate(on bool) {
	if cfg == nil {
		return
	}
	cfg.TodoEscalate = boolPtr(on)
	saveConfig()
	syncTodoTimer()
	renderPanel()
	if settingsVisible {
		renderSettings()
	}
}

func syncTodoTimer() {
	if hasActiveTodoBounce() && !panelCollapsed && !panelDragging && quickReorderIdx < 0 {
		startPanelAnim()
	}
	syncVineBorder()
}

func todoPriorityColors(prio int, done bool) (fill, rim uint32) {
	if done {
		return argb(255, 34, 197, 94), argb(255, 17, 24, 39) // 已完成翠绿 + 清晰黑框
	}
	switch prio {
	case 1:
		return argb(255, 255, 225, 40), argb(255, 17, 17, 17) // P1 纯明黄 + 经典粗黑框（复刻参考图）
	case 2:
		return argb(255, 255, 184, 48), argb(255, 17, 17, 17) // P2 暖橙黄 + 粗黑框
	default:
		return argb(255, 241, 245, 249), argb(255, 17, 17, 17) // P3+ 银白 + 粗黑框
	}
}

// drawOutlinedText 在 8 个方向绘制锐利纯黑描边，再居中绘制明亮主色文字（复刻参考图里的粗黑边白问号/数字）。
func drawOutlinedText(cv *Canvas, text string, x0, y0, x1, y1 int32, font uintptr, fillCol, outlineCol uint32, off int32) {
	for dx := -off; dx <= off; dx++ {
		for dy := -off; dy <= off; dy++ {
			if dx == 0 && dy == 0 {
				continue
			}
			cv.drawText(text, x0+dx, y0+dy, x1+dx, y1+dy, font, outlineCol, 0, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		}
	}
	cv.drawText(text, x0, y0, x1, y1, font, fillCol, 0, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}

// drawTodoBadge 根据该待办项自身的样式（每项可独立二选一）绘制提醒效果。
// baseIX / baseIY 是图标静止（未起跳）时的左上角坐标，横排向上、竖排向屏幕内侧（左/右）水平展开。
func drawTodoBadge(cv *Canvas, path string, baseIX, baseIY, cs float64) {
	it := getTodo(path)
	if it == nil || it.Priority <= 0 {
		return
	}
	if !isHorizontal() {
		dir := vertTodoDir()
		if itemTodoStyle(it) == "vine" {
			drawMarioVineTodoVert(cv, it, baseIX, baseIY, cs, dir)
			return
		}
		drawMarioCoinTodoVert(cv, it, baseIX, baseIY, cs, dir)
		return
	}
	if itemTodoStyle(it) == "vine" {
		drawMarioVineTodo(cv, it, baseIX, baseIY, cs)
		return
	}
	drawMarioCoinTodo(cv, it, baseIX, baseIY, cs)
}

// vertTodoDir 实时根据当前 Dock 窗口中心相对所在屏幕工作区中心的位置决定水平展开方向：
// 靠右半屏返回 -1（向左展开），靠左半屏返回 +1（向右展开）；直接拖动立即生效，无需收起再展开！
func vertTodoDir() float64 {
	if panelHwnd != 0 && !panelCollapsed {
		ew, eh := panelExpandedSize()
		cx := panelPosX + ew/2
		cy := panelPosY + eh/2
		wa := workAreaAt(cx, cy)
		if cx < (wa.Left+wa.Right)/2 {
			return 1.0
		}
		return -1.0
	}
	if panelEdgeSide == 1 {
		return 1.0
	}
	return -1.0
}

// drawQuestionBlockVert 竖排模式下与图标等高的竖长明黄黑框「?」方块。
func drawQuestionBlockVert(cv *Canvas, edgeX, cy, cs, dir float64, done bool) (outerX float64) {
	blockW := math.Max(float64(sc(22)), cs*0.62)
	blockH := cs
	var bx0, bx1 float64
	if dir < 0 {
		bx1 = edgeX
		bx0 = bx1 - blockW
		outerX = bx0
	} else {
		bx0 = edgeX
		bx1 = bx0 + blockW
		outerX = bx1
	}
	by0 := cy - blockH*0.5
	by1 := cy + blockH*0.5
	r := float64(sc(3))
	black := argb(255, 17, 17, 17)
	border := math.Max(1.6, float64(sc(100))*0.018)

	if done {
		cv.fillRound(bx0, by0, bx1, by1, r, argb(255, 34, 197, 94))
		cv.strokeRound(bx0+border*0.5, by0+border*0.5, bx1-border*0.5, by1-border*0.5, r, border, black)
		drawOutlinedText(cv, "✓", int32(math.Round(bx0)), int32(math.Round(by0)), int32(math.Round(bx1)), int32(math.Round(by1)), fontLabel, colTextWhite, black, 1)
		return
	}

	cv.fillRound(bx0, by0, bx1, by1, r, argb(255, 255, 225, 40))
	cv.strokeRound(bx0+border*0.5, by0+border*0.5, bx1-border*0.5, by1-border*0.5, r, border, black)
	riv := math.Max(1.1, float64(sc(100))*0.012)
	for _, pt := range [][2]float64{
		{bx0 + 4.8, by0 + 4.8}, {bx1 - 4.8, by0 + 4.8},
		{bx0 + 4.8, by1 - 4.8}, {bx1 - 4.8, by1 - 4.8},
	} {
		cv.fillCircle(pt[0], pt[1], riv, black)
	}
	ix0, iy0, ix1, iy1 := int32(math.Round(bx0)), int32(math.Round(by0)), int32(math.Round(bx1)), int32(math.Round(by1))
	drawOutlinedText(cv, "?", ix0, iy0, ix1, iy1, fontTitle, colTextWhite, black, 1)
	return
}

// drawMarioCoinTodoVert 竖排模式分离式撞方块：方块悬于图标左/右侧（等高竖长），金币水平向外弹出翻面。
func drawMarioCoinTodoVert(cv *Canvas, it *TodoItem, baseIX, baseIY, cs, dir float64) {
	now := time.Now()
	cy := baseIY + cs*0.5
	gap := todoCoinGap()
	_, blockLift, coinLift, coinFlipCos, coinVisible := marioCollisionState(it, now)
	if panelDragging || quickReorderIdx >= 0 {
		blockLift = 0
		coinVisible = false
	}

	var edgeX float64
	if dir < 0 {
		edgeX = baseIX - gap - blockLift
	} else {
		edgeX = baseIX + cs + gap + blockLift
	}
	outerX := drawQuestionBlockVert(cv, edgeX, cy, cs, dir, it.Done)
	if it.Done {
		return
	}

	szScale := todoSizeFactor(it, now)
	halfH := float64(sc(10)) * szScale
	var coinCX float64
	if coinVisible {
		coinCX = outerX + dir*(halfH+float64(sc(2))+coinLift)
		drawCoinDisc(cv, coinCX, cy, halfH, coinFlipCos, it.Priority, false)
	} else {
		coinCX = outerX + dir*(halfH+float64(sc(4)))
		drawCoinDisc(cv, coinCX, cy, halfH, 1.0, it.Priority, false)
	}
}

// drawMarioVineTodoVert 竖排模式攀天藤：从图标左/右侧水平向外生长摇曳并托起金币。
func drawMarioVineTodoVert(cv *Canvas, it *TodoItem, baseIX, baseIY, cs, dir float64) {
	now := time.Now()
	cy := baseIY + cs*0.5
	baseX := baseIX - float64(sc(1))
	if dir > 0 {
		baseX = baseIX + cs + float64(sc(1))
	}

	if it.Done {
		drawCoinDisc(cv, baseX+dir*float64(sc(10)), cy, float64(sc(10)), 1.0, it.Priority, true)
		return
	}

	esc := todoEscalationFactor(it, now)
	s := float64(sc(100)) / 100.0
	vineLen := todoCurrentVineLen(it, now)
	if vineLen > float64(sc(220)) {
		vineLen = float64(sc(220))
	}
	baseR := (1.50 + (esc-0.55)*0.88) * s
	if baseR > 2.60*s {
		baseR = 2.60 * s
	}

	stemEdge := argb(255, 15, 68, 35)
	stemFill := argb(255, 22, 163, 74)
	stemHi := argb(235, 134, 239, 172)
	swayPhase := float64(now.UnixMilli()) * 0.0034 * animSpeedFactor()
	steps := int(vineLen * 1.5)
	if steps < 28 {
		steps = 28
	}

	var topX, topY float64
	for pass := 0; pass < 3; pass++ {
		for i := 0; i <= steps; i++ {
			t := float64(i) / float64(steps)
			x := baseX + dir*t*vineLen
			y := cy + math.Sin(t*math.Pi*2.0+swayPhase)*(5.0*s*t)
			r := baseR * (1.0 - 0.34*t)
			if r < 1.0*s {
				r = 1.0 * s
			}
			switch pass {
			case 0:
				cv.fillCircle(x, y, r+0.8*s, stemEdge)
			case 1:
				cv.fillCircle(x, y, r, stemFill)
			case 2:
				cv.fillCircle(x, y-r*0.26, r*0.30, stemHi)
			}
			if pass == 1 && i == steps {
				topX, topY = x, y
			}
		}
	}

	szScale := todoSizeFactor(it, now)
	halfH := float64(sc(10)) * szScale
	cupH := 6.6 * s
	cv.fillRound(topX-2.8*s, topY-cupH, topX+2.0*s, topY+cupH, 2.2*s, stemEdge)
	cv.fillRound(topX-2.0*s, topY-cupH+0.9, topX+1.2*s, topY+cupH-0.9, 1.6*s, argb(255, 34, 197, 94))
	drawCoinDisc(cv, topX+dir*(halfH*0.95+1.0*s), topY, halfH, 1.0, it.Priority, false)
}

// drawQuestionBlock 复刻参考图正面风格：干净纯明黄方形块 + 粗实纯黑描边 + 四角小黑点 + 粗黑边纯白「?」。
// 宽度刚好等于图标宽度 cs。
func drawQuestionBlock(cv *Canvas, cx, blockBotY, cs float64, done bool) (bx0, by0, bx1, by1 float64) {
	blockW := cs
	blockH := math.Max(float64(sc(22)), cs*0.62)
	bx0 = cx - blockW*0.5
	bx1 = cx + blockW*0.5
	by1 = blockBotY
	by0 = by1 - blockH
	r := float64(sc(3))
	black := argb(255, 17, 17, 17)
	border := math.Max(1.6, float64(sc(100))*0.018)

	if done {
		cv.fillRound(bx0, by0, bx1, by1, r, argb(255, 34, 197, 94))
		cv.strokeRound(bx0+border*0.5, by0+border*0.5, bx1-border*0.5, by1-border*0.5, r, border, black)
		drawOutlinedText(cv, "✓", int32(math.Round(bx0)), int32(math.Round(by0)), int32(math.Round(bx1)), int32(math.Round(by1)), fontLabel, colTextWhite, black, 1)
		return
	}

	// 纯净明黄面板 + 粗实纯黑描边（零浑浊渐变，像官方卡通贴纸一样利落）
	cv.fillRound(bx0, by0, bx1, by1, r, argb(255, 255, 225, 40))
	cv.strokeRound(bx0+border*0.5, by0+border*0.5, bx1-border*0.5, by1-border*0.5, r, border, black)

	// 四角干净小黑点铆钉
	riv := math.Max(1.1, float64(sc(100))*0.012)
	for _, pt := range [][2]float64{
		{bx0 + 4.8, by0 + 4.8}, {bx1 - 4.8, by0 + 4.8},
		{bx0 + 4.8, by1 - 4.8}, {bx1 - 4.8, by1 - 4.8},
	} {
		cv.fillCircle(pt[0], pt[1], riv, black)
	}

	// 居中带清晰纯黑描边的纯白色粗体「?」
	ix0, iy0, ix1, iy1 := int32(math.Round(bx0)), int32(math.Round(by0)), int32(math.Round(bx1)), int32(math.Round(by1))
	drawOutlinedText(cv, "?", ix0, iy0, ix1, iy1, fontTitle, colTextWhite, black, 1)
	return
}

// drawCoinDisc 复刻参考图正面金币：干净明黄圆盘 + 粗实纯黑外框 + 立体黑边翻面 + 经典竖槽「1」/黑框数字。
func drawCoinDisc(cv *Canvas, cx, cy, halfH, flipCos float64, prio int, done bool) {
	fill, black := todoPriorityColors(prio, done)
	absCos := math.Abs(flipCos)
	halfW := halfH * math.Max(0.24, absCos)
	rad := math.Min(halfW, halfH)
	border := math.Max(1.6, float64(sc(100))*0.018)

	// 翻面时的窄侧边厚度（纯黑描边）
	thick := 2.2 * (1.0 - absCos*0.7)
	if flipCos < 0 {
		thick = -thick
	}
	x0, y0, x1, y1 := cx-halfW, cy-halfH, cx+halfW, cy+halfH
	if math.Abs(thick) > 0.4 {
		cv.fillRound(x0+thick, y0, x1+thick, y1, rad, black)
	}
	cv.fillRound(x0, y0, x1, y1, rad, fill)
	cv.strokeRound(x0+border*0.5, y0+border*0.5, x1-border*0.5, y1-border*0.5, rad, border, black)

	if halfW > float64(sc(5)) {
		if done {
			drawOutlinedText(cv, "✓", int32(math.Round(x0)), int32(math.Round(y0)), int32(math.Round(x1)), int32(math.Round(y1)), fontBadge, colTextWhite, black, 1)
			return
		}
		if prio == 1 && halfW > float64(sc(7)) {
			// P1 正面复刻参考图经典竖长圆角黑框金槽「1」，干净又很有马里奥味道
			slotW := math.Max(2.8, halfW*0.30)
			slotH := halfH * 0.56
			sx0, sy0, sx1, sy1 := cx-slotW*0.5, cy-slotH, cx+slotW*0.5, cy+slotH
			cv.fillRound(sx0, sy0, sx1, sy1, slotW*0.5, fill)
			cv.strokeRound(sx0, sy0, sx1, sy1, slotW*0.5, math.Max(1.2, border*0.75), black)
			return
		}
		label := fmt.Sprintf("%d", prio)
		drawOutlinedText(cv, label, int32(math.Round(x0)), int32(math.Round(y0)), int32(math.Round(x1)), int32(math.Round(y1)), fontBadge, colTextWhite, black, 1)
	}
}

// drawMarioCoinTodo 绘制分离式马里奥撞方块：
//   - 悬空问号方块与静止图标顶边保持清晰间距 todoCoinGap()；
//   - 动画顺序：图标先跳起撞方块 → 方块独立弹起再落回 → 正上方弹出 3D 翻面金币。
func drawMarioCoinTodo(cv *Canvas, it *TodoItem, ix, baseIY, cs float64) {
	now := time.Now()
	cx := ix + cs*0.5
	gap := todoCoinGap()
	_, blockLift, coinLift, coinFlipCos, coinVisible := marioCollisionState(it, now)
	if panelDragging || quickReorderIdx >= 0 {
		blockLift = 0
		coinVisible = false
	}

	// 悬空问号方块的底边位置（与静止图标之间始终有一段明显空隙！）
	blockBotY := baseIY - gap - blockLift
	_, blockTopY, _, _ := drawQuestionBlock(cv, cx, blockBotY, cs, it.Done)
	if it.Done {
		return
	}

	// 金币平时安静露在方块正上方一点点方便一眼认出优先级；撞击瞬间高高弹出并 3D 翻面！
	szScale := todoSizeFactor(it, now)
	halfH := float64(sc(10)) * szScale
	if coinVisible {
		coinCY := blockTopY - halfH - float64(sc(2)) - coinLift
		drawCoinDisc(cv, cx, coinCY, halfH, coinFlipCos, it.Priority, false)
	} else {
		// 静止待命态：金币稳稳浮在问号方块正上方，清楚显示优先级数字 1/2/3
		coinCY := blockTopY - halfH - float64(sc(4))
		drawCoinDisc(cv, cx, coinCY, halfH, 1.0, it.Priority, false)
	}
}

// drawLeafShape 绘制带清晰深绿外框与亮绿高光面的舒展水滴嫩叶。
func drawLeafShape(cv *Canvas, ox, oy, dir, length, width float64, edgeCol, fillCol, hiCol uint32) {
	ang := -0.52
	if dir < 0 {
		ang = math.Pi + 0.52
	}
	cosA, sinA := math.Cos(ang), math.Sin(ang)
	nx, ny := -sinA, cosA
	steps := 12

	// 1. 清晰深绿外轮廓
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		w := math.Sin(math.Pow(t, 0.78)*math.Pi) * width
		r := w*0.5 + 0.9
		if r < 0.8 {
			r = 0.8
		}
		cv.fillCircle(ox+cosA*t*length, oy+sinA*t*length, r, edgeCol)
	}
	// 2. 饱满翡翠绿叶肉
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		w := math.Sin(math.Pow(t, 0.78)*math.Pi) * width
		r := w * 0.5
		if r < 0.5 {
			r = 0.5
		}
		cv.fillCircle(ox+cosA*t*length, oy+sinA*t*length, r, fillCol)
	}
	// 3. 上半叶面柔和亮绿高光（立刻有立体透光感）
	for i := 2; i <= 8; i++ {
		t := float64(i) / float64(steps)
		px := ox + cosA*t*length + nx*width*0.14
		py := oy + sinA*t*length + ny*width*0.14
		cv.fillCircle(px, py, width*0.12, hiCol)
	}
}

// drawTinySparkle 绘制灵动的四角小星芒（呼吸闪烁，给藤蔓注入生命力）。
func drawTinySparkle(cv *Canvas, cx, cy, r float64, col uint32) {
	if r < 0.8 {
		return
	}
	cv.fillRound(cx-r, cy-0.65, cx+r, cy+0.65, 0.65, col)
	cv.fillRound(cx-0.65, cy-r, cx+0.65, cy+r, 0.65, col)
	cv.fillCircle(cx, cy, r*0.36, argb(255, 255, 255, 255))
}

// drawMarioVineTodo 精致卡通翠绿「攀天藤」：
//   - 根部小草丛自然承接图标；
//   - 清晰深绿轮廓 + 饱满翡翠绿光滑曲线藤茎（苗条优雅，随时间渐高微粗并有临界上限）；
//   - 左右舒展透光嫩叶 + 顶端小花萼托盘稳托明黄黑框金币 + 周围轻柔闪烁小星芒。
func drawMarioVineTodo(cv *Canvas, it *TodoItem, ix, baseIY, cs float64) {
	now := time.Now()
	cx := ix + cs*0.5
	baseY := baseIY - float64(sc(1))

	if it.Done {
		drawCoinDisc(cv, cx, baseY-float64(sc(10)), float64(sc(10)), 1.0, it.Priority, true)
		return
	}

	esc := todoEscalationFactor(it, now) // 0.55 ~ 1.80
	s := float64(sc(100)) / 100.0
	vineLen := todoCurrentVineLen(it, now)

	// 苗条曲线藤茎：基础 1.5px，随时间微微变粗，封顶 2.6px
	baseR := (1.50 + (esc-0.55)*0.88) * s
	if baseR > 2.60*s {
		baseR = 2.60 * s
	}

	stemEdge := argb(255, 15, 68, 35)
	stemFill := argb(255, 22, 163, 74)
	stemHi := argb(235, 134, 239, 172)
	leafEdge := argb(255, 15, 68, 35)
	leafFill := argb(255, 34, 197, 94)
	leafHi := argb(225, 187, 247, 208)

	swayPhase := float64(now.UnixMilli()) * 0.0034 * animSpeedFactor()
	steps := int(vineLen * 1.6)
	if steps < 32 {
		steps = 32
	}

	// 1. 沿茎干左右交替斜伸的透光嫩绿尖叶（藤蔓越长，叶片越多越壮观！）
	leafCount := int(vineLen / (18.0 * s))
	if leafCount < 3 {
		leafCount = 3
	} else if leafCount > 10 {
		leafCount = 10
	}
	for k := 0; k < leafCount; k++ {
		t := 0.18 + float64(k)*(0.62/float64(leafCount))
		if t > 0.80 {
			break
		}
		y := baseY - t*vineLen
		x := cx + math.Sin(t*math.Pi*2.0+swayPhase)*(5.4*s*t)
		dir := 1.0
		if k%2 == 1 {
			dir = -1.0
		}
		lScale := 0.90 + 0.25*(1.0-t)
		drawLeafShape(cv, x+dir*baseR*0.4, y, dir, 11.2*s*lScale, 5.4*s*lScale, leafEdge, leafFill, leafHi)
	}

	// 2. 光滑连续翠绿藤茎（先深绿描边，再饱满翡翠绿，再纤细高光）
	var topX, topY float64
	for pass := 0; pass < 3; pass++ {
		for i := 0; i <= steps; i++ {
			t := float64(i) / float64(steps)
			y := baseY - t*vineLen
			x := cx + math.Sin(t*math.Pi*2.0+swayPhase)*(5.4*s*t)
			r := baseR * (1.0 - 0.34*t)
			if r < 1.0*s {
				r = 1.0 * s
			}
			switch pass {
			case 0:
				cv.fillCircle(x, y, r+0.8*s, stemEdge)
			case 1:
				cv.fillCircle(x, y, r, stemFill)
			case 2:
				cv.fillCircle(x-r*0.26, y, r*0.30, stemHi)
			}
			if pass == 1 && i == steps {
				topX, topY = x, y
			}
		}
	}

	// 3. 根部贴合图标的小草丛 + 嫩芽（给藤蔓稳稳的生长根基）
	drawLeafShape(cv, cx-0.8*s, baseY-0.5*s, -1, 8.2*s, 4.2*s, leafEdge, leafFill, leafHi)
	drawLeafShape(cv, cx+0.8*s, baseY-0.5*s, 1, 8.2*s, 4.2*s, leafEdge, leafFill, leafHi)
	cv.fillRound(cx-7.5*s, baseY-2.2*s, cx+7.5*s, baseY+1.4*s, 1.8*s, stemEdge)
	cv.fillRound(cx-6.5*s, baseY-1.4*s, cx+6.5*s, baseY+0.6*s, 1.4*s, stemFill)

	// 4. 顶端小花萼托盘，把金币与藤蔓自然无缝接在一起
	szScale := todoSizeFactor(it, now)
	halfH := float64(sc(10)) * szScale
	cupW := 6.6 * s
	cv.fillRound(topX-cupW, topY-2.8*s, topX+cupW, topY+1.8*s, 2.2*s, stemEdge)
	cv.fillRound(topX-cupW+0.9, topY-2.0*s, topX+cupW-0.9, topY+1.0*s, 1.6*s, leafFill)
	drawCoinDisc(cv, topX, topY-halfH*0.95-1.0*s, halfH, 1.0, it.Priority, false)

	// 5. 周围轻柔闪烁的 2 颗小星芒（画龙点睛，瞬间灵动！）
	ms := float64(now.UnixMilli())
	sp1 := 0.55 + 0.45*math.Sin(ms*0.0065)
	sp2 := 0.55 + 0.45*math.Sin(ms*0.0055+2.1)
	drawTinySparkle(cv, topX-halfH-4.2*s, topY-halfH-2.0*s, 2.8*s*sp1, argb(byte(215*sp1), 254, 240, 138))
	drawTinySparkle(cv, topX+halfH+3.8*s, topY-halfH+4.5*s, 2.2*s*sp2, argb(byte(205*sp2), 255, 255, 255))
}
