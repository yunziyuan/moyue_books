package booksource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	defaultTimeout  = 25 * time.Second
	maxFeedBytes    = 4 << 20   // 4 MiB：OPDS/XML/JSON 上限
	maxFileBytes    = 120 << 20 // 120 MiB：单本下载上限
	userAgent       = "MoyueBooks/1.0 (+OPDS reader)"
)

// Auth HTTP Basic 凭据
type Auth struct {
	Username string
	Password string
}

// HTTPError 携带远端状态码的错误
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("remote returned HTTP %d", e.Status)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// checkURL 仅允许 http/https，避免 file:// 等本地协议被滥用
func checkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid book source URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("unsupported URL scheme")
	}
	return u, nil
}

func newClient(timeout time.Duration, allowedHosts map[string]bool) *http.Client {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if len(allowedHosts) > 0 && !allowedHosts[strings.ToLower(req.URL.Host)] {
				return errors.New("redirect to untrusted host blocked")
			}
			return nil
		},
	}
}

// fetch 发起带 Basic Auth 的请求并读取有上限的响应体。
// timeout <= 0 时使用 defaultTimeout。
func fetch(ctx context.Context, rawURL string, auth Auth, allowedHosts map[string]bool, maxBytes int64, timeout time.Duration) ([]byte, string, error) {
	u, err := checkURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	if len(allowedHosts) > 0 && !allowedHosts[strings.ToLower(u.Host)] {
		return nil, "", errors.New("URL host is not allowed by this book source")
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	if auth.Username != "" || auth.Password != "" {
		req.SetBasicAuth(auth.Username, auth.Password)
	}

	resp, err := newClient(timeout, allowedHosts).Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, "", &HTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	if maxBytes > 0 && resp.ContentLength > maxBytes {
		return nil, "", errors.New("remote response too large")
	}
	reader := io.Reader(resp.Body)
	if maxBytes > 0 {
		reader = io.LimitReader(resp.Body, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, "", err
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, "", errors.New("remote response too large")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// sourceHosts 返回某个书源自身及其允许下载/跳转的主机集合
func sourceHosts(ref SourceRef) map[string]bool {
	hosts := BuiltinHosts()
	if h := hostOf(ref.URL); h != "" {
		hosts[h] = true
	}
	// 自建书库带端口时，同时允许同源无端口主机（反向代理场景）
	if u, err := url.Parse(ref.URL); err == nil && u.Port() != "" {
		hosts[strings.ToLower(u.Hostname())] = true
	}
	return hosts
}

var templateVarRE = regexp.MustCompile(`\{(?:([^}:]+):)?([^}?]+)(\?)?\}`)
var placeholderRE = regexp.MustCompile(`\{[^{}]*\}`)

// resolveHref 解析相对地址，同时保护 {searchTerms} 等模板变量不被 URL 编码
func resolveHref(base, href string) string {
	if href == "" {
		return ""
	}
	vars := []string{}
	masked := placeholderRE.ReplaceAllStringFunc(href, func(v string) string {
		vars = append(vars, v)
		return fmt.Sprintf("__bs_tpl_%d__", len(vars)-1)
	})
	baseURL, err := url.Parse(base)
	if err != nil {
		return href
	}
	refURL, err := url.Parse(masked)
	if err != nil {
		return href
	}
	resolved := baseURL.ResolveReference(refURL).String()
	for i, v := range vars {
		resolved = strings.Replace(resolved, fmt.Sprintf("__bs_tpl_%d__", i), v, 1)
	}
	return resolved
}

func encodeURIComponent(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

var searchTemplateDefaults = map[string]string{
	"count":          "50",
	"startIndex":     "1",
	"startPage":      "1",
	"language":       "*",
	"inputEncoding":  "UTF-8",
	"outputEncoding": "UTF-8",
}

// fillSearchTemplate 填充 OpenSearch 模板
func fillSearchTemplate(template, query string) string {
	return templateVarRE.ReplaceAllStringFunc(template, func(match string) string {
		groups := templateVarRE.FindStringSubmatch(match)
		prefix, name, optional := groups[1], groups[2], groups[3] != ""
		if prefix == "" && name == "searchTerms" {
			return encodeURIComponent(query)
		}
		if prefix != "" || optional {
			return ""
		}
		return encodeURIComponent(searchTemplateDefaults[name])
	})
}

func applyOpenSearchOffsets(template string, indexOffset, pageOffset string) string {
	if strings.TrimSpace(indexOffset) != "" {
		template = strings.ReplaceAll(template, "{startIndex}", strings.TrimSpace(indexOffset))
	}
	if strings.TrimSpace(pageOffset) != "" {
		template = strings.ReplaceAll(template, "{startPage}", strings.TrimSpace(pageOffset))
	}
	return template
}
