package clientapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gzvpn/internal/webvpn"
)

type Config struct {
	Mode               string `json:"mode"`
	WebVPNBaseURL      string `json:"webvpn_base_url"`
	WebVPNUsername     string `json:"webvpn_username"`
	WebVPNPassword     string `json:"webvpn_password"`
	WebVPNPasswordFile string `json:"webvpn_password_file"`
	GatewayHost        string `json:"gateway_host"`
	GatewayPort        int    `json:"gateway_port"`
	GatewayURL         string `json:"gateway_url"`
	ClientID           string `json:"client_id"`
	Token              string `json:"token"`
	TUNName            string `json:"tun_name"`
	VirtualIP          string `json:"virtual_ip"`
	GatewayIP          string `json:"gateway_ip"`

	// policyCachePath is derived from the config path. It is not serialized:
	// the only local tunnel policy is the last one delivered by the gateway.
	policyCachePath string
}

// legacyConfig is the schema used by the old Windows GUI before pairing was
// fixed. It is migrated on load so existing wvtun.json files keep working.
type legacyConfig struct {
	WebVPNBaseURL string `json:"webvpn_base_url"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	GatewayHost   string `json:"gateway_host"`
	GatewayPort   int    `json:"gateway_port"`
	ClientID      string `json:"client_id"`
	Token         string `json:"token"`
	VirtualIP     string `json:"virtual_ip"`
	NasIP         string `json:"nas_ip"`
}

var (
	clientIDRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	ifaceRE    = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)
)

func LoadConfig(path string) (Config, error) {
	return loadConfig(path, true)
}

// LoadConfigForPairing loads a config without requiring a client token.
// Pairing needs network settings and may have no token yet.
func LoadConfigForPairing(path string) (Config, error) {
	return loadConfig(path, false)
}

func loadConfig(path string, requireToken bool) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	strictErr := decodeStrictConfig(data, &cfg)
	if strictErr == nil {
		if err := cfg.normalize(requireToken); err != nil {
			return Config{}, err
		}
		cfg.policyCachePath = policyCachePath(path)
		return cfg, nil
	}
	migrated, legacy, legacyErr := migrateLegacyConfig(data)
	if !legacy {
		stripped, changed, stripErr := stripRemovedLocalConfigFields(data)
		if stripErr == nil && changed {
			cfg = Config{}
			if err := decodeStrictConfig(stripped, &cfg); err == nil {
				if err := cfg.normalize(requireToken); err != nil {
					return Config{}, err
				}
				cfg.policyCachePath = policyCachePath(path)
				return cfg, nil
			}
		}
		return Config{}, fmt.Errorf("解析客户端配置失败: %w", strictErr)
	}
	if legacyErr != nil {
		return Config{}, fmt.Errorf("迁移旧版客户端配置失败: %w", legacyErr)
	}
	if err := migrated.normalize(requireToken); err != nil {
		return Config{}, err
	}
	migrated.policyCachePath = policyCachePath(path)
	return migrated, nil
}

func decodeStrictConfig(data []byte, cfg *Config) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(cfg)
}

// stripRemovedLocalConfigFields drops fields from the old local-policy model
// (mtu/routes/nas_ip) so those files still load, but the values are ignored.
func stripRemovedLocalConfigFields(data []byte) ([]byte, bool, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return data, false, err
	}
	changed := false
	for _, key := range []string{"routes", "mtu", "nas_ip"} {
		if _, ok := raw[key]; ok {
			delete(raw, key)
			changed = true
		}
	}
	if !changed {
		return data, false, nil
	}
	out, err := json.Marshal(raw)
	if err != nil {
		return nil, true, err
	}
	return out, true, nil
}

func migrateLegacyConfig(data []byte) (Config, bool, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, false, nil
	}
	_, hasUsername := raw["username"]
	_, hasNasIP := raw["nas_ip"]
	if !hasUsername && !hasNasIP {
		return Config{}, false, nil
	}
	var old legacyConfig
	if err := json.Unmarshal(data, &old); err != nil {
		return Config{}, true, err
	}
	vip := strings.TrimSpace(old.VirtualIP)
	if vip != "" {
		if _, network, err := net.ParseCIDR(vip); err == nil {
			ones, bits := network.Mask.Size()
			if bits == 32 && ones == 32 {
				vip = network.IP.String() + "/24"
			}
		}
	}
	cfg := Config{
		Mode:           "webvpn",
		WebVPNBaseURL:  old.WebVPNBaseURL,
		WebVPNUsername: old.Username,
		WebVPNPassword: old.Password,
		GatewayHost:    old.GatewayHost,
		GatewayPort:    old.GatewayPort,
		ClientID:       old.ClientID,
		Token:          old.Token,
		VirtualIP:      vip,
	}
	return cfg, true, nil
}

func SaveConfig(path string, cfg Config) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wvtun-cfg-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	_ = tmp.Chmod(0600)
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	_ = os.Chmod(path, 0600)
	return nil
}

func (c *Config) Normalize() error {
	return c.normalize(true)
}

// NormalizeForPairing validates everything except the token, because the
// token is obtained during pairing.
func (c *Config) NormalizeForPairing() error {
	return c.normalize(false)
}

func (c *Config) normalize(requireToken bool) error {
	if c.Mode == "" {
		c.Mode = "webvpn"
	}
	if c.WebVPNBaseURL == "" {
		c.WebVPNBaseURL = webvpn.DefaultBaseURL
	}
	if c.GatewayPort == 0 {
		c.GatewayPort = 18443
	}
	if c.TUNName == "" {
		c.TUNName = "wvtun"
	}
	if c.VirtualIP == "" {
		c.VirtualIP = "10.200.0.2/24"
	}
	if !clientIDRE.MatchString(c.ClientID) {
		return errors.New("client_id 无效")
	}
	if requireToken && (len(c.Token) < 16 || len(c.Token) > 512) {
		return errors.New("token 无效（长度需为 16 到 512 个字符）")
	}
	if !ifaceRE.MatchString(c.TUNName) {
		return errors.New("tun_name 无效（最多 15 个字母、数字、下划线、点或连字符）")
	}
	vip, network, err := net.ParseCIDR(c.VirtualIP)
	if err != nil || vip.To4() == nil {
		return errors.New("virtual_ip 必须是 IPv4 CIDR，例如 10.200.0.2/24")
	}
	vip4 := vip.To4()
	ones, bits := network.Mask.Size()
	if bits != 32 || ones > 30 {
		return errors.New("virtual_ip 的前缀长度需在 /0 到 /30 之间")
	}
	// Mirror the gateway's validation: a client address must be a usable host
	// address inside the prefix, never the network or broadcast address.
	networkIP := network.IP.To4()
	broadcast := make(net.IP, 4)
	for i := 0; i < 4; i++ {
		broadcast[i] = networkIP[i] | ^network.Mask[i]
	}
	if vip4.Equal(networkIP) {
		return errors.New("virtual_ip 不能是网段地址，请使用可用的主机地址")
	}
	if vip4.Equal(broadcast) {
		return errors.New("virtual_ip 不能是广播地址，请使用可用的主机地址")
	}
	if c.GatewayIP == "" {
		gw := make(net.IP, 4)
		copy(gw, network.IP.To4())
		gw[3]++
		if gw.Equal(vip4) {
			gw[3]++
		}
		c.GatewayIP = gw.String()
	}
	gw := net.ParseIP(c.GatewayIP)
	if gw == nil || gw.To4() == nil {
		return errors.New("gateway_ip 必须是 IPv4 地址")
	}
	gw4 := gw.To4()
	if gw4.Equal(vip4) {
		return errors.New("gateway_ip 不能与 virtual_ip 相同")
	}
	if !network.Contains(gw4) {
		return errors.New("gateway_ip 必须与 virtual_ip 在同一网段")
	}
	c.VirtualIP = vip4.String() + "/" + fmt.Sprint(ones)
	c.GatewayIP = gw4.String()
	switch c.Mode {
	case "webvpn":
		if strings.TrimSpace(c.GatewayHost) == "" {
			return errors.New("webvpn 模式需要 gateway_host")
		}
		if c.GatewayPort < 1 || c.GatewayPort > 65535 {
			return errors.New("gateway_port 无效")
		}
		base, err := url.Parse(c.WebVPNBaseURL)
		if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
			return errors.New("webvpn_base_url 无效")
		}
	case "direct":
		u, err := url.Parse(c.GatewayURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("direct 模式需要有效的 gateway_url")
		}
		if !strings.HasSuffix(c.GatewayURL, "/wv/") {
			return errors.New("gateway_url 必须以 /wv/ 结尾")
		}
	default:
		return fmt.Errorf("不支持的 mode: %q（可用 webvpn 或 direct）", c.Mode)
	}
	return nil
}
