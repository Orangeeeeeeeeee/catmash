package tunnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type ClientEntry struct {
	ID               string `json:"id"`
	Token            string `json:"token"`
	IP               string `json:"ip"`
	PairClaimHash    string `json:"pair_claim_hash,omitempty"`
	PairClaimExpires int64  `json:"pair_claim_expires,omitempty"`
}

// Policy is the tunnel policy distributed by the gateway. It is the only
// source of routes, DNS servers and MTU for clients; clients persist only the
// last policy they received from the gateway.
type Policy struct {
	Version int      `json:"version"`
	Routes  []string `json:"routes"`
	DNS     []string `json:"dns"`
	MTU     int      `json:"mtu"`
	// routeNets is the parsed form of Routes, filled by Normalized. The
	// gateway uses it to enforce the same policy that clients receive.
	routeNets []*net.IPNet
}

// ConfigResponse is the payload of GET /wv/config: the gateway-distributed
// Policy plus the virtual IP currently assigned to the authenticated client.
// VirtualIP is derived from the signed client identity on the gateway and is
// never part of the persisted Policy. A missing field means "keep the address
// from the last delivery or pairing"; clients never invent a hardcoded one.
type ConfigResponse struct {
	Policy
	VirtualIP string `json:"virtual_ip,omitempty"`
}

// Normalized fills a missing version/MTU and validates the policy. The
// defaultMTU is used only for the policy stored on the gateway; clients pass 0
// because they must receive an explicit MTU from the gateway.
func (p Policy) Normalized(defaultMTU int) (Policy, error) {
	if p.Version <= 0 {
		p.Version = 1
	}
	if p.MTU == 0 && defaultMTU > 0 {
		p.MTU = defaultMTU
	}
	if p.MTU < 576 || p.MTU > 9000 {
		return Policy{}, errors.New("policy.mtu 必须在 576 到 9000 之间")
	}
	if len(p.Routes) == 0 {
		return Policy{}, errors.New("policy.routes 至少需要一个 IPv4 网段")
	}
	routes := make([]string, 0, len(p.Routes))
	routeNets := make([]*net.IPNet, 0, len(p.Routes))
	seenRoutes := make(map[string]bool, len(p.Routes))
	for i, raw := range p.Routes {
		text := strings.TrimSpace(raw)
		if text == "" {
			return Policy{}, fmt.Errorf("policy.routes[%d] 不能为空", i)
		}
		ip, network, err := net.ParseCIDR(text)
		if err != nil || ip.To4() == nil {
			return Policy{}, fmt.Errorf("policy.routes[%d] 不是 IPv4 CIDR: %q", i, raw)
		}
		ones, bits := network.Mask.Size()
		if bits != 32 {
			return Policy{}, fmt.Errorf("policy.routes[%d] 不是 IPv4 CIDR: %q", i, raw)
		}
		if ones == 0 {
			return Policy{}, errors.New("policy.routes 不能包含 0.0.0.0/0（会接管全部流量并可能造成 WebVPN 回环）")
		}
		normalized := network.String()
		if seenRoutes[normalized] {
			return Policy{}, fmt.Errorf("policy.routes 中存在重复网段: %s", normalized)
		}
		seenRoutes[normalized] = true
		routes = append(routes, normalized)
		routeNets = append(routeNets, network)
	}
	dns := make([]string, 0, len(p.DNS))
	seenDNS := make(map[string]bool, len(p.DNS))
	for i, raw := range p.DNS {
		text := strings.TrimSpace(raw)
		if text == "" {
			return Policy{}, fmt.Errorf("policy.dns[%d] 不能为空", i)
		}
		ip := net.ParseIP(text)
		if ip == nil || ip.To4() == nil {
			return Policy{}, fmt.Errorf("policy.dns[%d] 不是 IPv4 地址: %q", i, raw)
		}
		ip4 := ip.To4()
		if ip4.IsUnspecified() || ip4.IsMulticast() {
			return Policy{}, fmt.Errorf("policy.dns[%d] 不可用: %q", i, raw)
		}
		normalized := ip4.String()
		if seenDNS[normalized] {
			return Policy{}, fmt.Errorf("policy.dns 中存在重复地址: %s", normalized)
		}
		seenDNS[normalized] = true
		dns = append(dns, normalized)
	}
	p.Routes = routes
	p.DNS = dns
	p.routeNets = routeNets
	return p, nil
}

// AllowsDestination reports whether ip falls inside one of the policy's
// configured routes. Only normalized policies (as produced by Normalized)
// have routeNets populated.
func (p Policy) AllowsDestination(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	for _, network := range p.routeNets {
		if network.Contains(ip4) {
			return true
		}
	}
	return false
}

type ServerConfig struct {
	Listen      string        `json:"listen"`
	TUN         string        `json:"tun"`
	TUNAddr     string        `json:"tun_addr"`
	MTU         int           `json:"mtu"`
	Clients     []ClientEntry `json:"clients"`
	PendingFile string        `json:"pending_file"`
	Policy      Policy        `json:"policy"`
}

var (
	idRE    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	ifaceRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)
)

func LoadServerConfig(path string) (ServerConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ServerConfig{}, err
	}
	var cfg ServerConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ServerConfig{}, fmt.Errorf("解析网关配置失败: %w", err)
	}
	return cfg, nil
}

// Normalized fills defaults and validates the configuration.
func (c ServerConfig) Normalized() (ServerConfig, error) {
	if c.Listen == "" {
		c.Listen = "0.0.0.0:18443"
	}
	if c.TUN == "" {
		c.TUN = "wvtun0"
	}
	if c.TUNAddr == "" {
		c.TUNAddr = "10.200.0.1/24"
	}
	if c.MTU == 0 {
		c.MTU = 1400
	}
	host, portText, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return ServerConfig{}, fmt.Errorf("listen 格式无效: %w", err)
	}
	if host == "" {
		host = "0.0.0.0"
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return ServerConfig{}, errors.New("listen 端口无效")
	}
	c.Listen = net.JoinHostPort(host, strconv.Itoa(port))
	if !ifaceRE.MatchString(c.TUN) {
		return ServerConfig{}, errors.New("TUN 接口名无效")
	}
	ip, _, err := net.ParseCIDR(c.TUNAddr)
	if err != nil || ip.To4() == nil {
		return ServerConfig{}, errors.New("tun_addr 必须是 IPv4 CIDR，例如 10.200.0.1/24")
	}
	if c.MTU < 576 || c.MTU > 9000 {
		return ServerConfig{}, errors.New("MTU 必须在 576 到 9000 之间")
	}
	policy, err := c.Policy.Normalized(c.MTU)
	if err != nil {
		return ServerConfig{}, err
	}
	c.Policy = policy
	// Clients may be empty (for example, after removing the last paired device
	// from LuCI). The gateway still listens and records new pairing requests.
	if c.PendingFile == "" {
		c.PendingFile = "/etc/wvtun/pending.json"
	}
	seenID := make(map[string]bool)
	seenIP := make(map[string]bool)
	for i := range c.Clients {
		entry := &c.Clients[i]
		if !idRE.MatchString(entry.ID) {
			return ServerConfig{}, fmt.Errorf("客户端 ID 无效: %q", entry.ID)
		}
		if len(entry.Token) < 16 || len(entry.Token) > 512 {
			return ServerConfig{}, fmt.Errorf("客户端 %s 的 token 无效", entry.ID)
		}
		if strings.TrimSpace(entry.Token) != entry.Token || strings.ContainsAny(entry.Token, "\r\n\t ") {
			return ServerConfig{}, fmt.Errorf("客户端 %s 的 token 含空白字符", entry.ID)
		}
		ip := net.ParseIP(entry.IP)
		if ip == nil || ip.To4() == nil {
			return ServerConfig{}, fmt.Errorf("客户端 %s 的虚拟 IP 无效: %q", entry.ID, entry.IP)
		}
		entry.IP = ip.To4().String()
		if ip.Equal(net.IPv4zero) || ip.IsMulticast() {
			return ServerConfig{}, fmt.Errorf("客户端 %s 的虚拟 IP 不可用", entry.ID)
		}
		if seenID[entry.ID] {
			return ServerConfig{}, fmt.Errorf("客户端 ID 重复: %s", entry.ID)
		}
		if seenIP[entry.IP] {
			return ServerConfig{}, fmt.Errorf("客户端虚拟 IP 重复: %s", entry.IP)
		}
		seenID[entry.ID] = true
		seenIP[entry.IP] = true
	}
	return c, nil
}
