package clientapp

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gzvpn/internal/tunnel"
)

func testPolicy() tunnel.Policy {
	return tunnel.Policy{
		Version: 4,
		Routes:  []string{"192.168.1.0/24", "10.0.0.0/8"},
		DNS:     []string{"10.0.0.1"},
		MTU:     1350,
	}
}

func testConfigResponse() tunnel.ConfigResponse {
	return tunnel.ConfigResponse{Policy: testPolicy(), VirtualIP: "10.200.0.9"}
}

func TestPolicyCacheRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wvtun-policy.json")
	want := testConfigResponse()
	if err := savePolicyCache(path, want); err != nil {
		t.Fatalf("savePolicyCache: %v", err)
	}
	got, err := loadPolicyCache(path)
	if err != nil {
		t.Fatalf("loadPolicyCache: %v", err)
	}
	if got.Version != want.Version || got.MTU != want.MTU || len(got.Routes) != len(want.Routes) || got.Routes[0] != want.Routes[0] || got.DNS[0] != want.DNS[0] {
		t.Fatalf("cached policy=%+v want %+v", got, want)
	}
	if got.VirtualIP != want.VirtualIP {
		t.Fatalf("cached virtual_ip=%q want %q", got.VirtualIP, want.VirtualIP)
	}
}

func TestPolicyCacheLoadsLegacyFileWithoutVirtualIP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wvtun-policy.json")
	if err := os.WriteFile(path, []byte(`{"version":4,"routes":["192.168.1.0/24","10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1350}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := loadPolicyCache(path)
	if err != nil {
		t.Fatalf("loadPolicyCache legacy: %v", err)
	}
	if got.VirtualIP != "" || got.Version != 4 || got.MTU != 1350 {
		t.Fatalf("legacy cache=%+v", got)
	}
}

func TestResolvePolicyFetchesOnceAndCaches(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != tunnel.PathConfig {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get(tunnel.HeaderClient) != "alice" || r.Header.Get("X-GZ-Sign") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(testConfigResponse())
	}))
	defer ts.Close()
	cache := filepath.Join(t.TempDir(), "wvtun-policy.json")
	policy, err := resolvePolicy(context.Background(), ts.Client(), ts.URL+"/wv/", "alice", strings.Repeat("a", 32), cache, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("resolvePolicy: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("policy HTTP requests=%d want 1", calls.Load())
	}
	if policy.MTU != 1350 || policy.Routes[0] != "192.168.1.0/24" {
		t.Fatalf("policy=%+v", policy)
	}
	if policy.VirtualIP != "10.200.0.9" {
		t.Fatalf("virtual_ip=%q want 10.200.0.9", policy.VirtualIP)
	}
	cached, err := loadPolicyCache(cache)
	if err != nil {
		t.Fatalf("loadPolicyCache: %v", err)
	}
	if cached.Version != 4 || cached.MTU != 1350 || cached.VirtualIP != "10.200.0.9" {
		t.Fatalf("cached=%+v", cached)
	}
}

func TestResolvePolicyLatestVirtualIPWinsAndMissingFieldCarriesForward(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_ = json.NewEncoder(w).Encode(testConfigResponse())
			return
		}
		// Legacy gateway shape: no virtual_ip field at all.
		_ = json.NewEncoder(w).Encode(testPolicy())
	}))
	defer ts.Close()
	cache := filepath.Join(t.TempDir(), "wvtun-policy.json")
	if err := savePolicyCache(cache, tunnel.ConfigResponse{Policy: testPolicy(), VirtualIP: "10.200.0.5"}); err != nil {
		t.Fatal(err)
	}
	first, err := resolvePolicy(context.Background(), ts.Client(), ts.URL+"/wv/", "alice", strings.Repeat("a", 32), cache, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("resolvePolicy first: %v", err)
	}
	if first.VirtualIP != "10.200.0.9" {
		t.Fatalf("first virtual_ip=%q want server 10.200.0.9 (as 10.200.0.5 is just the cached value)", first.VirtualIP)
	}
	cached, err := loadPolicyCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	if cached.VirtualIP != "10.200.0.9" {
		t.Fatalf("cache after newer response=%q want 10.200.0.9", cached.VirtualIP)
	}
	second, err := resolvePolicy(context.Background(), ts.Client(), ts.URL+"/wv/", "alice", strings.Repeat("a", 32), cache, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("resolvePolicy second: %v", err)
	}
	if second.VirtualIP != "10.200.0.9" {
		t.Fatalf("virtual_ip after legacy response=%q want carried-forward 10.200.0.9", second.VirtualIP)
	}
	cached, err = loadPolicyCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	if cached.VirtualIP != "10.200.0.9" {
		t.Fatalf("cache after legacy response=%q want carried-forward 10.200.0.9", cached.VirtualIP)
	}
}

func TestResolvePolicyFallsBackToLastDelivered(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "wvtun-policy.json")
	want := testConfigResponse()
	if err := savePolicyCache(cache, want); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusBadGateway)
	}))
	defer ts.Close()
	got, err := resolvePolicy(context.Background(), ts.Client(), ts.URL+"/wv/", "alice", strings.Repeat("a", 32), cache, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("resolvePolicy fallback: %v", err)
	}
	if got.Version != want.Version || got.MTU != want.MTU {
		t.Fatalf("fallback policy=%+v want %+v", got, want)
	}
	if got.VirtualIP != want.VirtualIP {
		t.Fatalf("fallback virtual_ip=%q want %q", got.VirtualIP, want.VirtualIP)
	}
}

func TestResolvePolicyFailsWithoutAnyPolicy(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusBadGateway)
	}))
	defer ts.Close()
	cache := filepath.Join(t.TempDir(), "wvtun-policy.json")
	if _, err := resolvePolicy(context.Background(), ts.Client(), ts.URL+"/wv/", "alice", strings.Repeat("a", 32), cache, log.New(io.Discard, "", 0)); err == nil {
		t.Fatal("expected an error when there is neither a live response nor a last-delivered policy")
	}
}

func TestApplyGatewayVirtualIPKeepsPrefixAndValidatesSubnet(t *testing.T) {
	base := func() Config {
		return Config{
			Mode:       "direct",
			GatewayURL: "http://10.0.0.10:18443/wv/",
			ClientID:   "win11",
			Token:      strings.Repeat("a", 32),
			TUNName:    "wvtun",
			VirtualIP:  "10.200.0.5/24",
			GatewayIP:  "10.200.0.1",
		}
	}
	cfg := base()
	if err := applyGatewayVirtualIP(&cfg, "10.200.0.9"); err != nil {
		t.Fatalf("applyGatewayVirtualIP: %v", err)
	}
	if cfg.VirtualIP != "10.200.0.9/24" || cfg.GatewayIP != "10.200.0.1" {
		t.Fatalf("addresses virtual=%s gateway=%s", cfg.VirtualIP, cfg.GatewayIP)
	}

	cfg = base()
	cfg.VirtualIP = "10.200.5.5/16"
	if err := applyGatewayVirtualIP(&cfg, "10.200.9.7"); err != nil {
		t.Fatalf("applyGatewayVirtualIP /16: %v", err)
	}
	if cfg.VirtualIP != "10.200.9.7/16" {
		t.Fatalf("virtual=%s want 10.200.9.7/16", cfg.VirtualIP)
	}

	cfg = base()
	cfg.VirtualIP = "10.200.0.5/24"
	if err := applyGatewayVirtualIP(&cfg, ""); err != nil {
		t.Fatalf("empty assigned IP: %v", err)
	}
	if cfg.VirtualIP != "10.200.0.5/24" {
		t.Fatalf("virtual=%s want unchanged 10.200.0.5/24", cfg.VirtualIP)
	}

	for _, assigned := range []string{"10.201.0.9", "not-an-ip"} {
		cfg = base()
		if err := applyGatewayVirtualIP(&cfg, assigned); err == nil {
			t.Fatalf("applyGatewayVirtualIP(%q) succeeded, want error", assigned)
		}
	}
}
