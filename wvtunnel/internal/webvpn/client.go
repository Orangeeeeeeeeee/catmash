package webvpn

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://webvpn.gzist.edu.cn/"
	UserAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body)
}

type Client struct {
	baseURL   string
	http      *http.Client
	userAgent string
}

func NewClient(baseURL string) (*Client, error) {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("解析 WebVPN 地址失败: %w", err)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("WebVPN 地址必须包含 http(s) 协议和主机名")
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		Proxy: nil,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &Client{
		baseURL: u.String(),
		http: &http.Client{
			Transport: transport,
			Jar:       jar,
		},
		userAgent: UserAgent,
	}, nil
}

func (c *Client) BaseURL() string {
	return c.baseURL
}

func (c *Client) HTTPClient() *http.Client {
	return c.http
}

// GatewayHTTPClient returns a client that shares the WebVPN cookie jar but
// does not follow redirects. Gateway paths behind an expired WebVPN session
// redirect to /wengine-vpn/failed; treating that as an error is much clearer
// than parsing the failed page as a gateway response.
func (c *Client) GatewayHTTPClient() *http.Client {
	return &http.Client{
		Transport: c.http.Transport,
		Jar:       c.http.Jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// CheckSession verifies that the current WebVPN cookie jar is an
// authenticated portal session. It never follows redirects, so an expired
// session (302 -> /login) is reported as false rather than as a portal page.
func (c *Client) CheckSession(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.GatewayHTTPClient().Do(req)
	if err != nil {
		return false, fmt.Errorf("检查 WebVPN 登录状态失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return false, fmt.Errorf("读取 WebVPN 会话页面失败: %w", err)
	}
	text := string(body)
	return strings.TrimSpace(text) != "" &&
		!strings.Contains(text, `id="login"`) &&
		!strings.Contains(text, `name="_csrf"`) &&
		(strings.Contains(text, "个人信息") || strings.Contains(text, "logout") || strings.Contains(text, "wengine-vpn")), nil
}

// Logout releases the WebVPN session. It is best-effort: pairing uses this
// after obtaining the gateway token so it does not leave an extra portal
// session behind.
func (c *Client) Logout(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"logout", nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("退出 WebVPN 失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

func (c *Client) origin() string {
	u, _ := url.Parse(c.baseURL)
	return u.Scheme + "://" + u.Host
}

func (c *Client) FetchLoginPage(ctx context.Context) (LoginPage, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"login", nil)
	if err != nil {
		return LoginPage{}, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return LoginPage{}, fmt.Errorf("获取登录页失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return LoginPage{}, fmt.Errorf("读取登录页失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return LoginPage{}, &HTTPError{Status: resp.StatusCode, Body: truncate(string(body), 300)}
	}
	return ParseLoginPage(string(body))
}

func (c *Client) Login(ctx context.Context, page LoginPage, username, password, captcha string) (LoginResponse, error) {
	encrypted, err := EncryptPassword(password)
	if err != nil {
		return LoginResponse{}, err
	}
	form := url.Values{}
	form.Set("_csrf", page.CSRF)
	form.Set("auth_type", "local")
	form.Set("username", username)
	form.Set("password", encrypted)
	form.Set("needCaptcha", strconv.FormatBool(page.NeedCaptcha))
	form.Set("captcha_id", page.CaptchaID)
	form.Set("captcha", captcha)
	return c.postLoginJSON(ctx, "do-login", form)
}

func (c *Client) ConfirmLogin(ctx context.Context) (LoginResponse, error) {
	return c.postLoginJSON(ctx, "do-confirm-login", url.Values{})
}

func (c *Client) postLoginJSON(ctx context.Context, path string, form url.Values) (LoginResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	encoded := form.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, strings.NewReader(encoded))
	if err != nil {
		return LoginResponse{}, err
	}
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Referer", c.baseURL+"login")
	req.Header.Set("Origin", c.origin())
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return LoginResponse{}, fmt.Errorf("提交登录请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return LoginResponse{}, fmt.Errorf("读取登录响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return LoginResponse{}, &HTTPError{Status: resp.StatusCode, Body: truncate(string(body), 300)}
	}
	return parseLoginResponse(string(body))
}

func (c *Client) FetchCaptcha(ctx context.Context, captchaID string) ([]byte, error) {
	if strings.TrimSpace(captchaID) == "" {
		return nil, errors.New("缺少验证码标识")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	u := c.baseURL + "captcha/" + url.PathEscape(captchaID+".png") +
		"?reload=" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	req.Header.Set("Referer", c.baseURL+"login")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("获取验证码失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取验证码失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &HTTPError{Status: resp.StatusCode, Body: truncate(string(body), 200)}
	}
	if len(body) == 0 {
		return nil, errors.New("验证码响应为空")
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "image/") {
		return nil, fmt.Errorf("验证码响应格式异常: %s", ct)
	}
	return body, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
