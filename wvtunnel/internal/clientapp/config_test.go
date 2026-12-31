package clientapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigNormalizeDefaults(t *testing.T) {
	cfg := Config{
		GatewayHost: "10.0.0.10",
		ClientID:    "win11",
		Token:       strings.Repeat("a", 32),
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != "webvpn" || cfg.GatewayPort != 18443 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.VirtualIP != "10.200.0.2/24" || cfg.GatewayIP != "10.200.0.1" {
		t.Fatalf("unexpected addresses: virtual=%s gateway=%s", cfg.VirtualIP, cfg.GatewayIP)
	}
}

func TestConfigNormalizeDirect(t *testing.T) {
	cfg := Config{
		Mode:       "direct",
		GatewayURL: "http://127.0.0.1:18443/wv/",
		ClientID:   "win11",
		Token:      strings.Repeat("a", 32),
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
}

func TestConfigRejectsInvalidValues(t *testing.T) {
	base := Config{
		GatewayHost: "10.0.0.10",
		ClientID:    "win11",
		Token:       strings.Repeat("a", 32),
	}
	cases := map[string]func(*Config){
		"missing host":      func(c *Config) { c.GatewayHost = "" },
		"gateway is client": func(c *Config) { c.VirtualIP = "10.200.0.2/24"; c.GatewayIP = "10.200.0.2" },
		"bad virtual ip":    func(c *Config) { c.VirtualIP = "10.200.0.2" },
		"network address":   func(c *Config) { c.VirtualIP = "10.200.0.0/24"; c.GatewayIP = "" },
		"broadcast address": func(c *Config) { c.VirtualIP = "10.200.0.255/24"; c.GatewayIP = "" },
		"bad token":         func(c *Config) { c.Token = "short" },
	}
	for name, mutate := range cases {
		cfg := base
		mutate(&cfg)
		if err := cfg.Normalize(); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestLoadConfigStripsLocalTunnelSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wvtun.json")
	data := `{
  "mode": "webvpn",
  "webvpn_username": "u1",
  "webvpn_password": "pw",
  "gateway_host": "10.0.0.10",
  "gateway_port": 18443,
  "client_id": "win11",
  "token": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "virtual_ip": "10.200.0.2/24",
  "mtu": 1200,
  "routes": ["10.0.0.0/8"],
  "nas_ip": "192.168.1.100"
}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.policyCachePath != filepath.Join(dir, "wvtun-policy.json") {
		t.Fatalf("policy cache path=%q", cfg.policyCachePath)
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), `"routes"`) || strings.Contains(string(written), `"mtu"`) || strings.Contains(string(written), `"nas_ip"`) {
		t.Fatalf("local tunnel settings must not be persisted again: %s", written)
	}
}

func TestWSURLFromGatewayBase(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "webvpn to ws mapping",
			in:   "https://webvpn.gzist.edu.cn/http-18443/77726476706e69737468656265737421a1a70fcb747e3908305adcfc/wv/",
			want: "wss://webvpn.gzist.edu.cn/ws-18443/77726476706e69737468656265737421a1a70fcb747e3908305adcfc/wv/ws",
		},
		{
			name: "direct gateway",
			in:   "http://10.0.0.10:18443/wv/",
			want: "ws://10.0.0.10:18443/wv/ws",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := wsURLFromGatewayBase(tt.in)
			if err != nil {
				t.Fatalf("wsURLFromGatewayBase: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
