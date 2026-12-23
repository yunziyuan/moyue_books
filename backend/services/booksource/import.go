package booksource

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

var (
	htmlMIMERE = regexp.MustCompile(`(?i)^(?:text/html|application/xhtml\+xml)(?:\s*;|\s*$)`)
	htmlStartRE = regexp.MustCompile(`(?i)^(?:<!doctype\s+html\b|<(?:html|head|body)(?:\s|>))`)
	xmlDeclRE   = regexp.MustCompile(`(?s)^<\?xml\b.*?\?>\s*`)
	commentRE   = regexp.MustCompile(`(?s)^(?:<!--.*?-->\s*)+`)
)

var labelExts = map[string]string{
	"EPUB":  ".epub",
	"KEPUB": ".kepub",
	"AZW3":  ".azw3",
	"MOBI":  ".mobi",
	"PDF":   ".pdf",
	"TXT":   ".txt",
}

var mimeExts = []struct {
	re  *regexp.Regexp
	ext string
}{
	{regexp.MustCompile(`(?i)epub\+zip|kepub`), ".epub"},
	{regexp.MustCompile(`(?i)azw3|x-mobi8`), ".azw3"},
	{regexp.MustCompile(`(?i)x-mobipocket|vnd\.amazon\.ebook`), ".mobi"},
	{regexp.MustCompile(`(?i)/pdf\b|application/pdf`), ".pdf"},
	{regexp.MustCompile(`(?i)text/plain`), ".txt"},
}

// FetchAcquisition 下载书目文件，校验它确实是书籍而非登录/验证网页，并返回文件扩展名。
func FetchAcquisition(ctx context.Context, ref SourceRef, acq Acquisition) ([]byte, string, error) {
	if acq.Href == "" {
		return nil, "", errors.New("empty acquisition href")
	}
	data, contentType, err := fetch(ctx, acq.Href, ref.Auth(), sourceHosts(ref), maxFileBytes, 90*time.Second)
	if err != nil {
		return nil, "", err
	}
	if len(data) < 16 {
		return nil, "", errors.New("downloaded file is empty or too short")
	}

	expectsHTML := htmlMIMERE.MatchString(strings.TrimSpace(acq.Type)) ||
		strings.EqualFold(strings.TrimSpace(acq.Label), "HTML")
	prefix := string(bytes.TrimSpace(data[:min(len(data), 4096)]))
	prefix = xmlDeclRE.ReplaceAllString(prefix, "")
	prefix = commentRE.ReplaceAllString(prefix, "")
	looksHTML := htmlStartRE.MatchString(prefix)
	magic := data[:min(len(data), 8)]
	looksBinary := bytes.HasPrefix(magic, []byte("PK\x03\x04")) ||
		bytes.HasPrefix(magic, []byte("%PDF")) ||
		bytes.HasPrefix(magic, []byte("AT&TFORM"))
	if (!expectsHTML && htmlMIMERE.MatchString(strings.TrimSpace(contentType)) && !looksBinary) || looksHTML {
		return nil, "", errors.New("download returned a webpage instead of a book file")
	}

	ext := ""
	if strings.Contains(strings.ToLower(contentType), "epub") || looksBinary && bytes.HasPrefix(magic, []byte("PK\x03\x04")) && acq.Label == "EPUB" {
		ext = ".epub"
	}
	if ext == "" {
		for _, m := range mimeExts {
			if m.re.MatchString(contentType) {
				ext = m.ext
				break
			}
		}
	}
	if ext == "" {
		ext = labelExts[strings.ToUpper(strings.TrimSpace(acq.Label))]
	}
	if ext == "" {
		if u, err := url.Parse(acq.Href); err == nil {
			ext = strings.ToLower(path.Ext(u.Path))
		}
	}
	if !SupportedExts[ext] {
		return nil, "", errors.New("unsupported downloaded file format")
	}
	return data, ext, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
