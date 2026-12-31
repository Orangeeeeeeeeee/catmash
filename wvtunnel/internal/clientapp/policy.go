package clientapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"gzvpn/internal/tunnel"
)

// policyCachePath stores the last gateway-delivered tunnel policy next to the
// client config, with a name derived from that config file.
func policyCachePath(configPath string) string {
	ext := filepath.Ext(configPath)
	return strings.TrimSuffix(configPath, ext) + "-policy.json"
}

func (c Config) effectivePolicyCachePath() string {
	if c.policyCachePath != "" {
		return c.policyCachePath
	}
	return "wvtun-policy.json"
}

func loadPolicyCache(path string) (tunnel.ConfigResponse, error) {
	if path == "" {
		return tunnel.ConfigResponse{}, errors.New("未配置策略缓存路径")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return tunnel.ConfigResponse{}, err
	}
	var cfg tunnel.ConfigResponse
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return tunnel.ConfigResponse{}, fmt.Errorf("解析上次下发的策略失败: %w", err)
	}
	if cfg.VirtualIP != "" {
		ip := net.ParseIP(strings.TrimSpace(cfg.VirtualIP))
		if ip == nil || ip.To4() == nil {
			return tunnel.ConfigResponse{}, fmt.Errorf("上次下发的虚拟 IP 无效: %q", cfg.VirtualIP)
		}
		cfg.VirtualIP = ip.To4().String()
	}
	cfg.Policy, err = cfg.Policy.Normalized(0)
	if err != nil {
		return tunnel.ConfigResponse{}, fmt.Errorf("上次下发的策略无效: %w", err)
	}
	return cfg, nil
}

func savePolicyCache(path string, cfg tunnel.ConfigResponse) error {
	if path == "" {
		return errors.New("未配置策略缓存路径")
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wvtun-policy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

// resolvePolicy fetches the gateway policy once. If that request fails, only
// the last policy delivered by the gateway may be reused; there is no
// built-in fallback policy. The response carries both the tunnel policy and
// the virtual IP assigned to this client; older gateways omit the latter, in
// which case the previously delivered virtual IP is carried forward.
func resolvePolicy(ctx context.Context, client *http.Client, gatewayBaseURL, clientID, token, cachePath string, logger *log.Logger) (tunnel.ConfigResponse, error) {
	if logger == nil {
		logger = log.Default()
	}
	resolved, fetchErr := tunnel.FetchPolicy(ctx, client, gatewayBaseURL, clientID, token)
	if fetchErr == nil {
		if resolved.VirtualIP == "" {
			// Compatibility with gateways that predate virtual_ip: do not
			// drop a previously delivered address from the cache.
			if cached, cacheErr := loadPolicyCache(cachePath); cacheErr == nil && cached.VirtualIP != "" {
				resolved.VirtualIP = cached.VirtualIP
			}
		}
		if err := savePolicyCache(cachePath, resolved); err != nil {
			logger.Printf("保存上次下发策略失败: %v", err)
		}
		logger.Printf("已获取路由器下发的隧道策略（版本 %d，MTU %d，路由 %d 条，DNS %d 个，虚拟 IP %s）",
			resolved.Version, resolved.MTU, len(resolved.Routes), len(resolved.DNS), resolved.VirtualIP)
		return resolved, nil
	}
	if errors.Is(fetchErr, tunnel.ErrUnauthorized) {
		// Explicit 401 means this device was removed or its token was revoked.
		// Never reuse a cached policy to bring up a doomed TUN interface.
		return tunnel.ConfigResponse{}, fetchErr
	}
	logger.Printf("拉取路由器策略失败: %v", fetchErr)
	cached, cacheErr := loadPolicyCache(cachePath)
	if cacheErr != nil {
		return tunnel.ConfigResponse{}, fmt.Errorf("拉取路由器策略失败: %w；且没有上次下发的策略可用: %v", fetchErr, cacheErr)
	}
	logger.Printf("使用上次下发的隧道策略（版本 %d，MTU %d，路由 %d 条，DNS %d 个，虚拟 IP %s）",
		cached.Version, cached.MTU, len(cached.Routes), len(cached.DNS), cached.VirtualIP)
	return cached, nil
}
