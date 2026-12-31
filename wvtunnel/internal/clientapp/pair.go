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
	pairingWaitTimeout  = 15 * time.Minute
	pairingBackoffMax   = 10 * time.Second
)

var (
	errPairCodeConflict  = errors.New("pair_code_conflict")
	errPairAlreadyPaired = errors.New("already_paired")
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

type pairStatusReply struct {
	Approved  bool
	Token     string
	VirtualIP string
	PairHint  string
	Code      string
	Message   string
	Expired   bool
}

func waitForPairing(ctx context.Context, client *http.Client, gatewayBase, clientID string, interval, timeout time.Duration, logger *log.Logger) (string, string, error) {
	if interval <= 0 {
		interval = pairingPollInterval
	}
	if timeout <= 0 {
		timeout = pairingWaitTimeout
	}
	maxBackoff := pairingBackoffMax
	if maxBackoff < interval {
		maxBackoff = interval
	}
	pairCode, err := generatePairCode()
	if err != nil {
		return "", "", fmt.Errorf("生成配对码失败: %w", err)
	}
	pairURL := gatewayBase + "pair/status?id=" + url.QueryEscape(clientID)
	deadline := time.Now().Add(timeout)
	backoff := interval
	announced := false
	lastHint := ""
	announce := func(hint string) {
		if logger == nil {
			return
		}
		if !announced {
			if hint != "" {
				logger.Printf("已提交审批请求，请在路由器 LuCI 中批准设备 %s（最多等待 %s）；配对码指纹 pair_hint=%s，请与路由器上显示的值核对", clientID, timeout.Round(time.Second), hint)
			} else {
				logger.Printf("已提交审批请求，请在路由器 LuCI 中批准设备 %s（最多等待 %s）", clientID, timeout.Round(time.Second))
			}
			announced = true
		} else if hint != "" && hint != lastHint {
			logger.Printf("路由器上的配对码指纹已更新：pair_hint=%s，请核对后再批准", hint)
		}
		if hint != "" {
			lastHint = hint
		}
	}
	sleep := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
	for {
		reply, retryable, retryAfter, err := queryPairStatus(ctx, client, pairURL, pairCode)
		if err != nil {
			if errors.Is(err, errPairCodeConflict) {
				// 该设备 ID 在 pending TTL 内已被另一个配对码占用。规范要求
				// 保持当前配对码不变，继续退避轮询同一设备 ID；旧 pending
				// 过期或被管理员拒绝后，当前请求会被自动接受，不能换码导致
				// 管理员看到的 pair_hint 不断变化。
				if logger != nil {
					logger.Printf("设备 ID 正被另一个配对请求占用，保持配对码等待原请求过期（设备 %s）", clientID)
				}
				if time.Now().After(deadline) {
					return "", "", fmt.Errorf("等待路由器审批超时：设备 %s 的待审批请求仍被其他配对码占用，请稍后重试或在路由器上拒绝旧请求", clientID)
				}
				wait := backoff
				if retryAfter > wait {
					wait = retryAfter
					if wait > maxBackoff {
						wait = maxBackoff
					}
				}
				if err := sleep(wait); err != nil {
					return "", "", err
				}
				backoff *= 2
				if backoff > maxBackoff {
					backoff = maxBackoff
				}
				continue
			}
			if errors.Is(err, errPairAlreadyPaired) {
				if !retryable {
					msg := err.Error()
					if strings.TrimSpace(msg) == "" || msg == errPairAlreadyPaired.Error() {
						msg = "该设备已完成配对；如需重新领取令牌，请在路由器上删除该设备后重新配对"
					}
					return "", "", errors.New(msg)
				}
			}
			if !retryable || time.Now().After(deadline) {
				return "", "", err
			}
			if logger != nil {
				logger.Printf("审批查询暂时失败（将自动重试）: %v", err)
			}
			wait := backoff
			if retryAfter > wait {
				wait = retryAfter
				if wait > maxBackoff {
					wait = maxBackoff
				}
			}
			if err := sleep(wait); err != nil {
				return "", "", err
			}
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			continue
		}
		if reply.Expired {
			announce(reply.PairHint)
			if logger != nil {
				logger.Printf("配对请求已过期，路由器将保留待审批记录，继续等待重新批准（pair_hint=%s）", reply.PairHint)
			}
			backoff = interval
			if time.Now().After(deadline) {
				return "", "", fmt.Errorf("等待路由器审批超时：请确认已在 LuCI 中批准设备 %s", clientID)
			}
			if err := sleep(interval); err != nil {
				return "", "", err
			}
			continue
		}
		if reply.Approved {
			if strings.TrimSpace(reply.Token) == "" {
				return "", "", errors.New("路由器已批准，但未返回访问令牌")
			}
			return reply.Token, reply.VirtualIP, nil
		}
		announce(reply.PairHint)
		backoff = interval
		if time.Now().After(deadline) {
			return "", "", fmt.Errorf("等待路由器审批超时：请确认已在 LuCI 中批准设备 %s", clientID)
		}
		if err := sleep(interval); err != nil {
			return "", "", err
		}
	}
}

// queryPairStatus performs one approval poll. retryable reports whether the
// failure is transient (network error, 404, 408, 429, 5xx, redirect-free
// WebVPN session glitches); retryAfter is the server-requested delay when
// present. A 410 (pair claim expired) is returned as a non-error reply with
// Expired=true and the current pair_hint so the caller can keep waiting.
func queryPairStatus(ctx context.Context, client *http.Client, pairURL, pairCode string) (pairStatusReply, bool, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pairURL, nil)
	if err != nil {
		return pairStatusReply{}, false, 0, err
	}
	if pairCode != "" {
		req.Header.Set(tunnel.HeaderPairCode, pairCode)
	}
	resp, err := client.Do(req)
	if err != nil {
		return pairStatusReply{}, true, 0, fmt.Errorf("查询路由器审批状态失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return pairStatusReply{}, true, 0, fmt.Errorf("读取路由器审批响应失败: %w", err)
	}
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return pairStatusReply{}, false, 0, fmt.Errorf("WebVPN 会话可能已过期，查询审批状态返回 HTTP %d", resp.StatusCode)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		// fall through to decode
	case http.StatusUnauthorized, http.StatusForbidden:
		return pairStatusReply{}, false, 0, fmt.Errorf("WebVPN 会话已过期或无权访问网关（HTTP %d），请重新登录后重试", resp.StatusCode)
	case http.StatusConflict:
		var msg struct {
			Code    string `json:"code"`
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &msg)
		code := msg.Code
		if code == "" {
			code = msg.Error
		}
		if code == "pair_code_conflict" {
			return pairStatusReply{}, true, 0, errPairCodeConflict
		}
		if code == "already_paired" || strings.TrimSpace(msg.Message) != "" {
			if strings.TrimSpace(msg.Message) != "" {
				return pairStatusReply{}, false, 0, fmt.Errorf("%w: %s", errPairAlreadyPaired, msg.Message)
			}
			return pairStatusReply{}, false, 0, errPairAlreadyPaired
		}
		return pairStatusReply{}, false, 0, errors.New("该设备已完成配对；如需重新领取令牌，请在路由器上删除该设备后重新配对")
	case http.StatusGone:
		var msg struct {
			Code     string `json:"code"`
			Error    string `json:"error"`
			PairHint string `json:"pair_hint"`
			Message  string `json:"message"`
		}
		_ = json.Unmarshal(body, &msg)
		if msg.Code == "pair_claim_expired" || msg.Error == "pair_claim_expired" || (msg.Code == "" && msg.Error == "") {
			return pairStatusReply{Expired: true, PairHint: msg.PairHint, Code: "pair_claim_expired", Message: msg.Message}, false, 0, nil
		}
		return pairStatusReply{}, false, 0, fmt.Errorf("路由器审批接口异常（HTTP 410）：%s", responseSnippet(body))
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		if retryAfter <= 0 {
			retryAfter = 3 * time.Second
		}
		return pairStatusReply{}, true, retryAfter, fmt.Errorf("路由器网关限流或繁忙（HTTP %d），稍后重试", resp.StatusCode)
	case http.StatusNotFound, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return pairStatusReply{}, true, 0, fmt.Errorf("路由器网关暂不可用（HTTP %d），可能正在重启", resp.StatusCode)
	default:
		if resp.StatusCode >= 500 {
			return pairStatusReply{}, true, 0, fmt.Errorf("路由器网关暂时异常（HTTP %d）：%s", resp.StatusCode, responseSnippet(body))
		}
		return pairStatusReply{}, false, 0, fmt.Errorf("路由器审批接口异常（HTTP %d）：%s", resp.StatusCode, responseSnippet(body))
	}
	var status struct {
		Approved  bool   `json:"approved"`
		Token     string `json:"token"`
		VirtualIP string `json:"virtual_ip"`
		PairHint  string `json:"pair_hint"`
		Code      string `json:"code"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		return pairStatusReply{}, false, 0, fmt.Errorf("解析路由器审批响应失败: %w", err)
	}
	return pairStatusReply{Approved: status.Approved, Token: status.Token, VirtualIP: status.VirtualIP, PairHint: status.PairHint, Code: status.Code, Message: status.Message}, false, 0, nil
}

// parseRetryAfter parses the delta-seconds or HTTP-date form of Retry-After.
// Values are clamped to a sane polling window (at most 10 minutes).
func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	var seconds int
	if n, err := strconv.Atoi(value); err == nil {
		seconds = n
	} else if when, err := http.ParseTime(value); err == nil {
		seconds = int(time.Until(when).Round(time.Second).Seconds())
	} else {
		return 0
	}
	if seconds <= 0 {
		return 0
	}
	d := time.Duration(seconds) * time.Second
	if d > 10*time.Minute {
		d = 10 * time.Minute
	}
	return d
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
