package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	catApps    = "应用"
	catFolders = "文件夹"
	catOther   = "其他"
)

var appExts = map[string]bool{
	".lnk":       true,
	".url":       true,
	".appref-ms": true,
}

type Category struct {
	Name    string   `json:"name"`
	Enabled *bool    `json:"enabled,omitempty"`
	Exts    []string `json:"exts"`
}

func boolPtr(v bool) *bool { return &v }

func (c *Category) isEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

func (c *Category) setEnabled(v bool) {
	c.Enabled = boolPtr(v)
}

type SavedPos struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

type Config struct {
	Help             string               `json:"_说明"`
	AutoOrganize     bool                 `json:"autoOrganize"`
	ShowPanel        bool                 `json:"showPanel"`
	Theme            string               `json:"theme"`        // glass(毛玻璃) / clear(纯透明无框) / frosted(深色磨砂)
	GlassOpacity     int                  `json:"glassOpacity"` // 玻璃浓度 0~100（无级调节，0=最通透，100=最厚实）
	GlassBlur        int                  `json:"glassBlur"`    // 毛玻璃模糊度 0~100（无级调节，0=无虚化，100=深度柔焦模糊）
	Layout           string               `json:"layout"`       // vertical(竖排) / horizontal(横排)
	LabelMode        string               `json:"labelMode"`    // hover(悬停显示) / always(始终显示) / never(不显示)
	ViewMode         string               `json:"viewMode"`     // grid(图标视图) / list(列表视图)
	ClickMode        string               `json:"clickMode"`    // single(单击直接打开) / double(单击选中、双击打开)
	TaskbarMode      string               `json:"taskbarMode"`  // off(默认) / clear(透明) / blur(磨砂) / autohide(沉浸隐藏)
	AutoHide         bool                 `json:"autoHide"`     // 是否开启贴边自动收起
	Hotkey           bool                 `json:"hotkey"`       // 是否开启全局快捷键呼出 (Alt+`)
	SearchHotkey     *bool                `json:"searchHotkey,omitempty"`
	SortMode         string               `json:"sortMode"` // time(按时间) / name(按名称)
	Notify           bool                 `json:"notify"`
	DelaySeconds     int                  `json:"delaySeconds"`
	ArchiveFolder    string               `json:"archiveFolder"`
	OrganizeApps     bool                 `json:"organizeApps"`    // 是否收纳桌面应用快捷方式(.lnk/.url，含公用桌面)
	OrganizeFolders  bool                 `json:"organizeFolders"` // 是否收纳桌面普通文件夹
	OrganizeOther    bool                 `json:"organizeOther"`   // 是否收纳未匹配的其余散落文件(含无后缀文件)
	PanelPosSet      bool                 `json:"panelPosSet"`
	PanelX           int32                `json:"panelX"`
	PanelY           int32                `json:"panelY"`
	DisplayPos       map[string]SavedPos  `json:"displayPos,omitempty"` // 按显示器拓扑与分辨率自动记忆的 Dock 位置
	Initialized      bool                 `json:"initialized"`
	Categories       []Category           `json:"categories"`
	Pinned           []string             `json:"pinned"`
	QuickLaunch      []string             `json:"quickLaunch,omitempty"`      // 拖入/固定在叠放栏上的常用软件/文件快捷启动路径
	MappedDirs       []string             `json:"mappedDirs,omitempty"`       // 映射到叠放栏的硬盘任意目录（不搬动原文件）
	Todos            map[string]*TodoItem `json:"todos,omitempty"`            // Dock 待办提醒状态（key=小写路径）
	TodoStyle        string               `json:"todoStyle,omitempty"`        // 待办提醒风格：coin(撞方块蹦金币) / vine(攀天藤)
	TodoPosition     string               `json:"todoPosition,omitempty"`     // 待办区位置：left(最左侧) / center(中间) / right(最右侧)
	AnimSpeed        string               `json:"animSpeed,omitempty"`        // 动画速度：slow(慢) / normal(中) / fast(快)
	TodoGrowthSpeed  *int                 `json:"todoGrowthSpeed,omitempty"`  // 待办变大/变长速度 0~100（默认50）
	TodoGrowSeconds  int                  `json:"todoGrowSeconds,omitempty"`  // 攀天藤快速长满秒数：0=跟随成长滑块，10=10秒冲顶，30=30秒冲顶
	TodoBounceHeight string               `json:"todoBounceHeight,omitempty"` // 待办弹跳高度：low / medium / high
	TodoEscalate     *bool                `json:"todoEscalate,omitempty"`     // 未完成是否越弹越高（有临界上限）
}

const configHelp = "推荐直接使用右键菜单里的「收纳设置…」可视化勾选。layout 可选 vertical(竖排) / horizontal(横排)；" +
	"organizeApps/organizeFolders/organizeOther 控制是否收纳应用、文件夹和其余/无后缀文件；" +
	"categories 决定各类型开关与后缀；theme 可选 glass / clear / frosted；delaySeconds 是新文件在桌面停留秒数。"

var (
	cfg     *Config
	cfgPath string
)

func builtinCategories() []Category {
	return []Category{
		{Name: "文档", Enabled: boolPtr(true), Exts: []string{".doc", ".docx", ".pdf", ".txt", ".md", ".rtf", ".wps", ".odt", ".pages", ".epub"}},
		{Name: "表格", Enabled: boolPtr(true), Exts: []string{".xls", ".xlsx", ".xlsm", ".csv", ".et", ".ods", ".numbers"}},
		{Name: "演示", Enabled: boolPtr(true), Exts: []string{".ppt", ".pptx", ".pps", ".ppsx", ".dps", ".odp", ".key"}},
		{Name: "图片", Enabled: boolPtr(true), Exts: []string{".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".heic", ".heif", ".svg", ".tif", ".tiff", ".ico", ".psd"}},
		{Name: "视频", Enabled: boolPtr(true), Exts: []string{".mp4", ".mov", ".avi", ".mkv", ".wmv", ".flv", ".webm", ".m4v"}},
		{Name: "音频", Enabled: boolPtr(true), Exts: []string{".mp3", ".wav", ".flac", ".aac", ".m4a", ".ogg", ".wma"}},
		{Name: "压缩包", Enabled: boolPtr(true), Exts: []string{".zip", ".rar", ".7z", ".tar", ".gz", ".bz2", ".xz", ".iso"}},
		{Name: "安装包", Enabled: boolPtr(false), Exts: []string{".exe", ".msi", ".msix", ".bat", ".cmd", ".apk", ".dmg"}},
		{Name: "代码", Enabled: boolPtr(false), Exts: []string{".py", ".js", ".ts", ".tsx", ".jsx", ".go", ".java", ".c", ".cpp", ".h", ".cs", ".rs", ".html", ".css", ".json", ".yaml", ".yml", ".xml", ".sql", ".sh", ".ps1"}},
	}
}

func defaultConfig() *Config {
	return &Config{
		AutoOrganize:     true,
		ShowPanel:        true,
		Theme:            "glass",
		GlassOpacity:     22,
		GlassBlur:        45,
		Layout:           "horizontal",
		LabelMode:        "hover",
		ViewMode:         "grid",
		ClickMode:        "single",
		TaskbarMode:      "off",
		TodoStyle:        "coin",
		TodoPosition:     "center",
		AnimSpeed:        "fast",
		TodoBounceHeight: "medium",
		TodoEscalate:     boolPtr(true),
		AutoHide:         false,
		Hotkey:           true,
		SearchHotkey:     boolPtr(true),
		SortMode:         "time",
		Notify:           true,
		DelaySeconds:     5,
		ArchiveFolder:    "桌面收纳",
		Categories:       builtinCategories(),
	}
}

// loadConfig 读取配置；若主配置意外损坏自动尝试从 .bak 备份恢复，绝不覆盖用户的损坏原件。
func loadConfig() bool {
	c := defaultConfig()
	data, err := os.ReadFile(cfgPath)
	if err == nil {
		data = []byte(strings.TrimPrefix(string(data), "\uFEFF")) // 兼容记事本带 BOM 保存
		if json.Unmarshal(data, c) != nil {
			// 主文件损坏时尝试从自动备份恢复
			if bak, berr := os.ReadFile(cfgPath + ".bak"); berr == nil {
				bak = []byte(strings.TrimPrefix(string(bak), "\uFEFF"))
				c = defaultConfig()
				if json.Unmarshal(bak, c) != nil {
					cfg = defaultConfig()
					return false
				}
			} else {
				cfg = defaultConfig()
				return false
			}
		}
		// 兼容旧配置：将新增的内置分类（如安装包、代码）默认以未勾选状态补充进去
		seen := map[string]bool{}
		for i := range c.Categories {
			seen[c.Categories[i].Name] = true
			if c.Categories[i].Enabled == nil {
				c.Categories[i].setEnabled(true)
			}
		}
		for _, bc := range builtinCategories() {
			if !seen[bc.Name] {
				bc.setEnabled(false)
				c.Categories = append(c.Categories, bc)
			}
		}
	}
	if c.ArchiveFolder == "" {
		c.ArchiveFolder = "桌面收纳"
	}
	if c.Theme != "glass" && c.Theme != "clear" && c.Theme != "frosted" {
		c.Theme = "glass"
	}
	if c.Layout != "vertical" && c.Layout != "horizontal" {
		c.Layout = "vertical"
	}
	if c.LabelMode != "hover" && c.LabelMode != "always" && c.LabelMode != "never" {
		c.LabelMode = "hover"
	}
	if c.ViewMode != "grid" && c.ViewMode != "list" {
		c.ViewMode = "grid"
	}
	if c.ClickMode != "single" && c.ClickMode != "double" {
		c.ClickMode = "single"
	}
	c.TaskbarMode = normalizeTaskbarMode(c.TaskbarMode)
	c.TodoStyle = normalizeTodoStyle(c.TodoStyle)
	c.TodoPosition = normalizeTodoPosition(c.TodoPosition)
	c.AnimSpeed = normalizeAnimSpeed(c.AnimSpeed)
	if c.TodoGrowthSpeed == nil {
		v := 50
		c.TodoGrowthSpeed = &v
	} else if *c.TodoGrowthSpeed < 0 {
		*c.TodoGrowthSpeed = 0
	} else if *c.TodoGrowthSpeed > 100 {
		*c.TodoGrowthSpeed = 100
	}
	c.TodoBounceHeight = normalizeTodoBounceHeight(c.TodoBounceHeight)
	if c.TodoEscalate == nil {
		c.TodoEscalate = boolPtr(true)
	}
	if c.SearchHotkey == nil {
		c.SearchHotkey = boolPtr(true)
	}
	if c.GlassOpacity < 0 {
		c.GlassOpacity = 0
	} else if c.GlassOpacity > 100 {
		c.GlassOpacity = 100
	}
	if c.GlassBlur < 0 {
		c.GlassBlur = 0
	} else if c.GlassBlur > 100 {
		c.GlassBlur = 100
	}
	if c.SortMode != "time" && c.SortMode != "name" {
		c.SortMode = "time"
	}
	if c.DelaySeconds < 0 {
		c.DelaySeconds = 0
	}
	cfg = c
	return true
}

// saveConfig 原子持久化配置：先刷盘写入 .tmp 再原子替换主文件，同时保留 .bak 容灾副本，防止异常断电丢配置。
func saveConfig() {
	cfg.Help = configHelp
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(cfgPath), 0o755)
	tmp := cfgPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if werr != nil || serr != nil || cerr != nil {
		_ = os.Remove(tmp)
		return
	}
	if prev, perr := os.ReadFile(cfgPath); perr == nil && len(prev) > 0 {
		_ = os.WriteFile(cfgPath+".bak", prev, 0o644)
	}
	if os.Rename(tmp, cfgPath) != nil {
		_ = os.WriteFile(cfgPath, data, 0o644)
		_ = os.Remove(tmp)
	}
}

func isListView() bool { return cfg != nil && cfg.ViewMode == "list" }

func isDoubleClickOpen() bool { return cfg != nil && cfg.ClickMode == "double" }

func searchHotkeyEnabled() bool {
	return cfg == nil || cfg.SearchHotkey == nil || *cfg.SearchHotkey
}

func saveCurrentDisplayPos(x, y int32) {
	if cfg == nil {
		return
	}
	cfg.PanelX, cfg.PanelY, cfg.PanelPosSet = x, y, true
	if cfg.DisplayPos == nil {
		cfg.DisplayPos = map[string]SavedPos{}
	}
	cfg.DisplayPos[displayTopologyKey()] = SavedPos{X: x, Y: y}
}

func loadCurrentDisplayPos() (int32, int32, bool) {
	if cfg == nil {
		return 0, 0, false
	}
	if cfg.DisplayPos != nil {
		if p, ok := cfg.DisplayPos[displayTopologyKey()]; ok {
			return p.X, p.Y, true
		}
	}
	if cfg.PanelPosSet {
		return cfg.PanelX, cfg.PanelY, true
	}
	return 0, 0, false
}

func (c *Config) extMap() map[string]string {
	m := map[string]string{}
	for _, cat := range c.Categories {
		if !cat.isEnabled() {
			continue
		}
		for _, e := range cat.Exts {
			e = strings.ToLower(strings.TrimSpace(e))
			if e == "" {
				continue
			}
			if !strings.HasPrefix(e, ".") {
				e = "." + e
			}
			if _, exists := m[e]; !exists {
				m[e] = cat.Name
			}
		}
	}
	return m
}

// isCategoryEnabled 检查指定叠放名当前是否处于启用收纳状态。
func (c *Config) isCategoryEnabled(name string) bool {
	switch name {
	case catApps:
		return c.OrganizeApps
	case catFolders:
		return c.OrganizeFolders
	case catOther:
		return c.OrganizeOther
	default:
		for i := range c.Categories {
			if c.Categories[i].Name == name {
				return c.Categories[i].isEnabled()
			}
		}
		return false
	}
}

// allStackNames 返回叠放栏的展示顺序：应用 → 文件夹 → 各文件类型 → 其他。
func (c *Config) allStackNames() []string {
	names := make([]string, 0, len(c.Categories)+3)
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	add(catApps)
	add(catFolders)
	for _, cat := range c.Categories {
		add(cat.Name)
	}
	add(catOther)
	return names
}

func pin(name string) {
	for _, p := range cfg.Pinned {
		if strings.EqualFold(p, name) {
			return
		}
	}
	cfg.Pinned = append(cfg.Pinned, name)
}
