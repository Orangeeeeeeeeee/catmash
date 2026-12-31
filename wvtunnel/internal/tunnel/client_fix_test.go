package tunnel

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"gzvpn/internal/proto"
)

func buildIPv4(src, dst string, payload []byte) []byte {
	pkt := make([]byte, 20+len(payload))
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(len(pkt)))
	pkt[8] = 64
	pkt[9] = 17
	copy(pkt[12:16], net.ParseIP(src).To4())
	copy(pkt[16:20], net.ParseIP(dst).To4())
	copy(pkt[20:], payload)
	return pkt
}

func wsURLFor(hs *httptest.Server) string {
	return "ws" + strings.TrimPrefix(hs.URL, "http") + PathWebSocket
}

func testClient(t *testing.T, dev *fakeDevice, hs *httptest.Server) *Client {
	t.Helper()
	ep, err := NewGatewayEndpoint(wsURLFor(hs), "alice", testToken, nil)
	if err != nil {
		t.Fatalf("NewGatewayEndpoint: %v", err)
	}
	_, subnet, err := net.ParseCIDR("10.200.0.0/24")
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewClient(dev, ep, net.ParseIP("10.200.0.2"), ep.EncKey(), log.New(io.Discard, "", 0), subnet)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

func sendSealed(t *testing.T, conn *websocket.Conn, key []byte, seq uint64, packets [][]byte) {
	t.Helper()
	plain, err := proto.EncodeFrames(packets)
	if err != nil {
		t.Fatalf("EncodeFrames: %v", err)
	}
	sealed, err := proto.SealSeq(key, seq, plain)
	if err != nil {
		t.Fatalf("SealSeq: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, sealed); err != nil {
		t.Fatalf("WriteMessage: %v", err)
	}
}

func TestClientSkipsInvalidDownlinkPacketsAndFiltersSpoofedSources(t *testing.T) {
	upgrader := websocket.Upgrader{}
	done := make(chan struct{})
	key := proto.EncKey(testToken)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		// Frame 1: one malformed (too short) packet plus one valid packet.
		sendSealed(t, conn, key, 1, [][]byte{
			{0x45, 0, 0},
			buildIPv4("192.168.1.5", "10.200.0.2", []byte("good-1")),
		})
		// Frame 2: spoofed source (our own VIP), multicast destination and
		// subnet broadcast destination must all be dropped.
		sendSealed(t, conn, key, 2, [][]byte{
			buildIPv4("10.200.0.2", "10.200.0.2", []byte("spoof")),
			buildIPv4("192.168.1.5", "224.0.0.1", []byte("mcast")),
			buildIPv4("192.168.1.5", "10.200.0.255", []byte("bcast")),
		})
		// Frame 3: another valid packet; the session must still be alive.
		sendSealed(t, conn, key, 3, [][]byte{
			buildIPv4("192.168.1.6", "10.200.0.2", []byte("good-2")),
		})
		<-done
	}))
	defer hs.Close()
	dev := newFakeDevice()
	defer dev.Close()
	c := testClient(t, dev, hs)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- c.Run(ctx) }()

	readPkt := func() []byte {
		t.Helper()
		select {
		case pkt := <-dev.written:
			return pkt
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for downlink packet")
			return nil
		}
	}
	first := readPkt()
	second := readPkt()
	if got := string(first[20:]); got != "good-1" {
		t.Fatalf("first delivered payload=%q want good-1", got)
	}
	if got := string(second[20:]); got != "good-2" {
		t.Fatalf("second delivered payload=%q want good-2", got)
	}
	if got := c.invalidDrops.Load(); got != 1 {
		t.Fatalf("invalidDrops=%d want 1", got)
	}
	if got := c.rejectedDrops.Load(); got != 3 {
		t.Fatalf("rejectedDrops=%d want 3 (own src, multicast, broadcast)", got)
	}
	// No spurious packet should have reached the TUN device.
	select {
	case pkt := <-dev.written:
		t.Fatalf("unexpected extra downlink packet delivered: %x", pkt)
	case <-time.After(50 * time.Millisecond):
	}
	close(done)
	cancel()
	select {
	case <-runErr:
	case <-time.After(2 * time.Second):
		t.Fatal("client Run did not stop")
	}
}

func TestClientRejectsNonSequentialDownlinkFrame(t *testing.T) {
	upgrader := websocket.Upgrader{}
	key := proto.EncKey(testToken)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		// First downlink frame must be seq 1; sending 2 must end the session.
		sendSealed(t, conn, key, 2, [][]byte{buildIPv4("192.168.1.5", "10.200.0.2", []byte("late"))})
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer hs.Close()
	dev := newFakeDevice()
	defer dev.Close()
	c := testClient(t, dev, hs)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := c.session(ctx, make(chan []byte))
	if err == nil || !strings.Contains(err.Error(), "序号不连续") {
		t.Fatalf("session error=%v, want sequence mismatch", err)
	}
	select {
	case pkt := <-dev.written:
		t.Fatalf("out-of-order frame packet must not be delivered: %x", pkt)
	default:
	}
}

func TestClientRetriesAfter429(t *testing.T) {
	var requests atomic.Int32
	upgrader := websocket.Upgrader{}
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer hs.Close()
	dev := newFakeDevice()
	defer dev.Close()
	c := testClient(t, dev, hs)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for requests.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("client did not retry after 429 (requests=%d)", requests.Load())
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Still running after the retry; 429 must not stop the client.
	select {
	case err := <-done:
		t.Fatalf("client Run stopped after 429: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("client Run did not stop after cancel")
	}
}

func TestClientStopsPermanentlyOn401(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer hs.Close()
	dev := newFakeDevice()
	defer dev.Close()
	c := testClient(t, dev, hs)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := c.Run(ctx)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Run error=%v, want ErrUnauthorized", err)
	}
}

func TestFetchPolicyClassifies401And429(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{http.StatusUnauthorized, ErrUnauthorized},
		{http.StatusTooManyRequests, ErrRateLimited},
	} {
		hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "7")
			http.Error(w, "nope", tc.status)
		}))
		_, err := FetchPolicy(context.Background(), hs.Client(), hs.URL+"/wv/", "alice", testToken)
		hs.Close()
		if !errors.Is(err, tc.want) {
			t.Fatalf("status %d error=%v, want %v", tc.status, err, tc.want)
		}
	}
}
