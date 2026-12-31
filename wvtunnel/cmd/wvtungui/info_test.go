package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLoadDisplayInfoMissingConfig(t *testing.T) {
	dir := t.TempDir()
	info := loadDisplayInfo(dir)
	if info.ConfigState != configMissing {
		t.Fatalf("ConfigState = %v, want configMissing", info.ConfigState)
	}
	if info.Gateway != "" || info.VirtualIP != "" || info.PolicyVersion != "" || info.MTU != "" {
		t.Fatalf("unexpected info for missing config: %+v", info)
	}
	if got := info.summary(statusIdle); !strings.Contains(got, "未找到 wvtun.json") {
		t.Fatalf("summary = %q, want missing-config hint", got)
	}
}

func TestLoadDisplayInfoInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, configFileName), "{not json")
	info := loadDisplayInfo(dir)
	if info.ConfigState != configInvalid {
		t.Fatalf("ConfigState = %v, want configInvalid", info.ConfigState)
	}
	if got := info.summary(statusIdle); !strings.Contains(got, "无法解析") {
		t.Fatalf("summary = %q, want invalid-config hint", got)
	}
}

func TestLoadDisplayInfoWebVPNWithPolicy(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, configFileName), `{
		"mode": "webvpn",
		"gateway_host": "10.0.0.10",
		"gateway_port": 18443,
		"virtual_ip": "10.200.0.2/24"
	}`)
	writeTestFile(t, filepath.Join(dir, "wvtun-policy.json"), `{"version": 7, "mtu": 1400}`)

	info := loadDisplayInfo(dir)
	if info.ConfigState != configOK {
		t.Fatalf("ConfigState = %v, want configOK", info.ConfigState)
	}
	if !info.NeedsLogin {
		t.Fatalf("NeedsLogin = false, want true for empty token")
	}
	if info.Gateway != "10.0.0.10:18443" {
		t.Fatalf("Gateway = %q", info.Gateway)
	}
	if info.VirtualIP != "10.200.0.2/24" {
		t.Fatalf("VirtualIP = %q", info.VirtualIP)
	}
	if info.PolicyVersion != "7" || info.MTU != "1400" {
		t.Fatalf("policy = %q/%q, want 7/1400", info.PolicyVersion, info.MTU)
	}
	summary := info.summary(statusIdle)
	if !strings.Contains(summary, "10.0.0.10:18443") || !strings.Contains(summary, "10.200.0.2/24") {
		t.Fatalf("idle summary = %q", summary)
	}
}

func TestLoadDisplayInfoPrefersGatewayVirtualIP(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, configFileName), `{
		"mode": "webvpn",
		"gateway_host": "10.0.0.10",
		"virtual_ip": "10.200.0.2/24"
	}`)
	writeTestFile(t, filepath.Join(dir, "wvtun-policy.json"), `{"version": 8, "mtu": 1380, "virtual_ip": "10.200.0.9"}`)

	info := loadDisplayInfo(dir)
	if info.VirtualIP != "10.200.0.9" {
		t.Fatalf("VirtualIP = %q, want gateway-issued 10.200.0.9", info.VirtualIP)
	}
	if !strings.Contains(info.summary(statusIdle), "10.200.0.9") {
		t.Fatalf("summary = %q, want latest gateway virtual IP", info.summary(statusIdle))
	}
}

func TestLoadDisplayInfoDefaultsAndDirectMode(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, configFileName), `{"mode":"webvpn","gateway_host":"vpn.example.com","token":"abc"}`)
	writeTestFile(t, filepath.Join(dir, "wvtun-policy.json"), `{"version": 0, "mtu": 0}`)
	info := loadDisplayInfo(dir)
	if info.NeedsLogin {
		t.Fatalf("NeedsLogin = true, want false with token")
	}
	if info.Gateway != "vpn.example.com:18443" {
		t.Fatalf("Gateway = %q, want default port 18443", info.Gateway)
	}
	if info.VirtualIP != "" || info.PolicyVersion != "" || info.MTU != "" {
		t.Fatalf("expected empty fields, got %+v", info)
	}
	if got := valueOrDash(info.VirtualIP); got != "—" {
		t.Fatalf("valueOrDash empty = %q, want em dash", got)
	}

	dir2 := t.TempDir()
	writeTestFile(t, filepath.Join(dir2, configFileName), `{"mode":"direct","gateway_host":"ignored","gateway_url":"http://192.168.1.5:18443","virtual_ip":"10.0.0.2/24"}`)
	info2 := loadDisplayInfo(dir2)
	if info2.Gateway != "http://192.168.1.5:18443" {
		t.Fatalf("direct Gateway = %q", info2.Gateway)
	}
}

func TestPolicyCachePathForConfig(t *testing.T) {
	if got := policyCachePathForConfig("/a/b/wvtun.json"); got != "/a/b/wvtun-policy.json" {
		t.Fatalf("policy cache path = %q", got)
	}
}

func TestPhaseHelpers(t *testing.T) {
	if phaseTitle(statusIdle) != "未连接" || phaseTitle(statusConnecting) != "正在连接" || phaseTitle(statusConnected) != "已连接" {
		t.Fatalf("unexpected phase titles")
	}
	if buttonLabelForPhase(statusIdle) != "启动 VPN" || buttonLabelForPhase(statusConnecting) != "停止 VPN" || buttonLabelForPhase(statusConnected) != "停止 VPN" {
		t.Fatalf("unexpected button labels")
	}
	info := displayInfo{Gateway: "10.0.0.10:18443", VirtualIP: "10.200.0.2/24"}
	connected := info.summary(statusConnected)
	if !strings.Contains(connected, "10.0.0.10:18443") || !strings.Contains(connected, "10.200.0.2/24") {
		t.Fatalf("connected summary = %q", connected)
	}
	if got := info.summary(statusConnecting); !strings.Contains(got, "审批") {
		t.Fatalf("connecting summary = %q", got)
	}
}
