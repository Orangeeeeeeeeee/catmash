package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gzvpn/internal/proto"
)

const maxPolicyResponseBytes = 64 << 10

// FetchPolicy fetches the gateway-distributed tunnel policy using the client's
// signed gateway credentials. gatewayBaseURL is the HTTP gateway base ending
// in /wv/ (directly or through the WebVPN /http-<port>/<encoded-host>/ path).
// It must be called once when preparing a tunnel connection, not on a timer.
func FetchPolicy(ctx context.Context, client *http.Client, gatewayBaseURL, clientID, token string) (ConfigResponse, error) {
	if client == nil {
		return ConfigResponse{}, errors.New("缺少 HTTP 客户端")
	}
	if !idRE.MatchString(clientID) {
		return ConfigResponse{}, fmt.Errorf("客户端 ID 无效: %q", clientID)
	}
	if len(token) < 16 || len(token) > 512 {
		return ConfigResponse{}, errors.New("客户端令牌无效")
	}
	u, err := url.Parse(gatewayBaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || !strings.HasSuffix(u.Path, "/wv/") {
		return ConfigResponse{}, fmt.Errorf("无效的网关地址 %q", gatewayBaseURL)
	}
	configURL := *u
	configURL.Path = strings.TrimSuffix(u.Path, "/") + "/config"
	configURL.RawPath = ""
	configURL.RawQuery = ""
	configURL.Fragment = ""

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, configURL.String(), nil)
	if err != nil {
		return ConfigResponse{}, err
	}
	headers, err := proto.NewSignedHeaders(proto.MacKey(token), http.MethodGet, PathConfig, nil, time.Now())
	if err != nil {
		return ConfigResponse{}, fmt.Errorf("生成策略请求鉴权头失败: %w", err)
	}
	headers.Set(HeaderClient, clientID)
	headers.Set("Accept", "application/json")
	for key, values := range headers {
		req.Header[key] = values
	}

	// Never follow a login/error redirect: a policy response must be a direct
	// 200 from the gateway, otherwise the WebVPN session or path is wrong.
	httpClient := &http.Client{
		Transport: client.Transport,
		Jar:       client.Jar,
		Timeout:   client.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return ConfigResponse{}, fmt.Errorf("请求路由器策略失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPolicyResponseBytes+1))
	if err != nil {
		return ConfigResponse{}, fmt.Errorf("读取路由器策略响应失败: %w", err)
	}
	if len(body) > maxPolicyResponseBytes {
		return ConfigResponse{}, errors.New("路由器策略响应过大")
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return ConfigResponse{}, fmt.Errorf("路由器策略请求被重定向（HTTP %d），WebVPN 会话可能已过期或网关路径无效", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ConfigResponse{}, fmt.Errorf("%w（策略接口 HTTP 401）", ErrUnauthorized)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return ConfigResponse{}, fmt.Errorf("%w（策略接口 HTTP 429，Retry-After: %s）", ErrRateLimited, retryAfterText(resp))
	}
	if resp.StatusCode != http.StatusOK {
		text := strings.TrimSpace(string(body))
		if len(text) > 160 {
			text = text[:160] + "..."
		}
		if text == "" {
			text = "(空响应)"
		}
		return ConfigResponse{}, fmt.Errorf("路由器策略接口返回 HTTP %d: %s", resp.StatusCode, text)
	}
	var cfg ConfigResponse
	if err := json.Unmarshal(body, &cfg); err != nil {
		return ConfigResponse{}, fmt.Errorf("解析路由器策略响应失败: %w", err)
	}
	// virtual_ip is optional for backward compatibility with older gateways.
	// When present it must be a plain IPv4 address (no prefix length).
	if cfg.VirtualIP != "" {
		ip := net.ParseIP(strings.TrimSpace(cfg.VirtualIP))
		if ip == nil || ip.To4() == nil {
			return ConfigResponse{}, fmt.Errorf("路由器下发的虚拟 IP 无效: %q", cfg.VirtualIP)
		}
		cfg.VirtualIP = ip.To4().String()
	}
	cfg.Policy, err = cfg.Policy.Normalized(0)
	if err != nil {
		return ConfigResponse{}, fmt.Errorf("路由器下发的策略无效: %w", err)
	}
	return cfg, nil
}
