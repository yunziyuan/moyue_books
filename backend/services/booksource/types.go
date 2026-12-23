// Package booksource 实现公开书源协议适配：OPDS/OpenSearch、古登堡计划、
// Internet Archive、arXiv、Open Library 以及用户自建 OPDS 书库。
// 所有网络请求由后端统一发起，前端无需处理跨域与凭据。
package booksource

import "strings"

// 书源类型常量
const (
	KindGutenberg   = "gutenberg"
	KindArchive     = "archive"
	KindArxiv       = "arxiv"
	KindOpenLibrary = "openlibrary"
	KindEtChest     = "etchest"
	KindOPDS        = "opds"
)

// BuiltinInfo 内置公开书源元信息
type BuiltinInfo struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	Kind           string `json:"kind"`
	Description     string `json:"description"`
	DefaultEnabled bool   `json:"default_enabled"`
	SupportsBrowse bool   `json:"supports_browse"`
	SupportsSearch bool   `json:"supports_search"`
	CanImport      bool   `json:"can_import"`
}

// Builtins 内置公开书源。默认仅勾选免登录、可直接下载且开放度高的两个源，
// 与 LightRead 的默认勾选策略一致。
var Builtins = []BuiltinInfo{
	{
		ID:             KindGutenberg,
		Name:           "古登堡计划",
		URL:            "https://www.gutenberg.org/ebooks.opds/",
		Kind:           KindGutenberg,
		Description:    "免费公版电子书，OPDS 目录，支持 EPUB / TXT 等格式",
		DefaultEnabled: true,
		SupportsBrowse: true,
		SupportsSearch: true,
		CanImport:      true,
	},
	{
		ID:             KindArchive,
		Name:           "Internet Archive",
		URL:            "https://archive.org",
		Kind:           KindArchive,
		Description:    "互联网档案开放文本馆藏，按下载量排序",
		DefaultEnabled: true,
		SupportsBrowse: false,
		SupportsSearch: true,
		CanImport:      true,
	},
	{
		ID:             KindArxiv,
		Name:           "arXiv 论文",
		URL:            "https://export.arxiv.org/api/query",
		Kind:           KindArxiv,
		Description:    "开放预印本论文，提供 PDF 下载",
		DefaultEnabled: false,
		SupportsBrowse: true,
		SupportsSearch: true,
		CanImport:      true,
	},
	{
		ID:             KindOpenLibrary,
		Name:           "Open Library",
		URL:            "https://openlibrary.org",
		Kind:           KindOpenLibrary,
		Description:    "开放书目检索，跳转官方站点阅读或借阅",
		DefaultEnabled: false,
		SupportsBrowse: false,
		SupportsSearch: true,
		CanImport:      false,
	},
	{
		ID:             KindEtChest,
		Name:           "电子书下载宝库",
		URL:            "https://jbiaojerry.github.io/ebook-treasure-chest/",
		Kind:           KindEtChest,
		Description:    "24,000+ 中文电子书书目索引（EPUB / MOBI / AZW3），跳转网盘下载页",
		DefaultEnabled: true,
		SupportsBrowse: false,
		SupportsSearch: true,
		CanImport:      false,
	},
}

// BuiltinByID 按 ID 查找内置书源
func BuiltinByID(id string) (BuiltinInfo, bool) {
	for _, b := range Builtins {
		if b.ID == id {
			return b, true
		}
	}
	return BuiltinInfo{}, false
}

// BuiltinHosts 返回内置公开书源允许的主机名集合
func BuiltinHosts() map[string]bool {
	hosts := map[string]bool{}
	for _, b := range Builtins {
		if h := hostOf(b.URL); h != "" {
			hosts[strings.ToLower(h)] = true
		}
	}
	// arXiv PDF 由 export.arxiv.org 提供；封面与原文也可能来自 arxiv.org
	hosts["arxiv.org"] = true
	hosts["export.arxiv.org"] = true
	return hosts
}

// SourceRef 统一书源描述（内置与用户自定义书源共用）
type SourceRef struct {
	ID       string
	Name     string
	URL      string
	Kind     string
	Username string
	Password string
}

// Auth 返回 HTTP Basic 凭据
func (s SourceRef) Auth() Auth { return Auth{Username: s.Username, Password: s.Password} }

// Acquisition 一个可下载的获取入口
type Acquisition struct {
	Href  string `json:"href"`
	Type  string `json:"type"`
	Label string `json:"label"` // EPUB / AZW3 / MOBI / PDF / TXT
}

// Publication 归一化后的单本出版物
type Publication struct {
	ID           string        `json:"id"`            // 稳定标识（如 IA identifier），供懒加载下载格式
	SourceID     string        `json:"source_id"`
	SourceName   string        `json:"source_name"`
	Title        string        `json:"title"`
	Author       string        `json:"author"`
	Summary      string        `json:"summary"`
	CoverURL     string        `json:"cover_url"`
	URL          string        `json:"url"`           // 官方书目页（不可直接下载时供外链打开）
	Access       string        `json:"access"`        // public / borrowable / printdisabled / no_ebook
	Acquisitions []Acquisition `json:"acquisitions"`
	Formats      []string      `json:"formats,omitempty"` // 仅展示用格式标签（外链型书源，无直链下载）
	CanImport    bool          `json:"can_import"`
}

// NavItem OPDS 目录导航项
type NavItem struct {
	Title   string `json:"title"`
	Href    string `json:"href"`
	Summary string `json:"summary,omitempty"`
}

// Page OPDS 目录页 / 搜索结果页
type Page struct {
	Title        string        `json:"title"`
	Navigation   []NavItem     `json:"navigation"`
	Publications []Publication `json:"publications"`
	Next         string        `json:"next,omitempty"`
	SearchURL    string        `json:"search_url,omitempty"`
	SourceID     string        `json:"source_id"`
}

// SourceResult 单个书源的搜索结果（单源失败被隔离，不影响其它书源）
type SourceResult struct {
	SourceID     string        `json:"source_id"`
	SourceName   string        `json:"source_name"`
	Kind         string        `json:"kind"`
	Publications []Publication `json:"publications"`
	Error        string        `json:"error,omitempty"`
}

// SearchResult 聚合搜索响应
type SearchResult struct {
	Query   string         `json:"query"`
	Sources []SourceResult `json:"sources"`
}

// SourceTestResult 书源连通性测试结果
type SourceTestResult struct {
	OK        bool   `json:"ok"`
	Title     string `json:"title,omitempty"`
	Searchable bool  `json:"searchable"`
	Error     string `json:"error,omitempty"`
}

// SupportedExts 可从公开书源下载并入库的格式（与 handlers.SupportedFormats 对齐）
var SupportedExts = map[string]bool{
	".epub": true, ".kepub": true, ".pdf": true, ".azw3": true, ".mobi": true,
	".txt": true,
}

// FormatRank 获取链接的格式优先级（EPUB 最友好，PDF/TXT 兜底）
var FormatRank = []string{"EPUB", "KEPUB", "AZW3", "MOBI", "PDF", "TXT"}

func formatRank(label string) int {
	for i, f := range FormatRank {
		if strings.EqualFold(label, f) {
			return i
		}
	}
	return len(FormatRank)
}
