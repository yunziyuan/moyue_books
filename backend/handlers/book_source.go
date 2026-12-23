package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"my-books/backend/config"
	"my-books/backend/middleware"
	"my-books/backend/models"
	"my-books/backend/services"
	"my-books/backend/services/booksource"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const settingBookSourcesEnabled = "book_sources.enabled"

// bookSourceDTO 下发给前端的书源信息（凭据仅回显 has_auth）
type bookSourceDTO struct {
	ID             uint   `json:"id,omitempty"`
	Key            string `json:"key"` // 统一键：内置源为 ID 字符串，自定义源为数字 ID 字符串
	Builtin        bool   `json:"builtin"`
	Name           string `json:"name"`
	URL            string `json:"url"`
	Kind           string `json:"kind"`
	Enabled        bool   `json:"enabled"`
	HasAuth        bool   `json:"has_auth"`
	Description     string `json:"description,omitempty"`
	SupportsBrowse bool   `json:"supports_browse"`
	SupportsSearch bool   `json:"supports_search"`
	CanImport      bool   `json:"can_import"`
}

func builtinDTO(b booksource.BuiltinInfo, enabled bool) bookSourceDTO {
	return bookSourceDTO{
		Key:            b.ID,
		Builtin:        true,
		Name:           b.Name,
		URL:            b.URL,
		Kind:           b.Kind,
		Enabled:        enabled,
		Description:     b.Description,
		SupportsBrowse: b.SupportsBrowse,
		SupportsSearch: b.SupportsSearch,
		CanImport:      b.CanImport,
	}
}

func customDTO(s models.BookSource) bookSourceDTO {
	return bookSourceDTO{
		ID:             s.ID,
		Key:            fmt.Sprintf("%d", s.ID),
		Builtin:        false,
		Name:           s.Name,
		URL:            s.URL,
		Kind:           s.Kind,
		Enabled:        s.Enabled,
		HasAuth:        s.Username != "" || s.Password != "",
		SupportsBrowse: true,
		SupportsSearch: true,
		CanImport:      true,
	}
}

// loadBookSourceEnabled 读取用户对内置书源的启用配置
func loadBookSourceEnabled(uid uint) map[string]bool {
	enabled := map[string]bool{}
	for _, b := range booksource.Builtins {
		enabled[b.ID] = b.DefaultEnabled
	}
	var setting models.Setting
	if err := config.DB.Where("user_id = ? AND key = ?", uid, settingBookSourcesEnabled).First(&setting).Error; err != nil {
		return enabled
	}
	var saved map[string]bool
	if err := json.Unmarshal([]byte(setting.Value), &saved); err != nil {
		return enabled
	}
	for k, v := range saved {
		enabled[k] = v
	}
	return enabled
}

func saveBookSourceEnabled(uid uint, enabled map[string]bool) {
	val, _ := json.Marshal(enabled)
	var setting models.Setting
	err := config.DB.Where("user_id = ? AND key = ?", uid, settingBookSourcesEnabled).First(&setting).Error
	if err == nil {
		config.DB.Model(&setting).Update("value", string(val))
		return
	}
	config.DB.Create(&models.Setting{UserID: uid, Key: settingBookSourcesEnabled, Value: string(val)})
}

func userCustomSources(uid uint) []models.BookSource {
	var list []models.BookSource
	config.DB.Where("user_id = ?", uid).Order("id ASC").Find(&list)
	return list
}

// ListBookSources 返回内置公开书源与当前用户的自定义 OPDS 书源
func ListBookSources(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	enabled := loadBookSourceEnabled(uid)
	builtin := make([]bookSourceDTO, 0, len(booksource.Builtins))
	for _, b := range booksource.Builtins {
		builtin = append(builtin, builtinDTO(b, enabled[b.ID]))
	}
	custom := []bookSourceDTO{}
	for _, s := range userCustomSources(uid) {
		custom = append(custom, customDTO(s))
	}
	c.JSON(http.StatusOK, gin.H{"builtin": builtin, "custom": custom})
}

// UpdateBookSourceEnabled 更新内置 / 自定义书源的启用状态
func UpdateBookSourceEnabled(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	var body struct {
		Enabled map[string]bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled 不能为空"})
		return
	}
	enabled := loadBookSourceEnabled(uid)
	hasBuiltin := false
	for _, b := range booksource.Builtins {
		if v, ok := body.Enabled[b.ID]; ok {
			enabled[b.ID] = v
			hasBuiltin = true
		}
	}
	if hasBuiltin {
		saveBookSourceEnabled(uid, enabled)
	}
	for idStr, v := range body.Enabled {
		id, err := strconv.ParseUint(idStr, 10, 64)
		if err != nil {
			continue
		}
		config.DB.Model(&models.BookSource{}).
			Where("user_id = ? AND id = ?", uid, id).
			Update("enabled", v)
	}
	ListBookSources(c)
}

var schemeRE = regexp.MustCompile(`(?i)^https?://`)

// splitURLCredentials 拆出 URL 中内嵌的 user:pass@
func splitURLCredentials(raw string) (cleanURL, username, password string) {
	if !schemeRE.MatchString(raw) {
		raw = "https://" + strings.TrimLeft(raw, "/")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw, "", ""
	}
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
		u.User = nil
	}
	return strings.TrimRight(u.String(), "/"), username, password
}

func normalizeSourceURL(raw string) (string, error) {
	clean, _, _ := splitURLCredentials(raw)
	u, err := url.Parse(clean)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("请输入有效的 http(s) OPDS 地址")
	}
	return clean, nil
}

func findCustomSource(uid uint, id uint) (models.BookSource, error) {
	var s models.BookSource
	if err := config.DB.Where("user_id = ? AND id = ?", uid, id).First(&s).Error; err != nil {
		return s, errors.New("book source not found")
	}
	return s, nil
}

// CreateBookSource 添加自定义 OPDS 书源
func CreateBookSource(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	var body struct {
		Name     string `json:"name"`
		URL      string `json:"url"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	cleanURL, uName, uPass := splitURLCredentials(strings.TrimSpace(body.URL))
	norm, err := normalizeSourceURL(cleanURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if body.Username == "" && body.Password == "" {
		body.Username, body.Password = uName, uPass
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = hostOfURL(norm)
	}
	var existing models.BookSource
	if err := config.DB.Where("user_id = ? AND url = ?", uid, norm).First(&existing).Error; err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "该书源已存在", "id": existing.ID})
		return
	}
	source := models.BookSource{
		UserID:   uid,
		Name:     name,
		URL:      norm,
		Kind:     booksource.KindOPDS,
		Enabled:  true,
		Username: strings.TrimSpace(body.Username),
		Password: body.Password,
	}
	if err := config.DB.Create(&source).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save book source"})
		return
	}
	c.JSON(http.StatusCreated, customDTO(source))
}

// UpdateBookSource 编辑自定义书源；password 为 null 表示不修改，空串表示清除
func UpdateBookSource(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	source, err := findCustomSource(uid, uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "book source not found"})
		return
	}
	oldRef := customSourceRef(source)
	var body struct {
		Name     *string `json:"name"`
		URL      *string `json:"url"`
		Username *string `json:"username"`
		Password *string `json:"password"`
		Enabled  *bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	if body.Name != nil {
		if n := strings.TrimSpace(*body.Name); n != "" {
			source.Name = n
		}
	}
	if body.URL != nil {
		cleanURL, uName, uPass := splitURLCredentials(strings.TrimSpace(*body.URL))
		norm, err := normalizeSourceURL(cleanURL)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		var dup models.BookSource
		if err := config.DB.Where("user_id = ? AND url = ? AND id <> ?", uid, norm, source.ID).First(&dup).Error; err == nil {
			c.JSON(http.StatusConflict, gin.H{"error": "该书源已存在"})
			return
		}
		source.URL = norm
		if body.Username == nil && body.Password == nil && uName != "" {
			source.Username = uName
			source.Password = uPass
		}
	}
	if body.Username != nil {
		source.Username = strings.TrimSpace(*body.Username)
	}
	if body.Password != nil {
		source.Password = *body.Password
	}
	if body.Enabled != nil {
		source.Enabled = *body.Enabled
	}
	if err := config.DB.Save(&source).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update book source"})
		return
	}
	booksource.ForgetTemplate(oldRef)
	booksource.ForgetTemplate(customSourceRef(source))
	c.JSON(http.StatusOK, customDTO(source))
}

// DeleteBookSource 删除自定义书源
func DeleteBookSource(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	source, err := findCustomSource(uid, uint(id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "book source not found"})
		return
	}
	config.DB.Delete(&source)
	booksource.ForgetTemplate(customSourceRef(source))
	c.Status(http.StatusNoContent)
}

// TestBookSource 测试书源连通性与搜索能力（可测试尚未保存的地址）
func TestBookSource(c *gin.Context) {
	var body struct {
		URL      string `json:"url"`
		Username string `json:"username"`
		Password string `json:"password"`
		ID       uint   `json:"id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	var ref booksource.SourceRef
	if body.ID > 0 {
		source, err := findCustomSource(middleware.CurrentUserID(c), body.ID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "book source not found"})
			return
		}
		ref = customSourceRef(source)
	} else {
		clean, uName, uPass := splitURLCredentials(strings.TrimSpace(body.URL))
		norm, err := normalizeSourceURL(clean)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		username, password := body.Username, body.Password
		if username == "" && password == "" {
			username, password = uName, uPass
		}
		ref = booksource.SourceRef{ID: "test", Name: hostOfURL(norm), URL: norm, Kind: booksource.KindOPDS, Username: username, Password: password}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	res, err := booksource.TestSource(ctx, ref)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func customSourceRef(s models.BookSource) booksource.SourceRef {
	kind := s.Kind
	if kind == "" {
		kind = booksource.KindOPDS
	}
	return booksource.SourceRef{
		ID:       fmt.Sprintf("%d", s.ID),
		Name:     s.Name,
		URL:      s.URL,
		Kind:     kind,
		Username: s.Username,
		Password: s.Password,
	}
}

// resolveSourceRefs 将请求中选定的书源 ID（或默认启用集合）解析为 SourceRef 列表
func resolveSourceRefs(uid uint, ids []string) []booksource.SourceRef {
	want := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			want[id] = true
		}
	}
	useExplicit := len(want) > 0
	enabled := loadBookSourceEnabled(uid)
	refs := []booksource.SourceRef{}
	for _, b := range booksource.Builtins {
		if (useExplicit && want[b.ID]) || (!useExplicit && enabled[b.ID]) {
			refs = append(refs, booksource.SourceRef{ID: b.ID, Name: b.Name, URL: b.URL, Kind: b.Kind})
		}
	}
	for _, s := range userCustomSources(uid) {
		id := fmt.Sprintf("%d", s.ID)
		if (useExplicit && want[id]) || (!useExplicit && s.Enabled) {
			refs = append(refs, customSourceRef(s))
		}
	}
	return refs
}

func findSourceRef(uid uint, sourceID string) (booksource.SourceRef, error) {
	if b, ok := booksource.BuiltinByID(sourceID); ok {
		return booksource.SourceRef{ID: b.ID, Name: b.Name, URL: b.URL, Kind: b.Kind}, nil
	}
	id, err := strconv.ParseUint(sourceID, 10, 64)
	if err == nil {
		s, err := findCustomSource(uid, uint(id))
		if err == nil {
			return customSourceRef(s), nil
		}
	}
	return booksource.SourceRef{}, errors.New("book source not found")
}

// SearchBookSources 统一搜书：并行查询所选书源，单源失败隔离
func SearchBookSources(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	refs := resolveSourceRefs(middleware.CurrentUserID(c), strings.Split(c.Query("sources"), ","))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 {
		limit = 24
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 35*time.Second)
	defer cancel()
	c.JSON(http.StatusOK, booksource.SearchAll(ctx, refs, query, limit))
}

// BrowseBookSource 浏览 OPDS 目录 / 书源内搜索 / 加载下一页
func BrowseBookSource(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	ref, err := findSourceRef(uid, c.Query("source_id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "book source not found"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	page, err := booksource.Browse(ctx, ref, c.Query("url"), strings.TrimSpace(c.Query("q")))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": booksourceFriendlyError(err)})
		return
	}
	c.JSON(http.StatusOK, page)
}

func booksourceFriendlyError(err error) string {
	var he *booksource.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusUnauthorized {
		return "书源需要账号授权"
	}
	return err.Error()
}

// BookSourceFormats 懒加载出版物的下载格式（当前用于 Internet Archive metadata）
func BookSourceFormats(c *gin.Context) {
	sourceID := c.Query("source_id")
	pubID := c.Query("pub_id")
	if sourceID != booksource.KindArchive {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该书源无需单独获取下载格式"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	acqs, err := booksource.ArchiveFormats(ctx, pubID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法获取下载格式"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"acquisitions": acqs})
}

// importSourceRequest 下载并导入请求
type importSourceRequest struct {
	SourceID    string `json:"source_id"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Description string `json:"description"`
	Href        string `json:"href"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Category    string `json:"category"`
}

// ImportBookFromSource 从公开书源下载书籍并导入本地书架
func ImportBookFromSource(c *gin.Context) {
	uid := middleware.CurrentUserID(c)
	var body importSourceRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数无效"})
		return
	}
	ref, err := findSourceRef(uid, body.SourceID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "book source not found"})
		return
	}
	data, ext, err := booksource.FetchAcquisition(c.Request.Context(), ref, booksource.Acquisition{
		Href: body.Href, Type: body.Type, Label: body.Label,
	})
	if err != nil {
		log.Printf("[booksource] fetch acquisition failed: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "下载失败：" + err.Error()})
		return
	}

	sum := sha256.Sum256(data)
	fileHash := hex.EncodeToString(sum[:])
	var existing models.Book
	if err := config.DB.Where("user_id = ? AND file_path LIKE ?", uid, "%"+fileHash+"%").First(&existing).Error; err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "file already exists", "book_id": existing.ID})
		return
	}

	uniqueName := fileHash + "_" + uuid.New().String() + ext
	savePath := filepath.Join(config.UploadDir(), "books", uniqueName)
	if err := os.MkdirAll(filepath.Dir(savePath), 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to prepare upload dir"})
		return
	}
	if err := os.WriteFile(savePath, data, 0644); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save file"})
		return
	}
	if ext == ".md" || ext == ".txt" {
		titleForConv := strings.TrimSpace(body.Title)
		if titleForConv == "" {
			titleForConv = strings.TrimSuffix(filepath.Base(body.Href), ext)
		}
		finalPath, finalExt, convErr := maybeConvertToEpub(savePath, titleForConv)
		if convErr != nil {
			os.Remove(savePath)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to convert text to epub"})
			return
		}
		savePath, ext = finalPath, finalExt
	}

	stat, _ := os.Stat(savePath)
	meta, metaErr := services.ExtractMetadata(savePath)
	if metaErr != nil || meta == nil {
		meta = &services.BookMetadata{}
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = meta.Title
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(savePath), ext)
	}
	authors := meta.Authors
	if author := strings.TrimSpace(body.Author); author != "" {
		authors = []string{author}
	}
	desc := meta.Description
	if body.Description != "" {
		desc = body.Description
	}
	authorsJSON, _ := json.Marshal(authors)
	tagsJSON, _ := json.Marshal(meta.Tags)
	coverPath := extractBookCover(savePath, ext, meta)
	if coverPath == "" {
		coverPath = generateTextCover(title)
	}

	book := models.Book{
		UserID:      uid,
		Title:       title,
		Authors:     string(authorsJSON),
		Description: desc,
		Publisher:   meta.Publisher,
		PublishDate: meta.PublishDate,
		Language:    meta.Language,
		ISBN:        meta.ISBN,
		Tags:        string(tagsJSON),
		Series:      meta.Series,
		SeriesIndex: meta.SeriesIndex,
		Category:    strings.TrimSpace(body.Category),
		FilePath:    savePath,
		CoverPath:   coverPath,
		FileType:    strings.TrimPrefix(ext, "."),
		FileSize:    stat.Size(),
		Pages:       meta.Pages,
	}
	if err := config.DB.Create(&book).Error; err != nil {
		os.Remove(savePath)
		if coverPath != "" {
			os.Remove(coverPath)
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save to database"})
		return
	}
	go ParseAndStoreTOC(book)
	c.JSON(http.StatusCreated, book)
}

// BookSourceCover 代理公开书源封面，避免浏览器跨域/混合内容限制
func BookSourceCover(c *gin.Context) {
	raw := c.Query("url")
	if raw == "" {
		c.Status(http.StatusBadRequest)
		return
	}
	uid := middleware.CurrentUserID(c)
	hosts := booksource.BuiltinHosts()
	var auth booksource.Auth
	for _, s := range userCustomSources(uid) {
		h := hostOfURL(s.URL)
		if h != "" {
			hosts[h] = true
		}
		if h != "" && hostOfURL(raw) == h {
			auth = booksource.Auth{Username: s.Username, Password: s.Password}
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	data, contentType, err := fetchBookSourceCover(ctx, raw, auth, hosts)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, contentType, data)
}

func fetchBookSourceCover(ctx context.Context, raw string, auth booksource.Auth, hosts map[string]bool) ([]byte, string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "", errors.New("invalid cover url")
	}
	if !hosts[strings.ToLower(u.Host)] {
		return nil, "", errors.New("cover host not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "MoyueBooks/1.0")
	if auth.Username != "" || auth.Password != "" {
		req.SetBasicAuth(auth.Username, auth.Password)
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			return errors.New("redirect not allowed for cover")
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", errors.New("cover fetch failed")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, "", err
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func hostOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}
