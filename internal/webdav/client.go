package webdav

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"ytb-dl-tool/internal/config"
	"ytb-dl-tool/internal/domain"
)

type ResourceInfo struct {
	Href        string
	Name        string
	RelPath     string
	IsDir       bool
	Size        int64
	ETag        string
	LastModTime string
}

type Client struct {
	baseURL    string
	username   string
	password   string
	httpClient *http.Client
	dirCacheMu sync.Mutex
	knownDirs  map[string]bool
}

func NewClient(cfg config.WebDAVConfig) (*Client, error) {
	rawBase := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if rawBase == "" {
		return nil, errors.New("WebDAV URL 未配置")
	}
	parsed, err := url.Parse(rawBase)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("无效的 WebDAV 地址：%s", cfg.URL)
	}
	return &Client{
		baseURL:  rawBase,
		username: cfg.Username,
		password: cfg.Password,
		httpClient: &http.Client{
			Transport: &http.Transport{
				MaxIdleConns:          10,
				IdleConnTimeout:       60 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		},
		knownDirs: map[string]bool{},
	}, nil
}

// Probe tests connectivity to remotePath within a short timeout without blocking startup.
func Probe(ctx context.Context, cfg config.WebDAVConfig) domain.WebDAVStatus {
	normPath, wasStripped := config.NormalizeFNOSWebDAVPath(cfg.RemotePath)
	if !cfg.Enabled || strings.TrimSpace(cfg.URL) == "" {
		return domain.WebDAVStatus{
			Configured:     false,
			Online:         false,
			Status:         "standby",
			URL:            cfg.URL,
			RemotePath:     normPath,
			PathNormalized: wasStripped,
			Message:        "未启用或未配置 WebDAV 归档目标",
		}
	}

	cli, err := NewClient(cfg)
	if err != nil {
		return domain.WebDAVStatus{
			Configured: true,
			Online:     false,
			Status:     "error",
			URL:        cfg.URL,
			RemotePath: normPath,
			Message:    err.Error(),
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	start := time.Now()
	info, statErr := cli.Stat(probeCtx, normPath)
	latency := time.Since(start).Milliseconds()

	if statErr != nil {
		var statusErr *httpStatusError
		if errors.As(statErr, &statusErr) {
			if statusErr.Code == http.StatusUnauthorized || statusErr.Code == http.StatusForbidden {
				return domain.WebDAVStatus{
					Configured: true,
					Online:     false,
					Status:     "error",
					URL:        cfg.URL,
					RemotePath: normPath,
					LatencyMs:  latency,
					Message:    fmt.Sprintf("WebDAV 鉴权失败 (HTTP %d)，请检查账号密码", statusErr.Code),
				}
			}
			if statusErr.Code == http.StatusNotFound {
				return domain.WebDAVStatus{
					Configured: true,
					Online:     false,
					Status:     "error",
					URL:        cfg.URL,
					RemotePath: normPath,
					LatencyMs:  latency,
					Message:    fmt.Sprintf("远端目录不存在 (HTTP 404)：%s", normPath),
				}
			}
		}
		// Network timeout / connection refused -> NAS #2 powered off (graceful standby, NOT error!)
		return domain.WebDAVStatus{
			Configured: true,
			Online:     false,
			Status:     "standby",
			URL:        cfg.URL,
			RemotePath: normPath,
			LatencyMs:  latency,
			Message:    "归档 NAS 当前离线待机（连接不可达，下载不受影响）",
		}
	}

	if !info.IsDir {
		return domain.WebDAVStatus{
			Configured: true,
			Online:     false,
			Status:     "error",
			URL:        cfg.URL,
			RemotePath: normPath,
			LatencyMs:  latency,
			Message:    "远端路径不是目录",
		}
	}

	return domain.WebDAVStatus{
		Configured:     true,
		Online:         true,
		Status:         "ready",
		URL:            cfg.URL,
		RemotePath:     normPath,
		PathNormalized: wasStripped,
		LatencyMs:      latency,
		Message:        fmt.Sprintf("在线就绪 (%d ms)", latency),
	}
}

type httpStatusError struct {
	Code int
	Op   string
	Path string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("WebDAV %s %s 返回 HTTP %d", e.Op, e.Path, e.Code)
}

func IsNotFound(err error) bool {
	var se *httpStatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

func (c *Client) buildURL(remotePath string, trailingSlash bool) string {
	cleaned := cleanRemotePath(remotePath)
	segments := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
	escaped := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	u := c.baseURL + "/" + strings.Join(escaped, "/")
	if trailingSlash && !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u
}

func (c *Client) newRequest(ctx context.Context, method, fullURL string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return nil, err
	}
	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	return req, nil
}

func (c *Client) Stat(ctx context.Context, remotePath string) (ResourceInfo, error) {
	items, err := c.propfind(ctx, remotePath, "0")
	if err != nil {
		return ResourceInfo{}, err
	}
	if len(items) == 0 {
		return ResourceInfo{}, &httpStatusError{Code: http.StatusNotFound, Op: "PROPFIND", Path: remotePath}
	}
	return items[0], nil
}

func (c *Client) ListDir(ctx context.Context, remotePath string) ([]ResourceInfo, error) {
	items, err := c.propfind(ctx, remotePath, "1")
	if err != nil {
		return nil, err
	}
	if len(items) <= 1 {
		return nil, nil
	}
	return items[1:], nil
}

func (c *Client) propfind(ctx context.Context, remotePath string, depth string) ([]ResourceInfo, error) {
	req, err := c.newRequest(ctx, "PROPFIND", c.buildURL(remotePath, false), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Depth", depth)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMultiStatus && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, &httpStatusError{Code: resp.StatusCode, Op: "PROPFIND", Path: remotePath}
	}

	rawXML, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return parseMultiStatus(rawXML)
}

func (c *Client) MkdirAll(ctx context.Context, remoteDir string) error {
	cleaned := cleanRemotePath(remoteDir)
	if cleaned == "/" {
		return nil
	}

	c.dirCacheMu.Lock()
	if c.knownDirs[cleaned] {
		c.dirCacheMu.Unlock()
		return nil
	}
	c.dirCacheMu.Unlock()

	if info, err := c.Stat(ctx, cleaned); err == nil && info.IsDir {
		c.dirCacheMu.Lock()
		c.knownDirs[cleaned] = true
		c.dirCacheMu.Unlock()
		return nil
	}

	parts := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
	cur := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		cur += "/" + part
		c.dirCacheMu.Lock()
		cached := c.knownDirs[cur]
		c.dirCacheMu.Unlock()
		if cached {
			continue
		}

		if info, err := c.Stat(ctx, cur); err == nil {
			if !info.IsDir {
				return fmt.Errorf("远端路径已存在且不是文件夹：%s", cur)
			}
			c.dirCacheMu.Lock()
			c.knownDirs[cur] = true
			c.dirCacheMu.Unlock()
			continue
		}

		req, err := c.newRequest(ctx, "MKCOL", c.buildURL(cur, true), nil)
		if err != nil {
			return err
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		// 201 Created or 405 Method Not Allowed (already created concurrently)
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusMethodNotAllowed && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
			return &httpStatusError{Code: resp.StatusCode, Op: "MKCOL", Path: cur}
		}
		c.dirCacheMu.Lock()
		c.knownDirs[cur] = true
		c.dirCacheMu.Unlock()
	}
	return nil
}

func (c *Client) GetBytes(ctx context.Context, remotePath string) ([]byte, error) {
	req, err := c.newRequest(ctx, http.MethodGet, c.buildURL(remotePath, false), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, &httpStatusError{Code: resp.StatusCode, Op: "GET", Path: remotePath}
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) GetStream(ctx context.Context, remotePath string) (io.ReadCloser, error) {
	req, err := c.newRequest(ctx, http.MethodGet, c.buildURL(remotePath, false), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return nil, &httpStatusError{Code: resp.StatusCode, Op: "GET", Path: remotePath}
	}
	return resp.Body, nil
}

func (c *Client) GetRange(ctx context.Context, remotePath string, offset int64, length int64) ([]byte, error) {
	if length <= 0 {
		return nil, nil
	}
	req, err := c.newRequest(ctx, http.MethodGet, c.buildURL(remotePath, false), nil)
	if err != nil {
		return nil, err
	}
	end := offset + length - 1
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, end))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusPartialContent {
		return io.ReadAll(resp.Body)
	}
	if resp.StatusCode == http.StatusOK {
		// Fallback if server ignored Range header on small file
		if offset > 0 {
			if _, err := io.CopyN(io.Discard, resp.Body, offset); err != nil {
				return nil, err
			}
		}
		buf := make([]byte, length)
		n, err := io.ReadFull(resp.Body, buf)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		return buf[:n], nil
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil, &httpStatusError{Code: resp.StatusCode, Op: "RANGE_GET", Path: remotePath}
}

func (c *Client) PutStream(ctx context.Context, remotePath string, r io.Reader, size int64, onProgress func(uploaded int64)) error {
	parentDir := path.Dir(cleanRemotePath(remotePath))
	if err := c.MkdirAll(ctx, parentDir); err != nil {
		return err
	}

	bodyReader := r
	if onProgress != nil {
		bodyReader = &progressReader{r: r, onProgress: onProgress}
	}

	req, err := c.newRequest(ctx, http.MethodPut, c.buildURL(remotePath, false), bodyReader)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &httpStatusError{Code: resp.StatusCode, Op: "PUT", Path: remotePath}
	}
	return nil
}

func (c *Client) Move(ctx context.Context, srcRemotePath, dstRemotePath string, overwrite bool) error {
	parentDir := path.Dir(cleanRemotePath(dstRemotePath))
	if err := c.MkdirAll(ctx, parentDir); err != nil {
		return err
	}
	req, err := c.newRequest(ctx, "MOVE", c.buildURL(srcRemotePath, false), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Destination", c.buildURL(dstRemotePath, false))
	if overwrite {
		req.Header.Set("Overwrite", "T")
	} else {
		req.Header.Set("Overwrite", "F")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &httpStatusError{Code: resp.StatusCode, Op: "MOVE", Path: srcRemotePath}
	}
	return nil
}

func (c *Client) Delete(ctx context.Context, remotePath string) error {
	req, err := c.newRequest(ctx, http.MethodDelete, c.buildURL(remotePath, false), nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode == http.StatusNotFound || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	return &httpStatusError{Code: resp.StatusCode, Op: "DELETE", Path: remotePath}
}

func (c *Client) PutBytesAtomic(ctx context.Context, remotePath string, data []byte) error {
	cleaned := cleanRemotePath(remotePath)
	pending := path.Join(path.Dir(cleaned), "."+path.Base(cleaned)+".ytb-pending")
	_ = c.Delete(ctx, pending)
	if err := c.PutStream(ctx, pending, bytes.NewReader(data), int64(len(data)), nil); err != nil {
		_ = c.Delete(ctx, pending)
		return err
	}
	if err := c.Move(ctx, pending, cleaned, true); err != nil {
		_ = c.Delete(ctx, pending)
		return err
	}
	return nil
}

type progressReader struct {
	r          io.Reader
	readTotal  int64
	lastEmit   time.Time
	onProgress func(int64)
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	if n > 0 {
		pr.readTotal += int64(n)
		now := time.Now()
		if now.Sub(pr.lastEmit) >= 120*time.Millisecond || err != nil {
			pr.lastEmit = now
			pr.onProgress(pr.readTotal)
		}
	}
	return n, err
}

func cleanRemotePath(p string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if norm == "" {
		return "/"
	}
	if !strings.HasPrefix(norm, "/") {
		norm = "/" + norm
	}
	return path.Clean(norm)
}

type davMultiStatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href     string        `xml:"href"`
	PropStat []davPropStat `xml:"propstat"`
}

type davPropStat struct {
	Status string  `xml:"status"`
	Prop   davProp `xml:"prop"`
}

type davProp struct {
	DisplayName   string          `xml:"displayname"`
	ContentLength string          `xml:"getcontentlength"`
	ETag          string          `xml:"getetag"`
	LastModified  string          `xml:"getlastmodified"`
	ResourceType  davResourceType `xml:"resourcetype"`
}

type davResourceType struct {
	Collection *struct{} `xml:"collection"`
}

func parseMultiStatus(raw []byte) ([]ResourceInfo, error) {
	var ms davMultiStatus
	if err := xml.Unmarshal(raw, &ms); err != nil {
		return nil, fmt.Errorf("解析 WebDAV XML 响应失败：%w", err)
	}
	out := make([]ResourceInfo, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		decodedHref, err := url.PathUnescape(r.Href)
		if err != nil {
			decodedHref = r.Href
		}
		if u, uErr := url.Parse(decodedHref); uErr == nil && u.Path != "" {
			decodedHref = u.Path
		}
		var chosen davProp
		foundOK := false
		for _, ps := range r.PropStat {
			if strings.Contains(ps.Status, "200") {
				chosen = ps.Prop
				foundOK = true
				break
			}
		}
		if !foundOK && len(r.PropStat) > 0 {
			chosen = r.PropStat[0].Prop
		}
		isDir := chosen.ResourceType.Collection != nil || strings.HasSuffix(r.Href, "/")
		var sz int64
		if chosen.ContentLength != "" {
			sz, _ = strconv.ParseInt(strings.TrimSpace(chosen.ContentLength), 10, 64)
		}
		cleaned := path.Clean("/" + strings.Trim(decodedHref, "/"))
		name := chosen.DisplayName
		if name == "" {
			name = path.Base(cleaned)
		}
		out = append(out, ResourceInfo{
			Href:        r.Href,
			Name:        name,
			RelPath:     cleaned,
			IsDir:       isDir,
			Size:        sz,
			ETag:        chosen.ETag,
			LastModTime: chosen.LastModified,
		})
	}
	return out, nil
}
