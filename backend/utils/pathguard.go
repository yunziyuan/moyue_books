package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"my-books/backend/config"
)

// PathAccess 表示一次路径操作需要的权限，分别对应飞牛 checkUserACL 的三个字段。
type PathAccess uint8

const (
	AccessRead PathAccess = iota
	AccessWrite
	AccessDelete
)

const (
	// 飞牛开放 API 固定通过宿主 Unix Socket 调用，token 每次从环境变量读取。
	fnOSAPISocket = "/var/run/trim_open_gateway_apiscope.socket"
	fnOSAPIURL    = "http://localhost/api/v1/trimapp"
	fnOSAppName   = "moyue"
)

var (
	// /vol1、/vol2 才是真实存储卷；/volume-fake 之类不能通过。
	volRootPattern = regexp.MustCompile(`^/vol[0-9]+(/|$)`)
	// 拒绝 %2e/%2f/%5c 等编码片段，避免“校验后再解码”造成绕过。
	encodedTraversalPattern = regexp.MustCompile(`(?i)%(2e|2f|5c)`)

	ErrInvalidPath   = errors.New("路径不合法")
	ErrPathForbidden = errors.New("路径不在允许访问的目录内")
)

// FnosMode 是否运行在飞牛 fpk 环境。非飞牛环境（本机开发）保持原有宽松行为，
// 但仍执行路径规范化与符号链接校验。
func FnosMode() bool {
	return config.GatewayMode() || os.Getenv("TRIM_PKGVAR") != "" || os.Getenv("TRIM_APPSHARE") != ""
}

// ValidUserPath 校验用户传入的路径并返回规范化、且解析过符号链接的绝对路径。
// 飞牛环境下要求：真实 /vol* 卷 + 应用已授权目录（或 MB_ALLOWED_PATHS）+ 当前用户 ACL。
// access 决定检查 readable / writable / deletable，避免“应用有权限”被误当成“用户有权限”。
func ValidUserPath(raw string, access PathAccess) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", ErrInvalidPath
	}
	if strings.ContainsRune(raw, 0) || strings.Contains(raw, `\`) || encodedTraversalPattern.MatchString(raw) {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", ErrInvalidPath
		}
	}

	cleaned := filepath.Clean(raw)
	if !filepath.IsAbs(cleaned) {
		return "", ErrInvalidPath
	}

	if FnosMode() {
		if !volRootPattern.MatchString(cleaned) {
			return "", fmt.Errorf("%w: 只接受 /vol1/... 这类存储卷绝对路径", ErrInvalidPath)
		}
		volRoot := "/" + strings.Split(strings.TrimPrefix(cleaned, "/"), "/")[0]
		info, err := os.Stat(volRoot)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("%w: 存储卷不存在: %s", ErrInvalidPath, volRoot)
		}
	}

	resolved := resolveExistingPath(cleaned)

	roots, err := allowedPathRoots()
	if err != nil {
		if FnosMode() {
			return "", err
		}
	} else if len(roots) > 0 && (FnosMode() || os.Getenv("MB_ALLOWED_PATHS") != "") {
		inside := false
		for _, root := range roots {
			if withinRoot(root, resolved) {
				inside = true
				break
			}
		}
		if !inside {
			return "", ErrPathForbidden
		}
	}

	if FnosMode() {
		if uid := fnosUID(); uid > 0 {
			ok, err := CheckUserACL(uid, resolved, access)
			if err != nil {
				return "", fmt.Errorf("文件权限检查失败: %w", err)
			}
			if !ok {
				return "", ErrPathForbidden
			}
		}
	}

	return resolved, nil
}

// SafeResolvePath 先把数据库里的历史路径按旧规则解析，再按当前规则校验边界。
func SafeResolvePath(p string) (string, error) {
	return ValidUserPath(ResolvePath(p), AccessRead)
}

// resolveExistingPath 逐级向上找到已存在部分并 EvalSymlinks，再把不存在的尾部拼回。
// 这样即使目标文件尚未创建，也能识别父目录中的符号链接逃逸。
func resolveExistingPath(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			if resolved, err := filepath.EvalSymlinks(cur); err == nil {
				cur = resolved
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	for _, seg := range tail {
		cur = filepath.Join(cur, seg)
	}
	return filepath.Clean(cur)
}

// IsWithinRoot 判断目标（含符号链接解析后的真实路径）是否位于目录内。
func IsWithinRoot(root, target string) bool {
	return withinRoot(resolveExistingPath(root), resolveExistingPath(target))
}

// withinRoot 按完整目录边界判断，/vol1/share-other 不属于 /vol1/share。
func withinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// allowedPathRoots 允许的根目录：应用数据/上传目录 + MB_ALLOWED_PATHS + 飞牛已授权目录。
func allowedPathRoots() ([]string, error) {
	roots := []string{}
	if config.Cfg != nil {
		roots = append(roots, config.DataDir(), config.UploadDir())
	}
	for _, p := range strings.Split(os.Getenv("MB_ALLOWED_PATHS"), ",") {
		if p = strings.TrimSpace(p); p != "" && filepath.IsAbs(p) {
			roots = append(roots, p)
		}
	}
	if FnosMode() {
		shared, err := SharedAccessibleFolders()
		if err == nil {
			roots = append(roots, shared...)
		} else if len(roots) == 0 {
			return nil, err
		}
	}

	seen := map[string]bool{}
	out := []string{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		r := resolveExistingPath(root)
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, nil
}

type fnosAPIResponse struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func callFnosAPI(req string, data interface{}) (json.RawMessage, error) {
	token := os.Getenv("TRIM_API_TOKEN")
	if token == "" {
		return nil, errors.New("TRIM_API_TOKEN 未注入")
	}
	payload, err := json.Marshal(map[string]interface{}{
		"reqId":   strconv.FormatInt(time.Now().UnixNano(), 10),
		"req":     req,
		"appName": fnOSAppName,
		"data":    data,
	})
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", fnOSAPISocket)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fnOSAPIURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out fnosAPIResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("%s: %s", req, out.Msg)
	}
	return out.Data, nil
}

var (
	sharedFoldersMu    sync.Mutex
	sharedFoldersCache []string
	sharedFoldersAt    time.Time
)

// SharedAccessibleFolders 查询管理员为应用授权的共享目录，结果缓存 1 分钟。
func SharedAccessibleFolders() ([]string, error) {
	sharedFoldersMu.Lock()
	defer sharedFoldersMu.Unlock()
	if time.Since(sharedFoldersAt) < time.Minute && len(sharedFoldersCache) > 0 {
		return append([]string(nil), sharedFoldersCache...), nil
	}
	raw, err := callFnosAPI("trim.file.getSharedAccessibleFolders", struct{}{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	sharedFoldersCache = out.Paths
	sharedFoldersAt = time.Now()
	return append([]string(nil), sharedFoldersCache...), nil
}

// CheckUserACL 按飞牛当前使用用户的 uid 检查路径权限；未配置 MB_FNOS_UID 时跳过。
func CheckUserACL(uid int64, path string, access PathAccess) (bool, error) {
	raw, err := callFnosAPI("trim.file.checkUserACL", map[string]interface{}{"uid": uid, "path": path})
	if err != nil {
		return false, err
	}
	var items []struct {
		Path      string `json:"path"`
		Readable  bool   `json:"readable"`
		Writable  bool   `json:"writable"`
		Deletable bool   `json:"deletable"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return false, err
	}
	for _, item := range items {
		if item.Path != "" && item.Path != path {
			continue
		}
		switch access {
		case AccessWrite:
			return item.Writable, nil
		case AccessDelete:
			return item.Deletable, nil
		default:
			return item.Readable, nil
		}
	}
	return false, nil
}

func fnosUID() int64 {
	for _, key := range []string{"MB_FNOS_UID", "TRIM_UID"} {
		if v := os.Getenv(key); v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				return n
			}
		}
	}
	return 0
}
