package tunnel

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"gzvpn/internal/proto"
)

type fakeDevice struct {
	added     chan []byte
	written   chan []byte
	closed    chan struct{}
	closeOnce sync.Once
}

func newFakeDevice() *fakeDevice {
	return &fakeDevice{
		added:   make(chan []byte, 16),
		written: make(chan []byte, 16),
		closed:  make(chan struct{}),
	}
}

func (d *fakeDevice) ReadPacket(buf []byte) (int, error) {
	select {
	case pkt := <-d.added:
		if len(pkt) > len(buf) {
			return 0, io.ErrShortBuffer
		}
		return copy(buf, pkt), nil
	case <-d.closed:
		return 0, os.ErrClosed
	}
}

func (d *fakeDevice) WritePacket(pkt []byte) error {
	select {
	case d.written <- append([]byte(nil), pkt...):
		return nil
	case <-d.closed:
		return os.ErrClosed
	}
}

func (d *fakeDevice) Name() string { return "fake" }

func (d *fakeDevice) Close() error {
	d.closeOnce.Do(func() { close(d.closed) })
	return nil
}

func testPacket(src, dst net.IP, payload string) []byte {
	pkt := make([]byte, 20+len(payload))
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(len(pkt)))
	pkt[8] = 64
	pkt[9] = 17
	copy(pkt[12:16], src.To4())
	copy(pkt[16:20], dst.To4())
	copy(pkt[20:], payload)
	return pkt
}

const testToken = "0123456789abcdef0123456789abcdef0123456789abcd"

func newTestServer(t *testing.T) (*Server, *fakeDevice, *httptest.Server) {
	t.Helper()
	dev := newFakeDevice()
	srv, err := NewServer(ServerConfig{
		Listen:      "127.0.0.1:0",
		TUNAddr:     "10.200.0.1/24",
		PendingFile: filepath.Join(t.TempDir(), "pending.json"),
		Clients:     []ClientEntry{{ID: "alice", Token: testToken, IP: "10.200.0.2"}},
		Policy: Policy{
			Version: 2,
			Routes:  []string{"192.168.1.0/24"},
			DNS:     []string{"192.168.1.1"},
			MTU:     1400,
		},
	}, dev, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hs.Close()
		dev.Close()
	})
	return srv, dev, hs
}

func newTestEndpoint(t *testing.T, hs *httptest.Server) *GatewayEndpoint {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(hs.URL, "http") + PathWebSocket
	ep, err := NewGatewayEndpoint(wsURL, "alice", testToken, nil)
	if err != nil {
		t.Fatalf("NewGatewayEndpoint: %v", err)
	}
	return ep
}

func TestWebSocketTunnelBidirectional(t *testing.T) {
	server, serverDev, hs := newTestServer(t)
	ep := newTestEndpoint(t, hs)
	clientDev := newFakeDevice()
	t.Cleanup(func() { clientDev.Close() })
	client, err := NewClient(clientDev, ep, net.ParseIP("10.200.0.2"), ep.EncKey(), log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx) }()
	defer func() {
		cancel()
		clientDev.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("client did not stop")
		}
	}()

	up := testPacket(net.IPv4(10, 200, 0, 2), net.IPv4(192, 168, 1, 100), "uplink")
	clientDev.added <- up
	select {
	case got := <-serverDev.written:
		if !bytes.Equal(got, up) {
			t.Fatalf("uplink mismatch: got %d bytes", len(got))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("uplink packet did not reach gateway TUN")
	}

	down := testPacket(net.IPv4(192, 168, 1, 100), net.IPv4(10, 200, 0, 2), "downlink")
	server.routeFromTUN(append(down, 0xaa, 0xbb)) // trailing bytes are trimmed
	select {
	case got := <-clientDev.written:
		if !bytes.Equal(got, down) {
			t.Fatalf("downlink mismatch: got %d bytes", len(got))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("downlink packet did not reach client TUN")
	}
}

func TestGatewayRejectsWrongSourceIP(t *testing.T) {
	_, serverDev, hs := newTestServer(t)
	ep := newTestEndpoint(t, hs)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := ep.Dial(ctx)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close()

	bad := testPacket(net.IPv4(10, 200, 0, 99), net.IPv4(192, 168, 1, 100), "spoof")
	plain, err := proto.EncodeFrames([][]byte{bad})
	if err != nil {
		t.Fatalf("EncodeFrames: %v", err)
	}
	sealed, err := proto.SealSeq(ep.EncKey(), 1, plain)
	if err != nil {
		t.Fatalf("SealSeq: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, sealed); err != nil {
		t.Fatalf("WriteMessage: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("gateway must close the WebSocket after a spoofed source IP")
	}
	select {
	case pkt := <-serverDev.written:
		t.Fatalf("gateway wrote spoofed packet to TUN: %d bytes", len(pkt))
	default:
	}
}

func TestPolicyAllowsDestination(t *testing.T) {
	p, err := (Policy{
		Routes: []string{"192.168.1.100/32", "10.0.1.0/24"},
		MTU:    1400,
	}).Normalized(1400)
	if err != nil {
		t.Fatalf("Normalized: %v", err)
	}
	for _, ip := range []string{"192.168.1.100", "10.0.1.10"} {
		if !p.AllowsDestination(net.ParseIP(ip)) {
			t.Fatalf("destination %s should be allowed", ip)
		}
	}
	for _, ip := range []string{"192.168.1.101", "10.0.23.1", "8.8.8.8", "::1"} {
		if p.AllowsDestination(net.ParseIP(ip)) {
			t.Fatalf("destination %s should be rejected", ip)
		}
	}
}

func TestGatewayDropsOutOfPolicyDestination(t *testing.T) {
	_, serverDev, hs := newTestServer(t)
	ep := newTestEndpoint(t, hs)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := ep.Dial(ctx)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer conn.Close()

	blocked := testPacket(net.IPv4(10, 200, 0, 2), net.IPv4(10, 0, 1, 10), "blocked")
	plain, err := proto.EncodeFrames([][]byte{blocked})
	if err != nil {
		t.Fatalf("EncodeFrames: %v", err)
	}
	sealed, err := proto.SealSeq(ep.EncKey(), 1, plain)
	if err != nil {
		t.Fatalf("SealSeq: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, sealed); err != nil {
		t.Fatalf("WriteMessage blocked: %v", err)
	}
	select {
	case pkt := <-serverDev.written:
		t.Fatalf("gateway wrote out-of-policy packet to TUN: %d bytes", len(pkt))
	case <-time.After(250 * time.Millisecond):
		// Expected: the packet was dropped without closing the session.
	}

	allowed := testPacket(net.IPv4(10, 200, 0, 2), net.IPv4(192, 168, 1, 100), "allowed")
	plain, err = proto.EncodeFrames([][]byte{allowed})
	if err != nil {
		t.Fatalf("EncodeFrames allowed: %v", err)
	}
	sealed, err = proto.SealSeq(ep.EncKey(), 2, plain)
	if err != nil {
		t.Fatalf("SealSeq allowed: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, sealed); err != nil {
		t.Fatalf("WriteMessage allowed: %v", err)
	}
	select {
	case got := <-serverDev.written:
		if !bytes.Equal(got, allowed) {
			t.Fatalf("allowed uplink mismatch: got %d bytes", len(got))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("gateway did not forward the allowed packet after dropping the out-of-policy one")
	}
}

func TestGatewayRequiresValidSignature(t *testing.T) {
	_, _, hs := newTestServer(t)
	req, err := http.NewRequest(http.MethodGet, hs.URL+PathWebSocket, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(HeaderClient, "alice")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status=%d want %d", resp.StatusCode, http.StatusUnauthorized)
	}
}

func TestGatewayHealthEndpoint(t *testing.T) {
	_, _, hs := newTestServer(t)
	resp, err := http.Get(hs.URL + PathHealth)
	if err != nil {
		t.Fatalf("health request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health code=%d want 200", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if ok, _ := body["ok"].(bool); !ok {
		t.Fatalf("health body=%v", body)
	}
}

func TestGatewayConfigEndpoint(t *testing.T) {
	_, _, hs := newTestServer(t)
	headers, err := proto.NewSignedHeaders(proto.MacKey(testToken), http.MethodGet, PathConfig, nil, time.Now())
	if err != nil {
		t.Fatalf("NewSignedHeaders: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, hs.URL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = headers
	req.Header.Set(HeaderClient, "alice")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("config request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config code=%d want 200", resp.StatusCode)
	}
	var got ConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode policy: %v", err)
	}
	if got.Version != 2 || got.MTU != 1400 || len(got.Routes) != 1 || got.Routes[0] != "192.168.1.0/24" || len(got.DNS) != 1 || got.DNS[0] != "192.168.1.1" {
		t.Fatalf("policy=%+v", got)
	}
	if got.VirtualIP != "10.200.0.2" {
		t.Fatalf("virtual_ip=%q want 10.200.0.2", got.VirtualIP)
	}
}

func TestGatewayConfigVirtualIPIsolation(t *testing.T) {
	dev := newFakeDevice()
	srv, err := NewServer(ServerConfig{
		Listen:      "127.0.0.1:0",
		TUNAddr:     "10.200.0.1/24",
		PendingFile: filepath.Join(t.TempDir(), "pending.json"),
		Clients: []ClientEntry{
			{ID: "alice", Token: testToken, IP: "10.200.0.2"},
			{ID: "bob", Token: strings.Repeat("b", 32), IP: "10.200.0.10"},
			{ID: "carol", Token: strings.Repeat("c", 32), IP: "10.200.0.11"},
		},
		Policy: Policy{Version: 2, Routes: []string{"192.168.1.0/24"}, DNS: []string{"192.168.1.1"}, MTU: 1400},
	}, dev, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	// Simulate an authenticated runtime client whose IP is missing/unassigned:
	// the config endpoint must still serve the shared policy and simply omit
	// virtual_ip. (NewServer rejects such entries at load time, so start from a
	// valid entry and clear the resolved runtime state.)
	srv.clients["carol"].ip = nil
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		hs.Close()
		dev.Close()
	})
	// A signed request may even contain a virtual_ip query parameter, but the
	// response must still be derived only from the authenticated identity.
	query := "?virtual_ip=10.200.0.99&client=bob"
	uri := PathConfig + query
	headers, err := proto.NewSignedHeaders(proto.MacKey(testToken), http.MethodGet, uri, nil, time.Now())
	if err != nil {
		t.Fatalf("NewSignedHeaders: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, hs.URL+uri, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = headers
	req.Header.Set(HeaderClient, "alice")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("config request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config code=%d want 200 body=%s", resp.StatusCode, body)
	}
	var alice ConfigResponse
	if err := json.Unmarshal(body, &alice); err != nil {
		t.Fatalf("decode alice config: %v", err)
	}
	if alice.VirtualIP != "10.200.0.2" {
		t.Fatalf("alice virtual_ip=%q want 10.200.0.2", alice.VirtualIP)
	}
	if strings.Contains(string(body), "10.200.0.10") || strings.Contains(string(body), "10.200.0.99") {
		t.Fatalf("alice response leaked another address: %s", body)
	}

	bobHeaders, err := proto.NewSignedHeaders(proto.MacKey(strings.Repeat("b", 32)), http.MethodGet, PathConfig, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bobReq, err := http.NewRequest(http.MethodGet, hs.URL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	bobReq.Header = bobHeaders
	bobReq.Header.Set(HeaderClient, "bob")
	bobResp, err := http.DefaultClient.Do(bobReq)
	if err != nil {
		t.Fatal(err)
	}
	var bob ConfigResponse
	if err := json.NewDecoder(bobResp.Body).Decode(&bob); err != nil {
		t.Fatalf("decode bob config: %v", err)
	}
	bobResp.Body.Close()
	if bob.VirtualIP != "10.200.0.10" {
		t.Fatalf("bob virtual_ip=%q want 10.200.0.10", bob.VirtualIP)
	}

	// A pair-approved client without an assigned IP still receives the policy,
	// but its response must not include a virtual_ip field (and no zero values).
	carolHeaders, err := proto.NewSignedHeaders(proto.MacKey(strings.Repeat("c", 32)), http.MethodGet, PathConfig, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	carolReq, err := http.NewRequest(http.MethodGet, hs.URL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	carolReq.Header = carolHeaders
	carolReq.Header.Set(HeaderClient, "carol")
	carolResp, err := http.DefaultClient.Do(carolReq)
	if err != nil {
		t.Fatal(err)
	}
	carolBody, _ := io.ReadAll(carolResp.Body)
	carolResp.Body.Close()
	if carolResp.StatusCode != http.StatusOK {
		t.Fatalf("carol status=%d want 200 body=%s", carolResp.StatusCode, carolBody)
	}
	var carol ConfigResponse
	if err := json.Unmarshal(carolBody, &carol); err != nil {
		t.Fatalf("decode carol config: %v", err)
	}
	if carol.VirtualIP != "" {
		t.Fatalf("carol virtual_ip=%q want empty", carol.VirtualIP)
	}
	if carol.Version != 2 || len(carol.Routes) != 1 {
		t.Fatalf("carol lost policy: %+v", carol)
	}
	if strings.Contains(string(carolBody), `"virtual_ip"`) {
		t.Fatalf("carol response should omit unassigned virtual_ip: %s", carolBody)
	}

	// Unknown client and missing signature must not return any policy or IP.
	for _, tc := range []struct {
		name    string
		headers http.Header
	}{
		{name: "unknown-client", headers: http.Header{HeaderClient: {"mallory"}}},
		{name: "unsigned", headers: http.Header{HeaderClient: {"alice"}}},
	} {
		req, err := http.NewRequest(http.MethodGet, hs.URL+PathConfig, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header = tc.headers
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s status=%d want 401", tc.name, resp.StatusCode)
		}
		if strings.Contains(string(body), "10.200.0") || strings.Contains(string(body), `"routes"`) {
			t.Fatalf("%s leaked config data: %s", tc.name, body)
		}
	}

	persisted, err := json.Marshal(srv.cfg.Policy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(persisted), "virtual_ip") {
		t.Fatalf("server policy gained a client-specific field: %s", persisted)
	}
}

func TestServerAllowsZeroClients(t *testing.T) {
	dev := newFakeDevice()
	srv, err := NewServer(ServerConfig{
		Listen:      "127.0.0.1:0",
		TUNAddr:     "10.200.0.1/24",
		PendingFile: filepath.Join(t.TempDir(), "pending.json"),
		Clients:     []ClientEntry{},
		Policy: Policy{
			Version: 1,
			Routes:  []string{"192.168.1.0/24"},
			MTU:     1400,
		},
	}, dev, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer with zero clients: %v", err)
	}
	hs := httptest.NewServer(srv.Handler())
	defer func() {
		hs.Close()
		dev.Close()
	}()

	resp, err := http.Get(hs.URL + PathHealth)
	if err != nil {
		t.Fatalf("health request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status=%d want 200", resp.StatusCode)
	}

	req, err := http.NewRequest(http.MethodGet, hs.URL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(HeaderClient, "removed-device")
	cfgResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("config request: %v", err)
	}
	cfgResp.Body.Close()
	if cfgResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("config status=%d want 401", cfgResp.StatusCode)
	}
}

func TestGatewayConfigRequiresSignature(t *testing.T) {
	_, _, hs := newTestServer(t)
	req, err := http.NewRequest(http.MethodGet, hs.URL+PathConfig, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(HeaderClient, "alice")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("config request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("config status=%d want 401", resp.StatusCode)
	}
}

func TestFetchPolicy(t *testing.T) {
	want := ConfigResponse{
		Policy:    Policy{Version: 3, Routes: []string{"10.0.0.0/8"}, DNS: []string{"10.0.0.1"}, MTU: 1380},
		VirtualIP: "10.200.0.9",
	}
	var calls atomic.Int32
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != PathConfig {
			http.NotFound(w, r)
			return
		}
		if _, err := proto.VerifyRequest(r.Method, r.URL.RequestURI(), r.Header, nil, proto.MacKey(testToken), time.Now()); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Header.Get(HeaderClient) != "alice" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(want)
	}))
	defer hs.Close()

	got, err := FetchPolicy(context.Background(), hs.Client(), hs.URL+"/wv/", "alice", testToken)
	if err != nil {
		t.Fatalf("FetchPolicy: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("policy requests=%d want 1", calls.Load())
	}
	if got.Version != want.Version || got.MTU != want.MTU || !reflect.DeepEqual(got.Routes, want.Routes) || !reflect.DeepEqual(got.DNS, want.DNS) {
		t.Fatalf("policy=%+v want %+v", got, want)
	}
	if got.VirtualIP != want.VirtualIP {
		t.Fatalf("virtual_ip=%q want %q", got.VirtualIP, want.VirtualIP)
	}
}

func TestFetchPolicyVirtualIPCompatibility(t *testing.T) {
	want := Policy{Version: 3, Routes: []string{"10.0.0.0/8"}, DNS: []string{"10.0.0.1"}, MTU: 1380}
	cases := []struct {
		name    string
		payload string
		wantIP  string
		wantErr bool
	}{
		{name: "missing-field", payload: `{"version":3,"routes":["10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1380}`, wantIP: ""},
		{name: "valid-field", payload: `{"version":3,"routes":["10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1380,"virtual_ip":"10.200.0.9"}`, wantIP: "10.200.0.9"},
		{name: "null-field", payload: `{"version":3,"routes":["10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1380,"virtual_ip":null}`, wantIP: ""},
		{name: "cidr-rejected", payload: `{"version":3,"routes":["10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1380,"virtual_ip":"10.200.0.9/24"}`, wantErr: true},
		{name: "ipv6-rejected", payload: `{"version":3,"routes":["10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1380,"virtual_ip":"fd00::2"}`, wantErr: true},
		{name: "garbage-rejected", payload: `{"version":3,"routes":["10.0.0.0/8"],"dns":["10.0.0.1"],"mtu":1380,"virtual_ip":"not-an-ip"}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.payload)
			}))
			defer hs.Close()
			got, err := FetchPolicy(context.Background(), hs.Client(), hs.URL+"/wv/", "alice", testToken)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FetchPolicy succeeded, want error; got=%+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("FetchPolicy: %v", err)
			}
			if got.VirtualIP != tc.wantIP {
				t.Fatalf("virtual_ip=%q want %q", got.VirtualIP, tc.wantIP)
			}
			if got.Version != want.Version || got.MTU != want.MTU {
				t.Fatalf("policy=%+v want %+v", got.Policy, want)
			}
		})
	}
}

func TestPolicyNormalized(t *testing.T) {
	p := Policy{
		Routes: []string{" 192.168.1.7/24 ", "10.0.0.0/8"},
		DNS:    []string{" 10.0.0.1 "},
	}
	got, err := p.Normalized(1400)
	if err != nil {
		t.Fatalf("Normalized: %v", err)
	}
	if got.Version != 1 || got.MTU != 1400 || got.Routes[0] != "192.168.1.0/24" || got.DNS[0] != "10.0.0.1" {
		t.Fatalf("policy=%+v", got)
	}
	bad := []Policy{
		{Routes: nil, MTU: 1400},
		{Routes: []string{"0.0.0.0/0"}, MTU: 1400},
		{Routes: []string{"192.168.1.0/24", "192.168.1.7/24"}, MTU: 1400},
		{Routes: []string{"192.168.1.0/24"}, DNS: []string{"2001:db8::1"}, MTU: 1400},
		{Routes: []string{"192.168.1.0/24"}, MTU: 500},
	}
	for _, p := range bad {
		if _, err := p.Normalized(1400); err == nil {
			t.Fatalf("expected error for %+v", p)
		}
	}
}

func pairStatusWithCode(t *testing.T, baseURL, id, code string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+PathPairStatus+"?id="+id, nil)
	if err != nil {
		t.Fatalf("new pair status request: %v", err)
	}
	if code != "" {
		req.Header.Set(HeaderPairCode, code)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("pair status request: %v", err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode pair status: %v", err)
	}
	return resp.StatusCode, body
}

func TestPairStatusRecordsPendingAndOneTimeClaim(t *testing.T) {
	dev := newFakeDevice()
	claimCode := "0123456789abcdef0123456789abcdef"
	claimHash := hashPairCode(claimCode)
	baseNow := time.Now()
	claimExpiry := baseNow.Add(5 * time.Minute).Unix()
	cfgDir := t.TempDir()
	serverCfg := ServerConfig{
		Listen:      "127.0.0.1:0",
		TUNAddr:     "10.200.0.1/24",
		PendingFile: filepath.Join(cfgDir, "pending.json"),
		Clients: []ClientEntry{{
			ID:               "alice",
			Token:            testToken,
			IP:               "10.200.0.2",
			PairClaimHash:    claimHash,
			PairClaimExpires: claimExpiry,
		}},
		Policy: Policy{Version: 1, Routes: []string{"192.168.1.0/24"}, MTU: 1400},
	}
	configPath := filepath.Join(cfgDir, "gateway.json")
	cfgData, err := json.Marshal(serverCfg)
	if err != nil {
		t.Fatalf("marshal server config: %v", err)
	}
	if err := os.WriteFile(configPath, cfgData, 0o600); err != nil {
		t.Fatalf("write server config: %v", err)
	}
	srv, err := NewServer(serverCfg, dev, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.SetConfigPath(configPath)
	srv.now = func() time.Time { return baseNow }
	hs := httptest.NewServer(srv.Handler())
	defer func() {
		hs.Close()
		dev.Close()
	}()

	// Missing pair code must be rejected with 400 and never record pending.
	code, _ := pairStatusWithCode(t, hs.URL, "android-test123", "")
	if code != http.StatusBadRequest {
		t.Fatalf("missing pair code status=%d want 400", code)
	}

	// Valid unapproved client records pending with hashed pair code.
	for i := 0; i < 2; i++ {
		baseNow = baseNow.Add(2 * time.Second)
		status, body := pairStatusWithCode(t, hs.URL, "android-test123", claimCode)
		if status != http.StatusOK {
			t.Fatalf("pending status=%d want 200", status)
		}
		if approved, _ := body["approved"].(bool); approved {
			t.Fatalf("pending client must not be approved: %v", body)
		}
	}
	entries := loadPendingClients(srv.pendingFile)
	if len(entries) != 1 || entries[0].ID != "android-test123" {
		t.Fatalf("pending entries=%+v", entries)
	}
	if entries[0].PairHash != claimHash {
		t.Fatalf("pending pair_hash=%q want %q", entries[0].PairHash, claimHash)
	}
	// 同一 ID 的后续轮询在内存中聚合计数，磁盘最多每 5 秒合并写一次。
	srv.pendingMu.Lock()
	cached := srv.pendingCache["android-test123"]
	srv.pendingMu.Unlock()
	if cached == nil || cached.Count != 2 {
		t.Fatalf("in-memory pending entry=%+v want count 2", cached)
	}

	// 无效 ID 不应写入待审批列表。
	code, _ = pairStatusWithCode(t, hs.URL, "bad%20id", claimCode)
	if code != http.StatusBadRequest {
		t.Fatalf("bad id status=%d want 400", code)
	}
	if got := loadPendingClients(srv.pendingFile); len(got) != 1 {
		t.Fatalf("invalid id added pending entry: %+v", got)
	}

	// 错误配对码无法领取已批准设备的 token。
	code, body := pairStatusWithCode(t, hs.URL, "alice", "fedcba9876543210fedcba9876543210")
	if code != http.StatusConflict || body["token"] != nil {
		t.Fatalf("wrong code status=%d body=%v", code, body)
	}

	// 正确配对码可领取 token；TTL 内重复领取必须幂等返回相同结果。
	for i := 0; i < 3; i++ {
		code, approved := pairStatusWithCode(t, hs.URL, "alice", claimCode)
		if code != http.StatusOK || approved["approved"] != true || approved["token"] != testToken || approved["virtual_ip"] != "10.200.0.2" {
			t.Fatalf("claim #%d status=%d response=%v", i, code, approved)
		}
		if approved["pair_hint"] != pairHintFor(claimHash) {
			t.Fatalf("claim pair_hint=%v want %q", approved["pair_hint"], pairHintFor(claimHash))
		}
	}
	// 成功领取后不删除配置中的 claim，TTL 内仍可重复领取。
	cfg, err := LoadServerConfig(configPath)
	if err != nil || len(cfg.Clients) != 1 || cfg.Clients[0].PairClaimHash != claimHash || cfg.Clients[0].Token != testToken || cfg.Clients[0].PairClaimExpires != claimExpiry {
		t.Fatalf("claim cleared/changed on disk: cfg=%+v err=%v", cfg, err)
	}

	// 配对码错误时返回 already_paired，且不能泄露配对码指纹。
	code, wrong := pairStatusWithCode(t, hs.URL, "alice", "fedcba9876543210fedcba9876543210")
	if code != http.StatusConflict || wrong["error"] != "already_paired" || wrong["token"] != nil || wrong["pair_hint"] != nil {
		t.Fatalf("wrong code status=%d body=%v", code, wrong)
	}

	// 超过领取 TTL 后返回 410 pair_claim_expired，但保留 claim 供管理员重新批准。
	baseNow = baseNow.Add(PairClaimTTL + time.Second)
	code, expired := pairStatusWithCode(t, hs.URL, "alice", claimCode)
	if code != http.StatusGone || expired["error"] != "pair_claim_expired" || expired["pair_hint"] != pairHintFor(claimHash) || expired["token"] != nil {
		t.Fatalf("expired claim status=%d body=%v", code, expired)
	}
	if got := strings.TrimSpace(claimHash); got == "" {
		t.Fatal("claim hash unexpectedly empty")
	}
}

func TestClientQueueByteAccountingDoesNotGoNegative(t *testing.T) {
	c := &serverClient{notify: make(chan struct{})}
	pkt := make([]byte, 100)
	for i := 0; i < 10; i++ {
		c.enqueue(pkt)
	}
	batch := c.takeBatchLocked()
	if len(batch) != 10 {
		t.Fatalf("batch len=%d want 10", len(batch))
	}
	if c.queued != 0 {
		t.Fatalf("c.queued=%d want 0", c.queued)
	}
}
