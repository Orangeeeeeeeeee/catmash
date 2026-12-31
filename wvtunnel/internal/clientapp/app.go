package clientapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gzvpn/internal/tundev"
	"gzvpn/internal/tunnel"
	"gzvpn/internal/webvpn"
)

func Run(ctx context.Context, cfg Config, in *os.File, out io.Writer, logger *log.Logger) error {
	if err := cfg.Normalize(); err != nil {
		return err
	}
	if logger == nil {
		logger = log.Default()
	}
	prompter := newTerminalPrompter(in, out)
	var gatewayURL string
	var jar http.CookieJar
	var gatewayHTTP *http.Client
	if cfg.Mode == "direct" {
		gatewayURL = cfg.GatewayURL
		gatewayHTTP = &http.Client{Timeout: 30 * time.Second}
		logger.Printf("使用直连网关模式: %s", gatewayURL)
	} else {
		username := cfg.WebVPNUsername
		if username == "" {
			username = os.Getenv("WVTUN_WEBVPN_USERNAME")
		}
		if username == "" {
			var err error
			username, err = prompter.readLine("WebVPN 账号: ")
			if err != nil {
				return fmt.Errorf("读取账号失败: %w", err)
			}
		}
		if username == "" {
			return errors.New("WebVPN 账号不能为空")
		}
		password, err := resolvePassword(cfg, prompter)
		if err != nil {
			return err
		}
		wc, err := webvpn.NewClient(cfg.WebVPNBaseURL)
		if err != nil {
			return err
		}
		logger.Printf("正在登录 WebVPN: %s", cfg.WebVPNBaseURL)
		if err := wc.LoginInteractive(ctx, username, password, prompter); err != nil {
			return fmt.Errorf("WebVPN 登录失败: %w", err)
		}
		defer func() {
			logoutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := wc.Logout(logoutCtx); err != nil {
				logger.Printf("退出 WebVPN 会话失败: %v", err)
			}
		}()
		logger.Printf("正在检查 WebVPN 登录状态...")
		ok, err := wc.CheckSession(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("WebVPN 登录状态无效，请重新尝试")
		}
		logger.Printf("WebVPN 登录状态正常")
		encHost, err := webvpn.EncryptTarget(cfg.GatewayHost)
		if err != nil {
			return err
		}
		gatewayURL = wc.BaseURL() + "http-" + strconv.Itoa(cfg.GatewayPort) + "/" + encHost + "/wv/"
		jar = wc.HTTPClient().Jar
		gatewayHTTP = wc.GatewayHTTPClient()
		logger.Printf("正在检查路由器网关状态...")
		if err := checkGatewayHealth(ctx, gatewayHTTP, gatewayURL); err != nil {
			return err
		}
		logger.Printf("WebVPN 登录成功，路由器网关状态正常")
	}
	resolved, err := resolvePolicy(ctx, gatewayHTTP, gatewayURL, cfg.ClientID, cfg.Token, cfg.effectivePolicyCachePath(), logger)
	// A 429 on the very first policy fetch (no cache yet) is a transient rate
	// limit, not an authentication failure: keep retrying until the gateway
	// frees a replay slot or the user stops the client. 401/403 still exit.
	for errors.Is(err, tunnel.ErrRateLimited) {
		logger.Printf("拉取路由器策略被限流，1 秒后重试: %v", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
		resolved, err = resolvePolicy(ctx, gatewayHTTP, gatewayURL, cfg.ClientID, cfg.Token, cfg.effectivePolicyCachePath(), logger)
	}
	if err != nil {
		return err
	}
	policy := resolved.Policy
	// The gateway is authoritative for this client's virtual IP. Merge the
	// plain IPv4 it returns into the configured CIDR (keeping the prefix used
	// by the TUN address format), then revalidate local gateway/subnet
	// consistency. A missing field keeps the pairing- or cache-assigned IP.
	if resolved.VirtualIP != "" {
		if err := applyGatewayVirtualIP(&cfg, resolved.VirtualIP); err != nil {
			return fmt.Errorf("应用路由器下发的虚拟 IP 失败: %w", err)
		}
		logger.Printf("使用路由器下发的虚拟 IP: %s", cfg.VirtualIP)
	} else {
		logger.Printf("路由器未下发虚拟 IP，沿用本地虚拟 IP: %s", cfg.VirtualIP)
	}
	wsURL, err := wsURLFromGatewayBase(gatewayURL)
	if err != nil {
		return err
	}
	ep, err := tunnel.NewGatewayEndpoint(wsURL, cfg.ClientID, cfg.Token, jar)
	if err != nil {
		return err
	}
	vip, vipNet, err := net.ParseCIDR(cfg.VirtualIP)
	if err != nil {
		return err
	}
	dev, err := tundev.Open(cfg.TUNName, policy.MTU)
	if err != nil {
		return fmt.Errorf("创建 TUN 失败（Windows 需以管理员身份运行，并确认 wintun.dll 与程序在同一目录）: %w", err)
	}
	defer dev.Close()
	if err := tundev.Configure(dev.Name(), cfg.VirtualIP, policy.MTU); err != nil {
		return fmt.Errorf("配置 TUN 失败: %w", err)
	}
	addedRoutes := make([]string, 0, len(policy.Routes))
	for _, cidr := range policy.Routes {
		if err := tundev.AddRoute(dev.Name(), cidr, cfg.GatewayIP); err != nil {
			for _, done := range addedRoutes {
				_ = tundev.RemoveRoute(dev.Name(), done, cfg.GatewayIP)
			}
			return fmt.Errorf("添加路由 %s 失败: %w", cidr, err)
		}
		addedRoutes = append(addedRoutes, cidr)
	}
	defer func() {
		for _, cidr := range addedRoutes {
			_ = tundev.RemoveRoute(dev.Name(), cidr, cfg.GatewayIP)
		}
	}()
	if err := tundev.ConfigureDNS(dev.Name(), policy.DNS); err != nil {
		return fmt.Errorf("配置 TUN DNS 失败: %w", err)
	}
	logger.Printf("TUN %s 已就绪，地址 %s，MTU %d，路由 %v，DNS %v，网关 %s",
		dev.Name(), cfg.VirtualIP, policy.MTU, policy.Routes, policy.DNS, cfg.GatewayIP)
	client, err := tunnel.NewClient(dev, ep, vip.To4(), ep.EncKey(), logger, vipNet)
	if err != nil {
		return err
	}
	logger.Printf("隧道已启动，按 Ctrl+C 停止")
	if err := client.Run(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return fmt.Errorf("隧道运行失败: %w", err)
	}
	logger.Printf("隧道已停止")
	return nil
}

func resolvePassword(cfg Config, prompter *terminalPrompter) (string, error) {
	if cfg.WebVPNPassword != "" {
		return cfg.WebVPNPassword, nil
	}
	if cfg.WebVPNPasswordFile != "" {
		data, err := os.ReadFile(cfg.WebVPNPasswordFile)
		if err != nil {
			return "", fmt.Errorf("读取密码文件失败: %w", err)
		}
		value := strings.TrimRight(string(data), "\r\n")
		if value == "" {
			return "", errors.New("密码文件为空")
		}
		return value, nil
	}
	if value := os.Getenv("WVTUN_WEBVPN_PASSWORD"); value != "" {
		return value, nil
	}
	value, err := prompter.password("WebVPN 密码（输入不回显）: ")
	if err != nil {
		return "", err
	}
	if value == "" {
		return "", errors.New("WebVPN 密码不能为空")
	}
	return value, nil
}

// applyGatewayVirtualIP applies the plain IPv4 address delivered by the gateway
// to the local config. It keeps the CIDR prefix from the configured TUN
// address and revalidates that gateway_ip still belongs to that subnet. An
// empty assigned address leaves the local config untouched so older gateways
// and pairing-assigned addresses keep working.
func applyGatewayVirtualIP(cfg *Config, assigned string) error {
	if strings.TrimSpace(assigned) == "" {
		return nil
	}
	if err := applyAssignedIP(cfg, assigned); err != nil {
		return err
	}
	return cfg.normalize(true)
}

// wsURLFromGatewayBase maps the HTTP gateway URLs used for health/pairing to
// the WebSocket URL that carries tunnel traffic. The tunnel path is always
// .../wv/ws, whether accessed directly or through WebVPN's ws-<port> mapping.
func wsURLFromGatewayBase(gatewayURL string) (string, error) {
	u, err := url.Parse(gatewayURL)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("无效的网关地址 %q", gatewayURL)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("网关地址必须使用 http 或 https 协议: %q", gatewayURL)
	}
	if !strings.HasSuffix(u.Path, "/wv/") {
		return "", errors.New("网关地址必须以 /wv/ 结尾")
	}
	pathPrefix := strings.TrimSuffix(u.Path, "/wv/")
	segments := strings.Split(strings.Trim(pathPrefix, "/"), "/")
	for i, segment := range segments {
		if !strings.HasPrefix(segment, "http-") {
			continue
		}
		port := strings.TrimPrefix(segment, "http-")
		if port == "" {
			return "", fmt.Errorf("WebVPN 网关端口无效: %q", segment)
		}
		for _, r := range port {
			if r < '0' || r > '9' {
				return "", fmt.Errorf("WebVPN 网关端口无效: %q", segment)
			}
		}
		// WebVPN 的 WebSocket 端口映射使用 ws-<port> 路径段。
		segments[i] = "ws-" + port
		break
	}
	pathPrefix = strings.Join(segments, "/")
	if pathPrefix == "" {
		u.Path = "/wv/ws"
	} else {
		u.Path = "/" + pathPrefix + "/wv/ws"
	}
	u.RawPath = ""
	return u.String(), nil
}
