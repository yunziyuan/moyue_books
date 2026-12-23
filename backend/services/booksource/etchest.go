package booksource

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
)

// 电子书下载宝库（Ebook Treasure Chest）为 GitHub Pages 静态书目索引：
// all-books.json 含 24,000+ 条书目，站内搜索即全量 JSON 多关键词过滤，
// 下载按钮跳转到城通网盘分享页（由用户在网盘页完成下载）。
var (
	etChestIndex    = "https://jbiaojerry.github.io/ebook-treasure-chest/all-books.json"
	etChestFallback = "https://jbiaojerry.github.io/ebook-treasure-chest/books.json"
)

const (
	etChestCacheTTL  = time.Hour
	maxEtChestBytes  = 12 << 20 // 12 MiB（all-books.json 约 7.1 MiB）
	maxEtChestResult = 100
)

type etChestBook struct {
	Title    string   `json:"title"`
	Author   string   `json:"author"`
	Link     string   `json:"link"`
	Category string   `json:"category"`
	Language string   `json:"language"`
	Level    string   `json:"level"`
	Formats  []string `json:"formats"`
}

var etChestCache = struct {
	mu       sync.Mutex
	books    []etChestBook
	loadedAt time.Time
}{}

func loadEtChestBooks(ctx context.Context, allowedHosts map[string]bool) ([]etChestBook, error) {
	etChestCache.mu.Lock()
	fresh := len(etChestCache.books) > 0 && time.Since(etChestCache.loadedAt) < etChestCacheTTL
	cached := etChestCache.books
	etChestCache.mu.Unlock()
	if fresh {
		return cached, nil
	}

	books, err := fetchEtChestIndex(ctx, allowedHosts)
	if err != nil {
		if len(cached) > 0 {
			return cached, nil // 网络波动时沿用旧索引
		}
		return nil, err
	}
	etChestCache.mu.Lock()
	etChestCache.books = books
	etChestCache.loadedAt = time.Now()
	etChestCache.mu.Unlock()
	return books, nil
}

func fetchEtChestIndex(ctx context.Context, allowedHosts map[string]bool) ([]etChestBook, error) {
	var lastErr error
	for _, u := range []string{etChestIndex, etChestFallback} {
		data, _, err := fetch(ctx, u, Auth{}, allowedHosts, maxEtChestBytes, 40*time.Second)
		if err != nil {
			lastErr = err
			continue
		}
		var books []etChestBook
		if err := json.Unmarshal(data, &books); err != nil || len(books) == 0 {
			lastErr = errors.New("invalid ebook treasure chest index")
			continue
		}
		return books, nil
	}
	return nil, lastErr
}

var etChestFormatLabels = map[string]string{
	"epub": "EPUB", "kepub": "KEPUB", "azw3": "AZW3", "azw": "AZW",
	"mobi": "MOBI", "pdf": "PDF", "txt": "TXT",
}

func safeExternalURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func searchEtChest(ctx context.Context, ref SourceRef, query string, limit int) ([]Publication, error) {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return []Publication{}, nil
	}
	books, err := loadEtChestBooks(ctx, sourceHosts(ref))
	if err != nil {
		return nil, err
	}
	if limit > maxEtChestResult {
		limit = maxEtChestResult
	}
	pubs := []Publication{}
	for _, b := range books {
		title := strings.TrimSpace(b.Title)
		link := safeExternalURL(b.Link)
		if title == "" || link == "" {
			continue
		}
		author := strings.TrimSpace(b.Author)
		category := strings.TrimSpace(b.Category)
		fields := []string{strings.ToLower(title), strings.ToLower(author), strings.ToLower(category)}
		match := true
		for _, term := range terms {
			hit := false
			for _, f := range fields {
				if strings.Contains(f, term) {
					hit = true
					break
				}
			}
			if !hit {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		formats := []string{}
		seenFmt := map[string]bool{}
		for _, f := range b.Formats {
			label, ok := etChestFormatLabels[strings.ToLower(strings.TrimSpace(f))]
			if ok && !seenFmt[label] {
				seenFmt[label] = true
				formats = append(formats, label)
			}
		}
		summary := category
		if b.Language != "" {
			if summary != "" {
				summary += " · " + b.Language
			} else {
				summary = b.Language
			}
		}
		pubs = append(pubs, Publication{
			ID:           link,
			SourceID:     ref.ID,
			SourceName:   ref.Name,
			Title:        title,
			Author:       author,
			Summary:      summary,
			URL:          link,
			Acquisitions: []Acquisition{},
			Formats:      formats,
			CanImport:    false,
		})
		if len(pubs) >= limit {
			break
		}
	}
	return rankPublications(pubs, query), nil
}
