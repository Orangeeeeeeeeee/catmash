package tunnel

import (
	"strings"
	"testing"
)

func validServerConfig() ServerConfig {
	return ServerConfig{
		TUNAddr: "10.200.0.1/24",
		Clients: []ClientEntry{{ID: "a", Token: strings.Repeat("a", 32), IP: "10.200.0.2"}},
		Policy:  Policy{Version: 1, Routes: []string{"192.168.1.0/24"}, MTU: 1400},
	}
}

func TestServerConfigDefaultsToLoopbackListen(t *testing.T) {
	cfg, err := validServerConfig().Normalized()
	if err != nil {
		t.Fatalf("Normalized: %v", err)
	}
	if cfg.Listen != "127.0.0.1:18443" {
		t.Fatalf("default listen=%q want 127.0.0.1:18443", cfg.Listen)
	}
}

func TestServerConfigRejectsReservedRoutesAndBadDNS(t *testing.T) {
	for _, route := range []string{"127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4", "0.0.0.0/8"} {
		cfg := validServerConfig()
		cfg.Policy.Routes = []string{route}
		if _, err := cfg.Normalized(); err == nil {
			t.Fatalf("reserved route %s must be rejected", route)
		}
	}
	cfg := validServerConfig()
	cfg.Policy.Routes = []string{"192.168.1.0/24"}
	cfg.Policy.DNS = []string{"10.0.0.1"}
	if _, err := cfg.Normalized(); err == nil {
		t.Fatal("DNS outside routes must be rejected")
	}
	cfg.Policy.DNS = []string{"192.168.1.53"}
	if _, err := cfg.Normalized(); err != nil {
		t.Fatalf("DNS inside routes rejected: %v", err)
	}
}

func TestServerConfigValidatesClientVIPs(t *testing.T) {
	badVIPs := []string{
		"10.200.0.0",   // network address
		"10.200.0.255", // broadcast
		"10.200.0.1",   // the tun address itself
		"10.200.1.2",   // outside tun_addr subnet
		"10.201.0.2",
	}
	for _, vip := range badVIPs {
		cfg := validServerConfig()
		cfg.Clients[0].IP = vip
		if _, err := cfg.Normalized(); err == nil {
			t.Fatalf("client VIP %s must be rejected", vip)
		}
	}
	good := []string{"10.200.0.2", "10.200.0.3", "10.200.0.254"}
	for _, vip := range good {
		cfg := validServerConfig()
		cfg.Clients[0].IP = vip
		if _, err := cfg.Normalized(); err != nil {
			t.Fatalf("client VIP %s rejected: %v", vip, err)
		}
	}
	// /31 has no network/broadcast address; both host addresses are usable.
	cfg := validServerConfig()
	cfg.TUNAddr = "10.0.0.0/31"
	cfg.Clients[0].IP = "10.0.0.1"
	if _, err := cfg.Normalized(); err != nil {
		t.Fatalf("/31 client VIP rejected: %v", err)
	}
	cfg.TUNAddr = "10.0.0.0/0"
	cfg.Clients[0].IP = "10.0.0.2"
	if _, err := cfg.Normalized(); err == nil {
		t.Fatal("/0 tun_addr must be rejected")
	}
}

func TestServerConfigAllowedPeers(t *testing.T) {
	cfg := validServerConfig()
	cfg.AllowedPeers = []string{"192.168.1.0/24", "10.0.0.5", "127.0.0.1/32"}
	got, err := cfg.Normalized()
	if err != nil {
		t.Fatalf("allowed_peers rejected: %v", err)
	}
	if len(got.allowedPeerNets) != 3 {
		t.Fatalf("allowedPeerNets=%v", got.allowedPeerNets)
	}
	for _, peer := range []string{"not-an-ip", "::1", "10.0.0.0/33", "10.0.0.0/8/8"} {
		bad := validServerConfig()
		bad.AllowedPeers = []string{peer}
		if _, err := bad.Normalized(); err == nil {
			t.Fatalf("allowed_peers %q must be rejected", peer)
		}
	}
}
