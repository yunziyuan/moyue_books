package booksource

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

const (
	gutenbergSearch = "https://www.gutenberg.org/ebooks/search.opds/?query="
	arxivAPI        = "https://export.arxiv.org/api/query"
)

// 在单元测试中可替换为本地 mock 服务
var (
	archiveOrigin  = "https://archive.org"
	openLibraryAPI = "https://openlibrary.org/search.json"
)

// SearchAll 并行搜索所有选定书源，单源失败被隔离
func SearchAll(ctx context.Context, refs []SourceRef, query string, limit int) SearchResult {
	query = strings.TrimSpace(query)
	if limit < 1 {
		limit = 24
	}
	if limit > 50 {
		limit = 50
	}
	result := SearchResult{Query: query, Sources: make([]SourceResult, len(refs))}
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func(idx int, s SourceRef) {
			defer wg.Done()
			pubs, err := searchOne(ctx, s, query, limit)
			if pubs == nil {
				pubs = []Publication{}
			}
			item := SourceResult{
				SourceID:     s.ID,
				SourceName:   s.Name,
				Kind:         s.Kind,
				Publications: pubs,
			}
			if err != nil {
				item.Error = friendlyError(err)
			}
			result.Sources[idx] = item
		}(i, ref)
	}
	wg.Wait()
	return result
}

func searchOne(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	if query == "" {
		return nil, nil
	}
	switch ref.Kind {
	case KindGutenberg:
		return searchGutenberg(ctx, ref, query, limit)
	case KindArchive:
		return searchArchive(ctx, ref, query, limit)
	case KindArxiv:
		return searchArxiv(ctx, ref, query, limit)
	case KindOpenLibrary:
		return searchOpenLibrary(ctx, ref, query, limit)
	case KindEtChest:
		return searchEtChest(ctx, ref, query, limit)
	default:
		return searchOPDS(ctx, ref, query, limit)
	}
}

// friendlyError 把底层网络错误归一为不含 URL 与凭据的提示
func friendlyError(err error) string {
	var he *HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case 401:
			return "书源需要账号授权"
		case 403:
			return "书源拒绝访问"
		case 404:
			return "书源地址不存在"
		default:
			return fmt.Sprintf("书源返回异常状态 (%d)", he.Status)
		}
	}
	return "无法连接书源或响应无效"
}

// rankPublications 按书名/作者与查询词的相关度重排，同级保持原顺序
func rankPublications(pubs []Publication, query string) []Publication {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return pubs
	}
	type scored struct {
		pub   Publication
		score int
		index int
	}
	list := make([]scored, len(pubs))
	for i, p := range pubs {
		score := relevanceScore(p.Title, p.Author, terms, query)
		list[i] = scored{pub: p, score: score, index: i}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].index < list[j].index
	})
	out := make([]Publication, len(list))
	for i, s := range list {
		out[i] = s.pub
	}
	return out
}

func queryTerms(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func relevanceScore(title, author string, terms []string, query string) int {
	t := strings.ToLower(title)
	a := strings.ToLower(author)
	score := 0
	if strings.Contains(t, strings.ToLower(strings.TrimSpace(query))) {
		score += 40
	}
	hit := 0
	for _, term := range terms {
		if strings.Contains(t, term) {
			hit++
		} else if strings.Contains(a, term) {
			hit++
		}
	}
	if hit == len(terms) {
		score += 30
	} else if hit > 0 {
		score += 10 * hit
	}
	return score
}

// ---------------------------------------------------------------------------
// 古登堡计划（OPDS 搜索结果可能为导航层级，逐层跟随）
// ---------------------------------------------------------------------------

var gutenbergBookNodeRE = regexp.MustCompile(`/ebooks/\d+\.opds`)

func searchGutenberg(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	hosts := sourceHosts(ref)
	root, err := loadFeed(ctx, gutenbergSearch+encodeURIComponent(query), Auth{}, hosts, ref.ID, ref.Name)
	if err != nil {
		return nil, err
	}
	if len(root.Publications) > 0 {
		return rankPublications(root.Publications, query), nil
	}
	bookLinks := []string{}
	for _, n := range root.Navigation {
		if gutenbergBookNodeRE.MatchString(n.Href) {
			bookLinks = append(bookLinks, n.Href)
		}
	}
	if len(bookLinks) == 0 {
		for _, n := range root.Navigation {
			if strings.Contains(n.Href, "/ebooks/titles/") {
				next, err := loadFeed(ctx, n.Href, Auth{}, hosts, ref.ID, ref.Name)
				if err != nil {
					return nil, err
				}
				if len(next.Publications) > 0 {
					return rankPublications(next.Publications, query), nil
				}
				for _, nn := range next.Navigation {
					if gutenbergBookNodeRE.MatchString(nn.Href) {
						bookLinks = append(bookLinks, nn.Href)
					}
				}
				break
			}
		}
	}
	if len(bookLinks) > limit {
		bookLinks = bookLinks[:limit]
	}
	pubs := make([]Publication, 0, len(bookLinks))
	results := make([]*Publication, len(bookLinks))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, href := range bookLinks {
		wg.Add(1)
		go func(idx int, u string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			page, err := loadFeed(ctx, u, Auth{}, hosts, ref.ID, ref.Name)
			if err != nil || len(page.Publications) == 0 {
				return
			}
			pub := page.Publications[0]
			// 古登堡详情页常按格式分组给出多个 entry，合并为同一本书的多个获取格式
			if len(page.Publications) > 1 {
				seen := map[string]bool{}
				for _, a := range pub.Acquisitions {
					seen[a.Href] = true
				}
				for _, other := range page.Publications[1:] {
					if other.Title != pub.Title || other.Author != pub.Author {
						continue
					}
					for _, a := range other.Acquisitions {
						if !seen[a.Href] {
							seen[a.Href] = true
							pub.Acquisitions = append(pub.Acquisitions, a)
						}
					}
				}
				pub.Acquisitions = sortAcquisitions(pub.Acquisitions)
			}
			results[idx] = &pub
		}(i, href)
	}
	wg.Wait()
	for _, p := range results {
		if p != nil {
			pubs = append(pubs, *p)
		}
	}
	return rankPublications(pubs, query), nil
}

// ---------------------------------------------------------------------------
// Internet Archive（搜索列表 + 按需 metadata 解析下载格式）
// ---------------------------------------------------------------------------

var iaIdentifierRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,255}$`)
var luceneEscapeRE = regexp.MustCompile(`[+\-!(){}\[\]^"~*?:\\/&|]`)

func buildArchiveSearchURL(query string, rows int) string {
	terms := queryTerms(query)
	clauses := make([]string, 0, len(terms))
	for _, t := range terms {
		quoted := `"` + luceneEscapeRE.ReplaceAllString(t, `\$0`) + `"`
		clauses = append(clauses, "(title:"+quoted+" OR creator:"+quoted+")")
	}
	clause := strings.Join(clauses, " AND ")
	if clause == "" {
		clause = `""`
	}
	v := url.Values{}
	v.Set("q", "("+clause+") AND mediatype:texts AND NOT access-restricted-item:true AND NOT collection:printdisabled AND (format:EPUB OR format:\"Text PDF\" OR format:PDF OR format:Text OR format:DjVuTXT)")
	v.Set("output", "json")
	v.Set("rows", fmt.Sprintf("%d", rows))
	v.Add("sort[]", "downloads desc")
	for _, f := range []string{"identifier", "title", "creator", "year", "access-restricted-item"} {
		v.Add("fl[]", f)
	}
	return archiveOrigin + "/advancedsearch.php?" + v.Encode()
}

func archiveText(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return fmt.Sprintf("%.0f", v)
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			if s := archiveText(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	default:
		return ""
	}
}

func archiveFlagged(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return s != "" && s != "false" && s != "0" && s != "no"
	case []any:
		for _, item := range v {
			if archiveFlagged(item) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func searchArchive(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	rows := limit
	if rows < 50 {
		rows = 50
	}
	if rows > 100 {
		rows = 100
	}
	data, _, err := fetch(ctx, buildArchiveSearchURL(query, rows), Auth{}, sourceHosts(ref), maxFeedBytes, 0)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Response struct {
			Docs []map[string]any `json:"docs"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, errors.New("invalid Internet Archive response")
	}
	seen := map[string]bool{}
	pubs := []Publication{}
	for _, doc := range payload.Response.Docs {
		id, _ := doc["identifier"].(string)
		if !iaIdentifierRE.MatchString(id) || seen[id] || archiveFlagged(doc["access-restricted-item"]) {
			continue
		}
		seen[id] = true
		title := archiveText(doc["title"])
		if title == "" {
			title = id
		}
		pubs = append(pubs, Publication{
			ID:           id,
			SourceID:     ref.ID,
			SourceName:   ref.Name,
			Title:        title,
			Author:       archiveText(doc["creator"]),
			CoverURL:     archiveOrigin + "/services/img/" + url.PathEscape(id),
			URL:          archiveOrigin + "/details/" + url.PathEscape(id),
			Acquisitions: []Acquisition{},
			CanImport:    false, // 点「查看下载格式」后再通过 metadata 接口解析
		})
		if len(pubs) >= limit {
			break
		}
	}
	return rankPublications(pubs, query), nil
}

// ArchiveFormats 懒加载 Internet Archive 条目的下载格式
func ArchiveFormats(ctx context.Context, identifier string) ([]Acquisition, error) {
	if !iaIdentifierRE.MatchString(identifier) {
		return nil, errors.New("invalid Internet Archive identifier")
	}
	escaped := url.PathEscape(identifier)
	hosts := BuiltinHosts()
	hosts[hostOf(archiveOrigin)] = true
	data, _, err := fetch(ctx, archiveOrigin+"/metadata/"+escaped, Auth{}, hosts, maxFeedBytes, 0)
	if err != nil {
		return nil, err
	}
	var item struct {
		Error    any              `json:"error"`
		IsDark   any              `json:"is_dark"`
		Restrict any              `json:"access-restricted-item"`
		Metadata map[string]any   `json:"metadata"`
		Files    []map[string]any `json:"files"`
	}
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, errors.New("invalid Internet Archive metadata")
	}
	if item.Error != nil || len(item.Metadata) == 0 || archiveFlagged(item.IsDark) || archiveFlagged(item.Restrict) || archiveFlagged(item.Metadata["access-restricted-item"]) {
		return nil, errors.New("Internet Archive item is unavailable")
	}
	formats := []struct {
		label string
		mime  string
		re    *regexp.Regexp
	}{
		{"EPUB", "application/epub+zip", regexp.MustCompile(`\.epub$`)},
		{"PDF", "application/pdf", regexp.MustCompile(`\.pdf$`)},
		{"TXT", "text/plain", regexp.MustCompile(`\.txt$`)},
	}
	files := []map[string]any{}
	for _, file := range item.Files {
		name, _ := file["name"].(string)
		if name == "" || strings.ContainsAny(name, "\\\x00") {
			continue
		}
		badPath := false
		for _, seg := range strings.Split(name, "/") {
			if seg == "" || seg == "." || seg == ".." {
				badPath = true
			}
		}
		if badPath {
			continue
		}
		if archiveFlagged(file["private"]) || archiveFlagged(file["restricted"]) ||
			archiveFlagged(file["access-restricted-item"]) || archiveFlagged(file["encrypted"]) {
			continue
		}
		if regexp.MustCompile(`encrypted|\bdrm\b|\bacs(?:\b|\d)`).MatchString(fmt.Sprintf("%v %s", file["format"], name)) {
			continue
		}
		if file["source"] == "metadata" || strings.Contains(fmt.Sprintf("%v", file["format"]), "metadata") {
			continue
		}
		files = append(files, file)
	}
	acqs := []Acquisition{}
	for _, f := range formats {
		for _, file := range files {
			name, _ := file["name"].(string)
			if !f.re.MatchString(name) {
				continue
			}
			parts := strings.Split(name, "/")
			for i, p := range parts {
				parts[i] = url.PathEscape(p)
			}
			acqs = append(acqs, Acquisition{
				Href:  archiveOrigin + "/download/" + escaped + "/" + strings.Join(parts, "/"),
				Type:  f.mime,
				Label: f.label,
			})
			break
		}
	}
	return sortAcquisitions(acqs), nil
}

// ---------------------------------------------------------------------------
// arXiv（Atom API）
// ---------------------------------------------------------------------------

var arxivCategories = []NavItem{
	{Title: "人工智能 cs.AI", Href: arxivAPI + "?search_query=cat:cs.AI&start=0&max_results=20&sortBy=submittedDate&sortOrder=descending", Summary: "Artificial Intelligence"},
	{Title: "计算与语言 cs.CL", Href: arxivAPI + "?search_query=cat:cs.CL&start=0&max_results=20&sortBy=submittedDate&sortOrder=descending", Summary: "Computation and Language"},
	{Title: "机器学习 cs.LG", Href: arxivAPI + "?search_query=cat:cs.LG&start=0&max_results=20&sortBy=submittedDate&sortOrder=descending", Summary: "Machine Learning"},
	{Title: "计算机视觉 cs.CV", Href: arxivAPI + "?search_query=cat:cs.CV&start=0&max_results=20&sortBy=submittedDate&sortOrder=descending", Summary: "Computer Vision"},
	{Title: "数学 math", Href: arxivAPI + "?search_query=cat:math.*&start=0&max_results=20&sortBy=submittedDate&sortOrder=descending", Summary: "Mathematics"},
	{Title: "物理 physics", Href: arxivAPI + "?search_query=cat:physics.*&start=0&max_results=20&sortBy=submittedDate&sortOrder=descending", Summary: "Physics"},
}

func buildArxivSearchURL(query string, limit int) string {
	q := query
	if strings.ContainsAny(query, " \t") {
		q = `all:"` + strings.ReplaceAll(query, `"`, `\"`) + `"`
	} else {
		q = "all:" + query
	}
	v := url.Values{}
	v.Set("search_query", q)
	v.Set("start", "0")
	v.Set("max_results", fmt.Sprintf("%d", limit))
	v.Set("sortBy", "relevance")
	return arxivAPI + "?" + v.Encode()
}

func parseArxivFeed(data []byte, base, sourceID, sourceName string) (*Page, error) {
	var feed atomFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return nil, errors.New("invalid arXiv Atom response")
	}
	page := &Page{Title: "arXiv 论文", Navigation: []NavItem{}, Publications: []Publication{}, SourceID: sourceID}
	for _, entry := range feed.Entries {
		title := entry.Title.Value
		if title == "" {
			continue
		}
		authors := []string{}
		for _, a := range entry.Authors {
			if n := a.Name.Value; n != "" {
				authors = append(authors, n)
			}
		}
		author := strings.Join(authors, ", ")
		if len(authors) > 6 {
			author = strings.Join(authors[:6], ", ") + " 等"
		}
		summary := entry.Summary.Value
		if id := entry.ID; id != "" {
			if idx := strings.LastIndex(id, "/abs/"); idx >= 0 {
				summary = "[" + id[idx+len("/abs/"):] + "] " + summary
			}
		}
		if len(summary) > 400 {
			summary = summary[:400]
		}
		pdfHref := ""
		for _, l := range entry.Links {
			if l.Title == "pdf" || strings.EqualFold(l.Type, "application/pdf") {
				pdfHref = strings.Replace(resolveHref(base, l.Href), "http://", "https://", 1)
				break
			}
		}
		acqs := []Acquisition{}
		if pdfHref != "" {
			acqs = append(acqs, Acquisition{Href: pdfHref, Type: "application/pdf", Label: "PDF"})
		}
		page.Publications = append(page.Publications, Publication{
			ID:           entry.ID,
			SourceID:     sourceID,
			SourceName:   sourceName,
			Title:        title,
			Author:       author,
			Summary:      summary,
			Acquisitions: acqs,
			CanImport:    len(acqs) > 0,
		})
	}
	return page, nil
}

func searchArxiv(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	data, _, err := fetch(ctx, buildArxivSearchURL(query, limit), Auth{}, sourceHosts(ref), maxFeedBytes, 0)
	if err != nil {
		return nil, err
	}
	page, err := parseArxivFeed(data, arxivAPI, ref.ID, ref.Name)
	if err != nil {
		return nil, err
	}
	return page.Publications, nil
}

// ---------------------------------------------------------------------------
// Open Library（仅书目检索，外链到官方站点）
// ---------------------------------------------------------------------------

var olKeyRE = regexp.MustCompile(`^(?:/works/OL\d+W|/books/OL\d+M|OL\d+W|OL\d+M)$`)

var olAccessOrder = map[string]int{
	"public": 0, "borrowable": 1, "unknown": 2, "printdisabled": 3, "no_ebook": 4,
}

func openLibraryURL(key string) string {
	if !olKeyRE.MatchString(key) {
		return ""
	}
	if strings.HasPrefix(key, "/") {
		return "https://openlibrary.org" + key
	}
	if strings.HasSuffix(key, "W") {
		return "https://openlibrary.org/works/" + key
	}
	return "https://openlibrary.org/books/" + key
}

func searchOpenLibrary(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	if limit > 40 {
		limit = 40
	}
	v := url.Values{}
	// q 少于 3 个字符会被拒绝 (422)，短书名改按书名字段搜索
	field := "q"
	if len(queryTerms(query)) > 0 && len([]rune(queryTerms(query)[0])) < 3 {
		field = "title"
	}
	v.Set(field, query)
	v.Set("fields", "key,title,author_name,first_publish_year,ebook_access")
	v.Set("limit", fmt.Sprintf("%d", limit))
	data, _, err := fetch(ctx, openLibraryAPI+"?"+v.Encode(), Auth{}, sourceHosts(ref), maxFeedBytes, 0)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Docs []struct {
			Key             string   `json:"key"`
			Title           string   `json:"title"`
			AuthorName      []string `json:"author_name"`
			FirstPublishYear int     `json:"first_publish_year"`
			EbookAccess     string   `json:"ebook_access"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, errors.New("invalid Open Library response")
	}
	pubs := []Publication{}
	seen := map[string]bool{}
	for _, doc := range payload.Docs {
		u := openLibraryURL(doc.Key)
		title := strings.TrimSpace(doc.Title)
		if u == "" || title == "" || seen[u] {
			continue
		}
		seen[u] = true
		access := doc.EbookAccess
		if _, ok := olAccessOrder[access]; !ok {
			access = "unknown"
		}
		authors := []string{}
		for _, a := range doc.AuthorName {
			if s := strings.TrimSpace(a); s != "" {
				authors = append(authors, s)
			}
		}
		summary := ""
		if doc.FirstPublishYear > 0 {
			summary = fmt.Sprintf("首版 %d", doc.FirstPublishYear)
		}
		pubs = append(pubs, Publication{
			ID:           doc.Key,
			SourceID:     ref.ID,
			SourceName:   ref.Name,
			Title:        title,
			Author:       strings.Join(authors, "、"),
			Summary:      summary,
			URL:          u,
			Access:       access,
			Acquisitions: []Acquisition{},
			CanImport:    false,
		})
	}
	sort.SliceStable(pubs, func(i, j int) bool {
		ri := relevanceScore(pubs[i].Title, pubs[i].Author, queryTerms(query), query)
		rj := relevanceScore(pubs[j].Title, pubs[j].Author, queryTerms(query), query)
		if (ri == 0) != (rj == 0) {
			return ri != 0
		}
		return olAccessOrder[pubs[i].Access] < olAccessOrder[pubs[j].Access]
	})
	return pubs, nil
}

// ---------------------------------------------------------------------------
// 通用 OPDS 搜索与目录浏览
// ---------------------------------------------------------------------------

func searchOPDS(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	tpl, err := sourceSearchTemplate(ctx, ref)
	if err != nil {
		return nil, err
	}
	page, err := loadFeed(ctx, fillSearchTemplate(tpl, query), ref.Auth(), sourceHosts(ref), ref.ID, ref.Name)
	if err != nil {
		return nil, err
	}
	if len(page.Publications) > limit {
		page.Publications = page.Publications[:limit]
	}
	return page.Publications, nil
}

// Browse 浏览书源目录 / 书源内搜索 / 加载下一页
func Browse(ctx context.Context, ref SourceRef, pageURL, query string) (*Page, error) {
	hosts := sourceHosts(ref)
	switch ref.Kind {
	case KindArxiv:
		if query != "" {
			data, _, err := fetch(ctx, buildArxivSearchURL(query, 20), Auth{}, hosts, maxFeedBytes, 0)
			if err != nil {
				return nil, err
			}
			return parseArxivFeed(data, arxivAPI, ref.ID, ref.Name)
		}
		if pageURL == "" || pageURL == "arxiv-search" {
			return &Page{
				Title:        "arXiv 论文分类",
				Navigation:   arxivCategories,
				Publications: []Publication{},
				SourceID:     ref.ID,
				SearchURL:    "arxiv-search",
			}, nil
		}
		data, _, err := fetch(ctx, pageURL, Auth{}, hosts, maxFeedBytes, 0)
		if err != nil {
			return nil, err
		}
		return parseArxivFeed(data, pageURL, ref.ID, ref.Name)
	case KindArchive, KindOpenLibrary, KindEtChest:
		return nil, errors.New("该书源不支持目录浏览，请直接使用统一搜书")
	case KindOPDS, KindGutenberg:
		if query != "" {
			tpl, err := sourceSearchTemplate(ctx, ref)
			if err != nil {
				return nil, err
			}
			return loadFeed(ctx, fillSearchTemplate(tpl, query), ref.Auth(), hosts, ref.ID, ref.Name)
		}
		target := pageURL
		if target == "" {
			target = ref.URL
		}
		return loadFeed(ctx, target, ref.Auth(), hosts, ref.ID, ref.Name)
	default:
		return nil, errors.New("unsupported book source kind")
	}
}

// TestSource 测试书源连通性并发现搜索入口
func TestSource(ctx context.Context, ref SourceRef) (SourceTestResult, error) {
	hosts := sourceHosts(ref)
	page, err := loadFeed(ctx, ref.URL, ref.Auth(), hosts, ref.ID, ref.Name)
	if err != nil {
		return SourceTestResult{OK: false, Error: friendlyError(err)}, nil
	}
	searchable := page.SearchURL != ""
	if !searchable {
		tpl, err := sourceSearchTemplate(ctx, ref)
		searchable = err == nil && tpl != ""
	}
	return SourceTestResult{OK: true, Title: page.Title, Searchable: searchable}, nil
}
