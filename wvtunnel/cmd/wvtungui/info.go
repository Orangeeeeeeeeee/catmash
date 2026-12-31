package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// VPN connection phases shown in the GUI. They mirror the tunnel state owned
// by main.go; the values are shared with the (platform independent) display
// helpers below.
const (
	statusIdle = iota
	statusConnecting
	statusConnected
)

const (
	configOK = iota
	configMissing
	configInvalid
)

const configFileName = "wvtun.json"

// rawClientConfig is the subset of wvtun.json the GUI displays. The file is
// only read for presentation; the CLI remains the single owner of the config.
type rawClientConfig struct {
	Mode        string `json:"mode"`
	GatewayHost string `json:"gateway_host"`
	GatewayPort int    `json:"gateway_port"`
	GatewayURL  string `json:"gateway_url"`
	Token       string `json:"token"`
	VirtualIP   string `json:"virtual_ip"`
}

type rawPolicyCache struct {
	Version   int    `json:"version"`
	MTU       int    `json:"mtu"`
	VirtualIP string `json:"virtual_ip"`
}

// displayInfo is everything the main window shows about the current setup.
// Empty strings mean "not available"; the UI renders them as an em dash.
type displayInfo struct {
	ConfigState   int
	NeedsLogin    bool
	Gateway       string
	VirtualIP     string
	PolicyVersion string
	MTU           string
}

// loadDisplayInfo reads the client config and the gateway-delivered policy
// cache next to it. It never writes or validates the files, so a partial or
// old config cannot break startup: missing values are simply displayed as "—".
func loadDisplayInfo(baseDir string) displayInfo {
	configPath := filepath.Join(baseDir, configFileName)
	info := displayInfo{ConfigState: configMissing}

	if data, err := os.ReadFile(configPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			info.ConfigState = configInvalid
		}
	} else {
		var cfg rawClientConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			info.ConfigState = configInvalid
		} else {
			info.ConfigState = configOK
			info.NeedsLogin = strings.TrimSpace(cfg.Token) == ""
			info.Gateway = gatewayDisplay(cfg)
			info.VirtualIP = strings.TrimSpace(cfg.VirtualIP)
		}
	}

	if data, err := os.ReadFile(policyCachePathForConfig(configPath)); err == nil {
		var policy rawPolicyCache
		if err := json.Unmarshal(data, &policy); err == nil {
			if policy.Version > 0 {
				info.PolicyVersion = strconv.Itoa(policy.Version)
			}
			if policy.MTU > 0 {
				info.MTU = strconv.Itoa(policy.MTU)
			}
			// Prefer the most recent gateway-issued virtual IP when the
			// policy cache carries one; older gateways omit it and the
			// paired/config value remains the fallback.
			if ip := strings.TrimSpace(policy.VirtualIP); ip != "" {
				info.VirtualIP = ip
			}
		}
	}
	return info
}

// policyCachePathForConfig mirrors clientapp.policyCachePath: the CLI stores
// the last gateway-delivered policy next to the config as <name>-policy.json.
func policyCachePathForConfig(configPath string) string {
	ext := filepath.Ext(configPath)
	return strings.TrimSuffix(configPath, ext) + "-policy.json"
}

// gatewayDisplay formats the tunnel endpoint the same way the CLI resolves
// it: direct mode uses gateway_url, webvpn mode uses gateway_host:gateway_port
// with the CLI default port when the port is absent.
func gatewayDisplay(cfg rawClientConfig) string {
	host := strings.TrimSpace(cfg.GatewayHost)
	url := strings.TrimSpace(cfg.GatewayURL)
	if cfg.Mode == "direct" && url != "" {
		return url
	}
	if host != "" {
		port := cfg.GatewayPort
		if port <= 0 {
			port = 18443
		}
		return net.JoinHostPort(host, strconv.Itoa(port))
	}
	return url
}

func valueOrDash(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "—"
	}
	return v
}

func phaseTitle(phase int) string {
	switch phase {
	case statusConnected:
		return "已连接"
	case statusConnecting:
		return "正在连接"
	default:
		return "未连接"
	}
}

func buttonLabelForPhase(phase int) string {
	if phase == statusIdle {
		return "启动 VPN"
	}
	return "停止 VPN"
}

// summary returns the one-line secondary text of the status card.
func (d displayInfo) summary(phase int) string {
	switch phase {
	case statusConnecting:
		return "正在登录 WebVPN 并等待路由器审批…"
	case statusConnected:
		return "网关 " + valueOrDash(d.Gateway) + " · 虚拟 IP " + valueOrDash(d.VirtualIP)
	}
	switch d.ConfigState {
	case configMissing:
		return "未找到 wvtun.json，请点击“打开配置”查看目录或检查客户端目录"
	case configInvalid:
		return "wvtun.json 无法解析，请检查配置"
	}
	if d.Gateway != "" || d.VirtualIP != "" {
		return "网关 " + valueOrDash(d.Gateway) + " · 虚拟 IP " + valueOrDash(d.VirtualIP)
	}
	if d.NeedsLogin {
		return "尚未完成登录与审批，点击“启动 VPN”继续"
	}
	return "配置已就绪，点击“启动 VPN”开始连接"
}
