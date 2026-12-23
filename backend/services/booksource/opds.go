package booksource

import (
	"context"
	"encoding/xml"
	"errors"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
)

type atomText struct {
	Value string
}

func (t *atomText) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var inner string
	if err := d.DecodeElement(&inner, &start); err != nil {
		return err
	}
	t.Value = cleanText(inner)
	return nil
}

type atomLink struct {
	Href  string `xml:"href,attr"`
	Rel   string `xml:"rel,attr"`
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
}

func (l atomLink) hasRel(rel string) bool {
	for _, r := range strings.Fields(l.Rel) {
		if strings.EqualFold(r, rel) {
			return true
		}
	}
	return false
}

func (l atomLink) relContains(substr string) bool {
	for _, r := range strings.Fields(l.Rel) {
		if strings.Contains(strings.ToLower(r), substr) {
			return true
		}
	}
	return false
}

type atomAuthor struct {
	Name atomText `xml:"name"`
}

type atomEntry struct {
	Title    atomText    `xml:"title"`
	Summary  atomText    `xml:"summary"`
	Content  atomText    `xml:"content"`
	ID       string      `xml:"id"`
	Updated  string      `xml:"updated"`
	Authors  []atomAuthor `xml:"author"`
	Links    []atomLink  `xml:"link"`
	Category []struct {
		Term string `xml:"term,attr"`
	} `xml:"category"`
}

type atomFeed struct {
	Title   atomText    `xml:"title"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

var (
	tagRE     = regexp.MustCompile(`<[^>]*>`)
	spaceRE   = regexp.MustCompile(`\s+`)
	queryVarRE = regexp.MustCompile(`\{searchTerms\??\}`)
)

func cleanText(s string) string {
	s = tagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(spaceRE.ReplaceAllString(s, " "))
}

var (
	mimeLabels = []struct {
		re    *regexp.Regexp
		label string
	}{
		{regexp.MustCompile(`epub\+zip|kepub`), "EPUB"},
		{regexp.MustCompile(`x-mobi8|mobi8-ebook|azw3`), "AZW3"},
		{regexp.MustCompile(`x-mobipocket|vnd\.amazon\.ebook|azw`), "MOBI"},
		{regexp.MustCompile(`/pdf\b|application/pdf`), "PDF"},
		{regexp.MustCompile(`text/plain`), "TXT"},
	}
	extLabels = map[string]string{
		".epub": "EPUB", ".kepub": "EPUB", ".azw3": "AZW3", ".azw": "MOBI",
		".mobi": "MOBI", ".pdf": "PDF", ".txt": "TXT",
	}
	genericMIME = regexp.MustCompile(`octet-stream|binary|zip$|download`)
)

// acquisitionLabel 根据 MIME 与 URL 后缀识别可阅读格式；不支持的格式返回空串。
// 与 LightRead 的约定一致：MIME 明确时以 MIME 为准，否则看扩展名。
func acquisitionLabel(mime, href string) string {
	mime = strings.TrimSpace(strings.ToLower(mime))
	rawPath := href
	if u, err := parseURLPath(href); err == nil {
		rawPath = u
	}
	ext := strings.ToLower(path.Ext(rawPath))
	if strings.Contains(mime, "vnd.amazon.ebook") && (ext == ".azw3" || ext == ".azw") {
		return extLabels[ext]
	}
	for _, m := range mimeLabels {
		if m.re.MatchString(mime) {
			return m.label
		}
	}
	if mime != "" && !genericMIME.MatchString(mime) {
		return ""
	}
	return extLabels[ext]
}

func parseURLPath(href string) (string, error) {
	u, err := url.Parse(href)
	if err != nil {
		return "", err
	}
	return u.Path, nil
}

// parseFeed 解析 OPDS 1.x Atom feed 为统一 Page
func parseFeed(data []byte, base, sourceID, sourceName string) (*Page, error) {
	var feed atomFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return nil, errors.New("invalid OPDS Atom feed")
	}
	page := &Page{
		Title:        feed.Title.Value,
		Navigation:   []NavItem{},
		Publications: []Publication{},
		SourceID:     sourceID,
	}
	if page.Title == "" {
		page.Title = sourceName
	}
	seenNav := map[string]bool{}
	seenPub := map[string]bool{}

	for _, entry := range feed.Entries {
		acqs := entryAcquisitions(entry.Links, base)
		if len(acqs) > 0 {
			key := entry.Title.Value + "|" + acqs[0].Href
			if seenPub[key] {
				continue
			}
			seenPub[key] = true
			summary := entry.Summary.Value
			if summary == "" {
				summary = entry.Content.Value
			}
			if len(summary) > 400 {
				summary = summary[:400]
			}
			authors := make([]string, 0, len(entry.Authors))
			for _, a := range entry.Authors {
				if n := a.Name.Value; n != "" {
					authors = append(authors, n)
				}
			}
			page.Publications = append(page.Publications, Publication{
				ID:           entry.ID,
				SourceID:     sourceID,
				SourceName:   sourceName,
				Title:        entry.Title.Value,
				Author:       strings.Join(authors, ", "),
				Summary:      summary,
				CoverURL:     entryCover(entry.Links, base),
				Acquisitions: acqs,
				CanImport:    true,
			})
			continue
		}
		href := ""
		for _, l := range entry.Links {
			if l.Href != "" && !l.relContains("acquisition") && !l.relContains("image") && !l.relContains("thumbnail") {
				href = resolveHref(base, l.Href)
				break
			}
		}
		if href == "" && looksLikeFeedURL(entry.ID) {
			href = entry.ID
		}
		if href != "" && !seenNav[href] {
			seenNav[href] = true
			navSummary := entry.Summary.Value
			if navSummary == "" {
				navSummary = entry.Content.Value
			}
			page.Navigation = append(page.Navigation, NavItem{
				Title:   entry.Title.Value,
				Href:    href,
				Summary: truncate(navSummary, 200),
			})
		}
	}

	for _, l := range feed.Links {
		if l.hasRel("next") && l.Href != "" {
			page.Next = resolveHref(base, l.Href)
		}
	}
	page.SearchURL = findSearchLink(feed.Links, base)
	return page, nil
}

func looksLikeFeedURL(s string) bool {
	return strings.Contains(s, "/opds") || strings.Contains(s, ".opds") || strings.Contains(s, "feed")
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func entryAcquisitions(links []atomLink, base string) []Acquisition {
	seen := map[string]bool{}
	list := []Acquisition{}
	for _, l := range links {
		if !l.relContains("acquisition") || l.Href == "" {
			continue
		}
		label := acquisitionLabel(l.Type, l.Href)
		if label == "" {
			continue
		}
		href := resolveHref(base, l.Href)
		if seen[href] {
			continue
		}
		seen[href] = true
		list = append(list, Acquisition{Href: href, Type: l.Type, Label: label})
	}
	return sortAcquisitions(list)
}

func entryCover(links []atomLink, base string) string {
	for _, l := range links {
		if l.Href != "" && (l.hasRel("http://opds-spec.org/image") || l.hasRel("cover")) {
			return resolveHref(base, l.Href)
		}
	}
	return ""
}

// sortAcquisitions 按格式友好度稳定排序
func sortAcquisitions(list []Acquisition) []Acquisition {
	out := make([]Acquisition, len(list))
	copy(out, list)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && formatRank(out[j].Label) < formatRank(out[j-1].Label); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// findSearchLink 从 feed 链接中发现搜索入口：直接模板优先，其次 OpenSearch 描述文档
func findSearchLink(links []atomLink, base string) string {
	candidates := []atomLink{}
	for _, l := range links {
		if l.Href != "" && l.hasRel("search") {
			candidates = append(candidates, l)
		}
	}
	for _, l := range candidates {
		if queryVarRE.MatchString(l.Href) {
			return resolveHref(base, l.Href)
		}
	}
	for _, l := range candidates {
		if strings.Contains(strings.ToLower(l.Type), "opensearchdescription") ||
			!strings.Contains(strings.ToLower(l.Type), "opds") && !strings.Contains(strings.ToLower(l.Type), "atom") {
			return resolveHref(base, l.Href)
		}
	}
	return ""
}

type openSearchURL struct {
	Type        string `xml:"type,attr"`
	Template    string `xml:"template,attr"`
	IndexOffset string `xml:"indexOffset,attr"`
	PageOffset  string `xml:"pageOffset,attr"`
}

type openSearchDescription struct {
	URLs []openSearchURL `xml:"Url"`
}

// discoverSearchTemplate 把搜索链接解析为可填充的模板
func discoverSearchTemplate(ctx context.Context, searchURL string, auth Auth, allowedHosts map[string]bool) (string, error) {
	if queryVarRE.MatchString(searchURL) {
		return searchURL, nil
	}
	data, _, err := fetch(ctx, searchURL, auth, allowedHosts, maxFeedBytes, 0)
	if err != nil {
		return "", err
	}
	var desc openSearchDescription
	if err := xml.Unmarshal(data, &desc); err != nil || len(desc.URLs) == 0 {
		return "", errors.New("no OpenSearch search template found")
	}
	var picked *openSearchURL
	for i := range desc.URLs {
		u := &desc.URLs[i]
		if u.Template == "" {
			continue
		}
		if picked == nil {
			picked = u
		}
		t := strings.ToLower(u.Type)
		if strings.Contains(t, "opds-catalog") {
			picked = u
			break
		}
		if strings.Contains(t, "atom+xml") {
			picked = u
		}
	}
	if picked == nil {
		return "", errors.New("no OpenSearch search template found")
	}
	template := applyOpenSearchOffsets(picked.Template, picked.IndexOffset, picked.PageOffset)
	return resolveHref(searchURL, template), nil
}

func loadFeed(ctx context.Context, rawURL string, auth Auth, allowedHosts map[string]bool, sourceID, sourceName string) (*Page, error) {
	data, _, err := fetch(ctx, rawURL, auth, allowedHosts, maxFeedBytes, 0)
	if err != nil {
		return nil, err
	}
	return parseFeed(data, rawURL, sourceID, sourceName)
}

var (
	templateCacheMu sync.Mutex
	templateCache   = map[string]string{}
)

// sourceSearchTemplate 发现并缓存某个 OPDS 书源的搜索模板。
// 失败不缓存，以便网络恢复后重试。
func sourceSearchTemplate(ctx context.Context, ref SourceRef) (string, error) {
	hosts := sourceHosts(ref)
	cacheKey := ref.ID + "\n" + ref.URL + "\n" + ref.Username
	templateCacheMu.Lock()
	tpl, ok := templateCache[cacheKey]
	templateCacheMu.Unlock()
	if ok {
		return tpl, nil
	}
	root, err := loadFeed(ctx, ref.URL, ref.Auth(), hosts, ref.ID, ref.Name)
	if err != nil {
		return "", err
	}
	if root.SearchURL == "" {
		return "", errors.New("this OPDS source has no search link")
	}
	tpl, err = discoverSearchTemplate(ctx, root.SearchURL, ref.Auth(), hosts)
	if err != nil {
		return "", err
	}
	templateCacheMu.Lock()
	templateCache[cacheKey] = tpl
	templateCacheMu.Unlock()
	return tpl, nil
}

// ForgetTemplate 清除某个书源缓存的搜索模板（编辑/删除书源时调用）
func ForgetTemplate(ref SourceRef) {
	templateCacheMu.Lock()
	defer templateCacheMu.Unlock()
	prefix := ref.ID + "\n" + ref.URL + "\n"
	for k := range templateCache {
		if strings.HasPrefix(k, prefix) {
			delete(templateCache, k)
		}
	}
}
