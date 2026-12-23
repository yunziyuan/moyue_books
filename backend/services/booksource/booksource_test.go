package booksource

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseFeedOPDS(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opds="http://opds-spec.org/2010/catalog">
  <title>测试书库</title>
  <link rel="search" type="application/opensearchdescription+xml" href="/opensearch.xml"/>
  <link rel="next" href="?page=2"/>
  <entry>
    <title>示例之书</title>
    <author><name>张三</name></author>
    <summary type="html">&lt;p&gt;简介&lt;/p&gt;</summary>
    <link rel="http://opds-spec.org/image" href="/cover/1.jpg"/>
    <link rel="http://opds-spec.org/acquisition" type="application/pdf" href="/files/1.pdf"/>
    <link rel="http://opds-spec.org/acquisition" type="application/epub+zip" href="/files/1.epub"/>
    <link rel="http://opds-spec.org/acquisition" type="application/fb2+xml" href="/files/1.fb2"/>
  </entry>
  <entry>
    <title>分类 A</title>
    <link rel="subsection" href="/opds/cat/a"/>
  </entry>
</feed>`

	page, err := parseFeed([]byte(feed), "https://books.example.com/opds", "1", "我的书库")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "测试书库" {
		t.Fatalf("title = %q", page.Title)
	}
	if page.Next != "https://books.example.com/opds?page=2" {
		t.Fatalf("next = %q", page.Next)
	}
	if page.SearchURL != "https://books.example.com/opensearch.xml" {
		t.Fatalf("search = %q", page.SearchURL)
	}
	if len(page.Navigation) != 1 || page.Navigation[0].Href != "https://books.example.com/opds/cat/a" {
		t.Fatalf("navigation = %+v", page.Navigation)
	}
	if len(page.Publications) != 1 {
		t.Fatalf("publications = %d", len(page.Publications))
	}
	pub := page.Publications[0]
	if pub.Title != "示例之书" || pub.Author != "张三" || pub.Summary != "简介" {
		t.Fatalf("publication = %+v", pub)
	}
	if pub.CoverURL != "https://books.example.com/cover/1.jpg" {
		t.Fatalf("cover = %q", pub.CoverURL)
	}
	if len(pub.Acquisitions) != 2 || pub.Acquisitions[0].Label != "EPUB" || pub.Acquisitions[1].Label != "PDF" {
		t.Fatalf("acquisitions = %+v", pub.Acquisitions)
	}
}

func TestFillSearchTemplate(t *testing.T) {
	tpl := "https://example.com/opds/search?q={searchTerms?}&count={count}&startIndex={startIndex}&lang={lt:lang}&extra={page?}"
	got := fillSearchTemplate(tpl, "三体 全集")
	want := "https://example.com/opds/search?q=%E4%B8%89%E4%BD%93%20%E5%85%A8%E9%9B%86&count=50&startIndex=1&lang=&extra="
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestResolveHrefKeepsTemplateVars(t *testing.T) {
	got := resolveHref("https://example.com/opds/", "search?q={searchTerms}&page={page?}")
	want := "https://example.com/opds/search?q={searchTerms}&page={page?}"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDiscoverSearchTemplate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/opensearchdescription+xml")
		w.Write([]byte(`<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
			<Url type="application/atom+xml" template="/opds?q={searchTerms}&amp;startIndex={startIndex}" indexOffset="0"/>
		</OpenSearchDescription>`))
	}))
	defer srv.Close()

	got, err := discoverSearchTemplate(context.Background(), srv.URL+"/desc.xml", Auth{}, map[string]bool{hostOf(srv.URL): true})
	if err != nil {
		t.Fatal(err)
	}
	want := srv.URL + "/opds?q={searchTerms}&startIndex=0"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParseArxivFeed(t *testing.T) {
	atom := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opensearch="http://a9.com/-/spec/opensearch/1.1/">
  <title>arXiv Query Results</title>
  <entry>
    <id>http://arxiv.org/abs/2501.01234v1</id>
    <title>  A Sample Paper  </title>
    <author><name>Alice</name></author>
    <author><name>Bob</name></author>
    <summary>Abstract text.</summary>
    <link title="pdf" type="application/pdf" href="http://arxiv.org/pdf/2501.01234v1"/>
  </entry>
</feed>`
	page, err := parseArxivFeed([]byte(atom), arxivAPI, KindArxiv, "arXiv 论文")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Publications) != 1 {
		t.Fatalf("publications = %d", len(page.Publications))
	}
	pub := page.Publications[0]
	if pub.Title != "A Sample Paper" || pub.Author != "Alice, Bob" {
		t.Fatalf("pub = %+v", pub)
	}
	if !strings.HasPrefix(pub.Summary, "[2501.01234v1]") {
		t.Fatalf("summary = %q", pub.Summary)
	}
	if len(pub.Acquisitions) != 1 || pub.Acquisitions[0].Href != "https://arxiv.org/pdf/2501.01234v1" {
		t.Fatalf("acquisitions = %+v", pub.Acquisitions)
	}
}

func TestBuildArchiveSearchURL(t *testing.T) {
	raw := buildArchiveSearchURL("思考 快与慢", 24)
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query().Get("q")
	if !strings.Contains(q, `(title:"思考" OR creator:"思考") AND (title:"快与慢" OR creator:"快与慢")`) {
		t.Fatalf("query clause missing: %s", q)
	}
	if !strings.Contains(q, "mediatype:texts") || !strings.Contains(q, "NOT collection:printdisabled") {
		t.Fatalf("filter missing: %s", q)
	}
}

func TestArchiveFormats(t *testing.T) {
	old := archiveOrigin
	defer func() { archiveOrigin = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metadata/sample-book" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{
			"metadata": {"title": "Sample"},
			"files": [
				{"name": "sample.epub", "format": "EPUB"},
				{"name": "sample.pdf", "format": "Text PDF"},
				{"name": "secret.epub", "format": "EPUB", "private": "true"},
				{"name": "drm.epub", "format": "Encrypted EPUB"}
			]
		}`))
	}))
	defer srv.Close()
	archiveOrigin = srv.URL

	acqs, err := ArchiveFormats(context.Background(), "sample-book")
	if err != nil {
		t.Fatal(err)
	}
	if len(acqs) != 2 || acqs[0].Label != "EPUB" || acqs[1].Label != "PDF" {
		t.Fatalf("acquisitions = %+v", acqs)
	}
	if acqs[0].Href != srv.URL+"/download/sample-book/sample.epub" {
		t.Fatalf("href = %q", acqs[0].Href)
	}
}

func TestFetchAcquisitionRejectsWebpage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/epub+zip")
		w.Write([]byte(`<!DOCTYPE html><html><body>Please sign in</body></html>`))
	}))
	defer srv.Close()
	ref := SourceRef{ID: "test", URL: srv.URL, Kind: KindOPDS}
	_, _, err := FetchAcquisition(context.Background(), ref, Acquisition{Href: srv.URL + "/book.epub", Type: "application/epub+zip", Label: "EPUB"})
	if err == nil || !strings.Contains(err.Error(), "webpage") {
		t.Fatalf("expected webpage guard error, got %v", err)
	}
}

func TestFetchAcquisitionAcceptsEpubMagic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte("PK\x03\x0400000000000000000000"))
	}))
	defer srv.Close()
	ref := SourceRef{ID: "test", URL: srv.URL, Kind: KindOPDS}
	data, ext, err := FetchAcquisition(context.Background(), ref, Acquisition{Href: srv.URL + "/book.epub", Label: "EPUB"})
	if err != nil {
		t.Fatal(err)
	}
	if ext != ".epub" || len(data) < 16 {
		t.Fatalf("ext = %q, len = %d", ext, len(data))
	}
}

// TestLiveBuiltinSources 可选的真实网络回归：MB_LIVE_BOOKSOURCES=1 go test -run TestLive -v ./services/booksource
func TestLiveBuiltinSources(t *testing.T) {
	if os.Getenv("MB_LIVE_BOOKSOURCES") != "1" {
		t.Skip("set MB_LIVE_BOOKSOURCES=1 to run live network checks")
	}
	refs := []SourceRef{}
	for _, b := range Builtins {
		refs = append(refs, SourceRef{ID: b.ID, Name: b.Name, URL: b.URL, Kind: b.Kind})
	}
	res := SearchAll(context.Background(), refs, "pride", 10)
	for _, s := range res.Sources {
		t.Logf("%s: %d pubs, err=%q", s.SourceID, len(s.Publications), s.Error)
		if s.SourceID == KindGutenberg || s.SourceID == KindArxiv {
			if len(s.Publications) == 0 {
				t.Errorf("%s returned no publications", s.SourceID)
			}
			for _, p := range s.Publications[:min(3, len(s.Publications))] {
				t.Logf("  - %s | %s | acqs=%d", p.Title, p.Author, len(p.Acquisitions))
			}
		}
	}
	// 中文索引用中文关键词验证
	etRef := SourceRef{ID: KindEtChest, Name: "电子书下载宝库", URL: Builtins[len(Builtins)-1].URL, Kind: KindEtChest}
	zh, err := searchEtChest(context.Background(), etRef, "思考", 10)
	if err != nil || len(zh) == 0 {
		t.Fatalf("etchest zh search failed: %d pubs, err=%v", len(zh), err)
	}
	for _, p := range zh[:min(3, len(zh))] {
		t.Logf("  - %s | %s | %v | %s", p.Title, p.Author, p.Formats, p.URL)
	}
}

// 保证所有数组字段序列化为 [] 而非 null，避免前端读取 .length 崩溃
func TestSearchAllJSONNoNullArrays(t *testing.T) {
	oldArchive, oldOL := archiveOrigin, openLibraryAPI
	defer func() { archiveOrigin, openLibraryAPI = oldArchive, oldOL }()

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "advancedsearch") {
			w.Write([]byte(`{"response":{"docs":[{"identifier":"sample","title":"Sample Book","creator":"Author"}]}}`))
			return
		}
		w.Write([]byte(`{"docs":[{"key":"/works/OL1W","title":"Another Book","author_name":["Author"],"ebook_access":"public"}]}`))
	}))
	defer okSrv.Close()
	archiveOrigin, openLibraryAPI = okSrv.URL, okSrv.URL+"/search.json"

	refs := []SourceRef{
		{ID: "fail", Name: "Fail", URL: failSrv.URL, Kind: KindOPDS},
		{ID: KindArchive, Name: "IA", URL: okSrv.URL, Kind: KindArchive},
		{ID: KindOpenLibrary, Name: "OL", URL: okSrv.URL, Kind: KindOpenLibrary},
	}
	res := SearchAll(context.Background(), refs, "sample", 10)
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, nullField := range []string{`"publications":null`, `"acquisitions":null`, `"navigation":null`, `"sources":null`} {
		if strings.Contains(string(data), nullField) {
			t.Fatalf("JSON contains %s: %s", nullField, data)
		}
	}
}

func TestEtChestSearch(t *testing.T) {
	old := etChestIndex
	defer func() {
		etChestIndex = old
		etChestCache.mu.Lock()
		etChestCache.books = nil
		etChestCache.loadedAt = time.Time{}
		etChestCache.mu.Unlock()
	}()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/all-books.json" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`[
			{"title":"思考，快与慢","author":"丹尼尔·卡尼曼","link":"https://url89.ctfile.com/f/1?p=8866","category":"心理","language":"ZH","formats":["epub","mobi","azw3"]},
			{"title":"思考的建筑","author":"未知","link":"https://url89.ctfile.com/f/2?p=8866","category":"经济","formats":["epub"]},
			{"title":"恶意链接","author":"X","link":"javascript:alert(1)","category":"心理","formats":["epub"]},
			{"title":"快与慢的节奏","author":"Y","link":"https://url89.ctfile.com/f/3?p=8866","category":"文学","formats":["pdf","txt","unknown"]}
		]`))
	}))
	defer srv.Close()
	etChestIndex = srv.URL + "/all-books.json"
	etChestCache.mu.Lock()
	etChestCache.books = nil
	etChestCache.loadedAt = time.Time{}
	etChestCache.mu.Unlock()

	ref := SourceRef{ID: KindEtChest, Name: "电子书下载宝库", URL: srv.URL, Kind: KindEtChest}
	pubs, err := searchEtChest(context.Background(), ref, "思考 快与慢", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(pubs) != 1 {
		t.Fatalf("expected 1 match (all terms in title/author/category), got %d: %+v", len(pubs), pubs)
	}
	single, err := searchEtChest(context.Background(), ref, "快与慢", 20)
	if err != nil || len(single) != 2 {
		t.Fatalf("single term search = %+v, err=%v", single, err)
	}
	top := pubs[0]
	if top.Title != "思考，快与慢" || top.Author != "丹尼尔·卡尼曼" {
		t.Fatalf("top relevance = %+v", top)
	}
	if top.URL != "https://url89.ctfile.com/f/1?p=8866" || top.CanImport {
		t.Fatalf("unexpected download fields: %+v", top)
	}
	if len(top.Formats) != 3 || top.Formats[0] != "EPUB" || top.Formats[1] != "MOBI" || top.Formats[2] != "AZW3" {
		t.Fatalf("formats = %+v", top.Formats)
	}
	if top.Acquisitions == nil {
		t.Fatal("acquisitions must be non-nil")
	}
	// 第二次搜索命中内存缓存，验证缓存复用
	pubs2, err := searchEtChest(context.Background(), ref, "经济", 20)
	if err != nil || len(pubs2) != 1 || pubs2[0].Title != "思考的建筑" {
		t.Fatalf("cached search failed: %+v, err=%v", pubs2, err)
	}
}

func TestOpenLibraryURLWhitelist(t *testing.T) {
	if got := openLibraryURL("/works/OL123W"); got != "https://openlibrary.org/works/OL123W" {
		t.Fatalf("got %q", got)
	}
	if got := openLibraryURL("https://evil.example.com/x"); got != "" {
		t.Fatalf("untrusted key accepted: %q", got)
	}
}
