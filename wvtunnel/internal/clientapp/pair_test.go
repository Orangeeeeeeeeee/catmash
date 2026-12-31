package clientapp

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPairInteractiveLogsInChecksAndApproves(t *testing.T) {
	var loginCount, logoutCount, healthCount, pairCount atomic.Int32
	expire := func(w http.ResponseWriter) {
		http.SetCookie(w, &http.Cookie{Name: "wv-session", Value: "", Path: "/", MaxAge: -1})
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && path == "/login":
			io.WriteString(w, `<input type="hidden" name="_csrf" value="csrf-1"><input type="hidden" name="captcha_id" value="cap-1"><input type="hidden" name="needCaptcha" value="false">`)
		case r.Method == http.MethodPost && path == "/do-login":
			loginCount.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "wv-session", Value: "ok", Path: "/"})
			io.WriteString(w, `{"success":true,"url":"/"}`)
		case r.Method == http.MethodGet && path == "/":
			if _, err := r.Cookie("wv-session"); err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			io.WriteString(w, `<html><body>个人信息</body></html>`)
		case r.Method == http.MethodGet && path == "/logout":
			logoutCount.Add(1)
			expire(w)
			io.WriteString(w, "ok")
		case strings.HasSuffix(path, "/wv/health"):
			if _, err := r.Cookie("wv-session"); err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			healthCount.Add(1)
			io.WriteString(w, `{"ok":true}`)
		case strings.HasSuffix(path, "/wv/pair/status"):
			if _, err := r.Cookie("wv-session"); err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			if r.URL.Query().Get("id") != "win11" {
				http.Error(w, "bad client id", http.StatusBadRequest)
				return
			}
			if len(r.Header.Get("X-GZ-Pair-Code")) < 32 {
				http.Error(w, "missing pair code", http.StatusBadRequest)
				return
			}
			if pairCount.Add(1) == 1 {
				io.WriteString(w, `{"approved":false}`)
				return
			}
			io.WriteString(w, `{"approved":true,"token":"abcdefghijklmnop","virtual_ip":"10.200.0.9"}`)
		default:
			http.NotFound(w, r)
		}
	})
	ts := httptest.NewServer(handler)
	defer ts.Close()

	oldInterval, oldTimeout := pairingPollInterval, pairingWaitTimeout
	pairingPollInterval, pairingWaitTimeout = 5*time.Millisecond, 2*time.Second
	defer func() {
		pairingPollInterval, pairingWaitTimeout = oldInterval, oldTimeout
	}()

	cfg := Config{
		Mode:           "webvpn",
		WebVPNBaseURL:  ts.URL + "/",
		WebVPNUsername: "u1",
		WebVPNPassword: "pw",
		GatewayHost:    "10.0.0.10",
		GatewayPort:    18443,
		ClientID:       "win11",
		VirtualIP:      "10.200.0.2/24",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	input, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	got, err := PairInteractive(ctx, cfg, input, io.Discard, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("PairInteractive: %v", err)
	}
	if got.Token != "abcdefghijklmnop" {
		t.Fatalf("token=%q", got.Token)
	}
	if got.VirtualIP != "10.200.0.9/24" || got.GatewayIP != "10.200.0.1" {
		t.Fatalf("addresses virtual=%s gateway=%s", got.VirtualIP, got.GatewayIP)
	}
	if got.WebVPNUsername != "u1" || got.WebVPNPassword != "pw" {
		t.Fatalf("credentials were not retained in memory")
	}
	if loginCount.Load() != 1 || healthCount.Load() != 1 || pairCount.Load() != 2 || logoutCount.Load() != 1 {
		t.Fatalf("counts login=%d health=%d pair=%d logout=%d", loginCount.Load(), healthCount.Load(), pairCount.Load(), logoutCount.Load())
	}
}

func TestWaitForPairingTimeout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"approved":false}`)
	}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, err := waitForPairing(ctx, ts.Client(), ts.URL+"/wv/", "win11", 5*time.Millisecond, 30*time.Millisecond, nil)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("error=%v, want timeout", err)
	}
}

func TestLegacyConfigMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wvtun.json")
	legacy := `{
  "webvpn_base_url": "https://webvpn.gzist.edu.cn/",
  "username": "u1",
  "password": "pw",
  "gateway_host": "10.0.0.10",
  "gateway_port": 18443,
  "client_id": "win11",
  "token": "",
  "virtual_ip": "10.200.0.2/32",
  "nas_ip": "192.168.1.100"
}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfigForPairing(path)
	if err != nil {
		t.Fatalf("LoadConfigForPairing: %v", err)
	}
	if cfg.Mode != "webvpn" || cfg.WebVPNUsername != "u1" || cfg.WebVPNPassword != "pw" {
		t.Fatalf("unexpected migrated config: %+v", cfg)
	}
	if cfg.VirtualIP != "10.200.0.2/24" || cfg.GatewayIP != "10.200.0.1" {
		t.Fatalf("addresses virtual=%s gateway=%s", cfg.VirtualIP, cfg.GatewayIP)
	}
	if cfg.policyCachePath != filepath.Join(filepath.Dir(path), "wvtun-policy.json") {
		t.Fatalf("policy cache path=%q", cfg.policyCachePath)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("LoadConfig should reject a config without a token")
	}
}

func TestSaveConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wvtun.json")
	cfg := Config{
		Mode:           "webvpn",
		WebVPNBaseURL:  "https://webvpn.gzist.edu.cn/",
		WebVPNUsername: "u1",
		WebVPNPassword: "pw",
		GatewayHost:    "10.0.0.10",
		ClientID:       "win11",
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfigForPairing(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.GatewayPort != 18443 || got.ClientID != "win11" {
		t.Fatalf("unexpected config: %+v", got)
	}
}

func TestCheckGatewayHealthRejectsRedirect(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/wengine-vpn/failed", http.StatusFound)
	}))
	defer ts.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if err := checkGatewayHealth(context.Background(), client, ts.URL+"/wv/"); err == nil {
		t.Fatal("expected an error for a redirecting gateway")
	}
}

func TestPairInteractiveReusesValidExistingToken(t *testing.T) {
	var pairCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && p == "/login":
			io.WriteString(w, `<input type="hidden" name="_csrf" value="c"><input type="hidden" name="captcha_id" value="cap"><input type="hidden" name="needCaptcha" value="false">`)
		case r.Method == http.MethodPost && p == "/do-login":
			http.SetCookie(w, &http.Cookie{Name: "wv", Value: "ok", Path: "/"})
			io.WriteString(w, `{"success":true,"url":"/"}`)
		case r.Method == http.MethodGet && p == "/":
			io.WriteString(w, `<html><body><a href="/logout">logout</a></body></html>`)
		case r.Method == http.MethodGet && p == "/logout":
			io.WriteString(w, "ok")
		case strings.HasSuffix(p, "/wv/health"):
			io.WriteString(w, `{"ok":true}`)
		case strings.HasSuffix(p, "/wv/config"):
			io.WriteString(w, `{"version":1,"routes":["10.0.0.0/8"],"dns":[],"mtu":1400,"virtual_ip":"10.200.0.7"}`)
		case strings.HasSuffix(p, "/wv/pair/status"):
			pairCalls.Add(1)
			http.Error(w, `{"approved":false,"error":"already_paired"}`, http.StatusConflict)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	cfg := Config{
		Mode:           "webvpn",
		WebVPNBaseURL:  ts.URL + "/",
		WebVPNUsername: "u1",
		WebVPNPassword: "pw",
		GatewayHost:    "10.0.0.10",
		GatewayPort:    18443,
		ClientID:       "win11",
		Token:          "existing-valid-token-0123456789",
		VirtualIP:      "10.200.0.2/24",
	}
	input, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	got, err := PairInteractive(context.Background(), cfg, input, io.Discard, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("PairInteractive should reuse valid token: %v", err)
	}
	if pairCalls.Load() != 0 {
		t.Fatalf("expected 0 /wv/pair/status calls, got %d", pairCalls.Load())
	}
	if got.VirtualIP != "10.200.0.7/24" || got.Token != cfg.Token {
		t.Fatalf("unexpected cfg: %+v", got)
	}
}
