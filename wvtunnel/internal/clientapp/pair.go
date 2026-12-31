package clientapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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

	"gzvpn/internal/tunnel"
	"gzvpn/internal/webvpn"
)

var (
	pairingPollInterval = 2 * time.Second
	pairingWaitTimeout  = 5 * time.Minute
)

// PairInteractive signs in to WebVPN, verifies the WebVPN session and gateway
// health, then waits for the router administrator to approve this client. It
// returns a config containing the newly issued client token. Pairing always
// uses the WebVPN path, so the unauthenticated client cannot reach the LAN
// gateway directly.
func PairInteractive(ctx context.Context, cfg Config, in *os.File, out io.Writer, logger *log.Logger) (Config, error) {
	if err := cfg.NormalizeForPairing(); err != nil {
		return cfg, err
	}
	if cfg.Mode != "webvpn" {
		return cfg, errors.New("配对只支持 webvpn 模式")
	}
	if logger == nil {
		logger = log.Default()
	}
	prompter := newTerminalPrompter(in, out)
	username := cfg.WebVPNUsername
	if username == "" {
		username = os.Getenv("WVTUN_WEBVPN_USERNAME")
	}
	if username == "" {
		var err error
		username, err = prompter.readLine("WebVPN 账号: ")
		if err != nil {
			return cfg, fmt.Errorf("读取 WebVPN 账号失败: %w", err)
		}
		username = strings.TrimSpace(username)
	}
	if username == "" {
		return cfg, errors.New("WebVPN 账号不能为空")
	}
	password, err := resolvePassword(cfg, prompter)
	if err != nil {
		return cfg, err
	}
	wc, err := webvpn.NewClient(cfg.WebVPNBaseURL)
	if err != nil {
		return cfg, err
	}
	logger.Printf("正在登录 WebVPN: %s", cfg.WebVPNBaseURL)
	if err := wc.LoginInteractive(ctx, username, password, prompter); err != nil {
		return cfg, fmt.Errorf("WebVPN 登录失败: %w", err)
	}
	defer func() {
		lctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := wc.Logout(lctx); err != nil {
			logger.Printf("退出 WebVPN 配对会话失败: %v", err)
		} else {
			logger.Printf("已退出 WebVPN 配对会话")
		}
	}()
	logger.Printf("正在检查 WebVPN 登录状态...")
	ok, err := wc.CheckSession(ctx)
	if err != nil {
		return cfg, err
	}
	if !ok {
		return cfg, errors.New("WebVPN 登录状态无效，请重新尝试")
	}
	logger.Printf("WebVPN 登录状态正常")
	encHost, err := webvpn.EncryptTarget(cfg.GatewayHost)
	if err != nil {
		return cfg, err
	}
	gatewayBase := wc.BaseURL() + "http-" + strconv.Itoa(cfg.GatewayPort) + "/" + encHost + "/wv/"
	gatewayHTTP := wc.GatewayHTTPClient()
	if err := checkGatewayHealth(ctx, gatewayHTTP, gatewayBase); err != nil {
		return cfg, err
	}
	logger.Printf("路由器网关状态正常，正在检查配对状态...")
	// If this device already has a token, verify it via signed /wv/config
	// instead of polling /wv/pair/status (which only releases tokens once and
	// returns 409 for already-paired devices).
	if strings.TrimSpace(cfg.Token) != "" {
		resolved, err := tunnel.FetchPolicy(ctx, gatewayHTTP, gatewayBase, cfg.ClientID, cfg.Token)
		if err == nil {
			if resolved.VirtualIP != "" {
				if err := applyAssignedIP(&cfg, resolved.VirtualIP); err != nil {
					return cfg, err
				}
			}
			cfg.WebVPNUsername = username
			cfg.WebVPNPassword = password
			if err := cfg.Normalize(); err != nil {
				return cfg, fmt.Errorf("配置参数无效: %w", err)
			}
			logger.Printf("现有访问令牌有效，无需重新配对，虚拟 IP: %s", cfg.VirtualIP)
			return cfg, nil
		}
		if !errors.Is(err, tunnel.ErrUnauthorized) {
			return cfg, fmt.Errorf("校验现有访问令牌失败: %w", err)
		}
		logger.Printf("现有访问令牌已失效，正在重新发起配对审批...")
	}
	token, virtualIP, err := waitForPairing(ctx, gatewayHTTP, gatewayBase, cfg.ClientID, pairingPollInterval, pairingWaitTimeout, logger)
	if err != nil {
		return cfg, err
	}
	if err := applyAssignedIP(&cfg, virtualIP); err != nil {
		return cfg, err
	}
	cfg.Token = token
	// Remember the credentials used for pairing so the following tunnel
	// process can sign in without asking again. They are never logged.
	cfg.WebVPNUsername = username
	cfg.WebVPNPassword = password
	if err := cfg.Normalize(); err != nil {
		return cfg, fmt.Errorf("路由器返回的配对参数无效: %w", err)
	}
	logger.Printf("审批通过，已获得访问令牌，虚拟 IP: %s", cfg.VirtualIP)
	return cfg, nil
}

func checkGatewayHealth(ctx context.Context, client *http.Client, gatewayBase string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gatewayBase+"health", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("检查路由器网关状态失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return fmt.Errorf("读取网关状态失败: %w", err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return fmt.Errorf("WebVPN 会话可能已过期，网关返回 HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("路由器网关状态异常（HTTP %d）：%s", resp.StatusCode, responseSnippet(body))
	}
	var health struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(body, &health); err != nil || !health.OK {
		return fmt.Errorf("路由器网关健康检查响应无效：%s", responseSnippet(body))
	}
	return nil
}

func generatePairCode() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func waitForPairing(ctx context.Context, client *http.Client, gatewayBase, clientID string, interval, timeout time.Duration, logger *log.Logger) (string, string, error) {
	if interval <= 0 {
		interval = pairingPollInterval
	}
	if timeout <= 0 {
		timeout = pairingWaitTimeout
	}
	pairCode, err := generatePairCode()
	if err != nil {
		return "", "", fmt.Errorf("生成配对码失败: %w", err)
	}
	pairURL := gatewayBase + "pair/status?id=" + url.QueryEscape(clientID)
	deadline := time.Now().Add(timeout)
	announced := false
	for {
		token, virtualIP, approved, retryable, err := queryPairStatus(ctx, client, pairURL, pairCode)
		if err != nil {
			if !retryable || time.Now().After(deadline) {
				return "", "", err
			}
			if logger != nil {
				logger.Printf("审批查询暂时失败（将自动重试）: %v", err)
			}
			select {
			case <-ctx.Done():
				return "", "", ctx.Err()
			case <-time.After(interval):
			}
			continue
		}
		if approved {
			if strings.TrimSpace(token) == "" {
				return "", "", errors.New("路由器已批准，但未返回访问令牌")
			}
			return token, virtualIP, nil
		}
		if !announced {
			if logger != nil {
				logger.Printf("已提交审批请求，请在路由器 LuCI 中批准设备 %s（最多等待 %s）", clientID, timeout.Round(time.Second))
			}
			announced = true
		}
		if time.Now().After(deadline) {
			return "", "", fmt.Errorf("等待路由器审批超时：请确认已在 LuCI 中批准设备 %s", clientID)
		}
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(interval):
		}
	}
}

func queryPairStatus(ctx context.Context, client *http.Client, pairURL, pairCode string) (string, string, bool, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pairURL, nil)
	if err != nil {
		return "", "", false, false, err
	}
	if pairCode != "" {
		req.Header.Set(tunnel.HeaderPairCode, pairCode)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", false, true, fmt.Errorf("查询路由器审批状态失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", false, true, fmt.Errorf("读取路由器审批响应失败: %w", err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return "", "", false, false, fmt.Errorf("WebVPN 会话可能已过期，查询审批状态返回 HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusConflict {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &msg)
		if strings.TrimSpace(msg.Message) != "" {
			return "", "", false, false, errors.New(msg.Message)
		}
		return "", "", false, false, errors.New("该设备已完成配对；如需重新领取令牌，请在路由器上删除该设备后重新配对")
	}
	if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout {
		return "", "", false, true, fmt.Errorf("路由器网关暂不可用（HTTP %d），可能正在重启", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", false, false, fmt.Errorf("路由器审批接口异常（HTTP %d）：%s", resp.StatusCode, responseSnippet(body))
	}
	var status struct {
		Approved  bool   `json:"approved"`
		Token     string `json:"token"`
		VirtualIP string `json:"virtual_ip"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		return "", "", false, false, fmt.Errorf("解析路由器审批响应失败: %w", err)
	}
	return status.Token, status.VirtualIP, status.Approved, false, nil
}

func applyAssignedIP(cfg *Config, assigned string) error {
	text := strings.TrimSpace(assigned)
	if text == "" {
		return nil
	}
	if cut := strings.IndexByte(text, '/'); cut >= 0 {
		text = text[:cut]
	}
	ip := net.ParseIP(text)
	if ip == nil || ip.To4() == nil {
		return fmt.Errorf("路由器返回的虚拟 IP 无效: %q", assigned)
	}
	_, network, err := net.ParseCIDR(cfg.VirtualIP)
	if err != nil {
		return err
	}
	ones, _ := network.Mask.Size()
	cfg.VirtualIP = ip.To4().String() + "/" + strconv.Itoa(ones)
	return nil
}

func responseSnippet(body []byte) string {
	text := strings.TrimSpace(string(body))
	if len(text) > 160 {
		text = text[:160] + "..."
	}
	if text == "" {
		return "(空响应)"
	}
	return text
}
