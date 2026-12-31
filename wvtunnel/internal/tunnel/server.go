package tunnel

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"gzvpn/internal/proto"
	"gzvpn/internal/tundev"
)

const (
	maxClientQueuePackets = 2048
	maxClientQueueBytes   = 2 << 20
	maxReplayPerClient    = 1024
	maxReplayEntries      = 8192
	maxPendingEntries     = 100
	pendingGlobalLimit    = 60
	pendingNewPerIPLimit  = 10
	pendingGlobalWindow   = time.Minute
	pendingWriteDebounce  = 5 * time.Second

	// PairClaimTTL is how long an approved claim stays claimable after LuCI
	// writes /wv/pair/status response credentials.
	PairClaimTTL = 300 * time.Second
	// PendingTTL is how long an unapproved pending request stays valid.
	PendingTTL = 600 * time.Second
	// PendingFreshWindow is how recent LuCI requires last_seen to be before
	// approving a pending device (enforced by LuCI).
	PendingFreshWindow = 30 * time.Second
)

var pairCodeRE = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  16 * 1024,
	WriteBufferSize: 16 * 1024,
	// Authentication is an HMAC over the handshake, not a browser cookie, so
	// the Origin header has no security meaning here.
	CheckOrigin: func(*http.Request) bool { return true },
}

type serverClient struct {
	id     string
	token  string
	ip     net.IP
	encKey []byte
	macKey []byte
	mu     sync.Mutex
	queue  [][]byte
	queued int
	notify chan struct{}
	// policyDrops counts uplink packets rejected because their destination is
	// outside the gateway-distributed policy. Logging is throttled so a
	// client cannot flood the gateway log.
	policyDrops  atomic.Uint64
	invalidDrops atomic.Uint64

	// Pairing claim ticket written by LuCI on approve. It is intentionally
	// never cleared by a successful claim: the claim response is idempotent
	// within PairClaimTTL and survives gateway restarts.
	claimMu          sync.Mutex
	pairClaimHash    string
	pairClaimExpires int64

	// Only the latest WebSocket session is active for a client.
	connMu     sync.Mutex
	conn       *websocket.Conn
	connCancel context.CancelFunc
}

type PendingClient struct {
	ID         string    `json:"id"`
	RemoteAddr string    `json:"remote_addr"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
	Count      int       `json:"count"`
	PairHash   string    `json:"pair_hash,omitempty"`
}

type Server struct {
	cfg        ServerConfig
	configPath string
	dev        tundev.Device
	logger     *log.Logger
	now        func() time.Time
	clients    map[string]*serverClient
	byIP       map[string]*serverClient

	// Replay nonce table, bucketed per client. Per-client quotas return 429
	// only to the offending client; the global table evicts the oldest entry
	// once full so one client can never lock everyone else out.
	replayMu    sync.Mutex
	replay      map[string]*replayBucket
	replayTotal int

	// Pending pairing requests are aggregated in memory and merged with the
	// on-disk file under the same .wvtun.lock used by LuCI.
	pendingMu        sync.Mutex
	pendingFile      string
	pendingLoaded    bool
	pendingCache     map[string]*pendingEntry
	pendingSeen      map[string]time.Time
	pendingNewIP     map[string]int
	pendingWin       time.Time
	pendingCnt       int
	pendingDirty     bool
	pendingLastFlush time.Time

	wsMu    sync.Mutex
	wsConns map[*websocket.Conn]struct{}
}

func NewServer(cfg ServerConfig, dev tundev.Device, logger *log.Logger) (*Server, error) {
	cfg, err := cfg.Normalized()
	if err != nil {
		return nil, err
	}
	if dev == nil {
		return nil, errors.New("缺少 TUN 设备")
	}
	if logger == nil {
		logger = log.Default()
	}
	s := &Server{
		cfg:          cfg,
		dev:          dev,
		logger:       logger,
		now:          time.Now,
		clients:      make(map[string]*serverClient),
		byIP:         make(map[string]*serverClient),
		replay:       make(map[string]*replayBucket),
		pendingFile:  cfg.PendingFile,
		pendingSeen:  make(map[string]time.Time),
		pendingNewIP: make(map[string]int),
		wsConns:      make(map[*websocket.Conn]struct{}),
	}
	for _, entry := range cfg.Clients {
		ip := net.ParseIP(entry.IP).To4()
		c := &serverClient{
			id:               entry.ID,
			token:            entry.Token,
			ip:               ip,
			encKey:           proto.EncKey(entry.Token),
			macKey:           proto.MacKey(entry.Token),
			notify:           make(chan struct{}),
			pairClaimHash:    strings.ToLower(strings.TrimSpace(entry.PairClaimHash)),
			pairClaimExpires: entry.PairClaimExpires,
		}
		s.clients[entry.ID] = c
		s.byIP[ip.String()] = c
	}
	return s, nil
}

// SetConfigPath records the gateway.json path for diagnostics. Pair claims are
// intentionally retained on disk after a successful claim (idempotent claim
// within PairClaimTTL), so the server no longer rewrites the config file.
func (s *Server) SetConfigPath(path string) {
	s.configPath = path
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(PathWebSocket, s.handleWebSocket)
	mux.HandleFunc(PathConfig, s.handleConfig)
	mux.HandleFunc(PathPairStatus, s.handlePairStatus)
	mux.HandleFunc(PathHealth, s.handleHealth)
	if len(s.cfg.allowedPeerNets) == 0 {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := net.ParseIP(remoteHost(r.RemoteAddr))
		allowed := false
		if ip != nil {
			ip4 := ip.To4()
			for _, network := range s.cfg.allowedPeerNets {
				if ip4 != nil && network.Contains(ip4) {
					allowed = true
					break
				}
			}
		}
		if !allowed {
			s.logger.Printf("拒绝来自非 allowed_peers 来源的请求: %s %s", r.RemoteAddr, r.URL.Path)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	httpSrv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	errCh := make(chan error, 2)
	go func() {
		err := httpSrv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()
	go func() {
		errCh <- s.serveTUNLoop(ctx)
	}()
	go s.runPendingJanitor(ctx)
	s.logger.Printf("gateway listening on %s, tun=%s", s.cfg.Listen, s.cfg.TUN)
	var firstErr error
	select {
	case <-ctx.Done():
	case firstErr = <-errCh:
	}
	cancel()
	_ = s.dev.Close()
	s.closeWebSockets()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutdownCancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		_ = httpSrv.Close()
	}
	if firstErr != nil && !errors.Is(firstErr, context.Canceled) &&
		!errors.Is(firstErr, net.ErrClosed) && !errors.Is(firstErr, os.ErrClosed) {
		return firstErr
	}
	return nil
}

func (s *Server) serveTUNLoop(ctx context.Context) error {
	buf := make([]byte, 65535)
	for {
		n, err := s.dev.ReadPacket(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, os.ErrClosed) || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("读取 TUN 失败: %w", err)
		}
		if n > 0 {
			s.routeFromTUN(buf[:n])
		}
		select {
		case <-ctx.Done():
			return nil
		default:
		}
	}
}

// routeFromTUN queues one kernel-originated packet for the client owning its
// destination virtual IP.
func (s *Server) routeFromTUN(pkt []byte) {
	trimmed, ok := ipv4Packet(pkt)
	if !ok {
		return
	}
	_, dst, ok := packetSrcDst(trimmed)
	if !ok {
		return
	}
	c := s.byIP[dst.To4().String()]
	if c == nil {
		return
	}
	c.enqueue(trimmed)
}

func (c *serverClient) enqueue(pkt []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(pkt) == 0 {
		return
	}
	for len(c.queue) > 0 && (len(c.queue) >= maxClientQueuePackets || c.queued+len(pkt) > maxClientQueueBytes) {
		c.queued -= len(c.queue[0])
		c.queue[0] = nil
		c.queue = c.queue[1:]
	}
	if c.queued+len(pkt) > maxClientQueueBytes {
		return
	}
	cp := append([]byte(nil), pkt...)
	c.queue = append(c.queue, cp)
	c.queued += len(cp)
	close(c.notify)
	c.notify = make(chan struct{})
}

// waitNextBatch returns queued packets immediately, or waits until wait has
// elapsed when the queue is empty.
func (c *serverClient) waitNextBatch(ctx context.Context, wait time.Duration) ([][]byte, error) {
	deadline := time.Now().Add(wait)
	for {
		c.mu.Lock()
		if len(c.queue) > 0 {
			batch := c.takeBatchLocked()
			c.mu.Unlock()
			return batch, nil
		}
		if wait <= 0 {
			c.mu.Unlock()
			return nil, nil
		}
		notify := c.notify
		c.mu.Unlock()
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, nil
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-notify:
			timer.Stop()
		case <-timer.C:
			timer.Stop()
			return nil, nil
		}
	}
}

func (c *serverClient) takeBatchLocked() [][]byte {
	frameTotal := 0
	pktBytes := 0
	count := 0
	for count < len(c.queue) && count < proto.MaxBatchPackets {
		pLen := len(c.queue[count])
		size := 2 + pLen
		if frameTotal+size > proto.MaxBatchPlainBytes {
			break
		}
		frameTotal += size
		pktBytes += pLen
		count++
	}
	if count == 0 {
		return nil
	}
	batch := make([][]byte, count)
	copy(batch, c.queue[:count])
	for i := 0; i < count; i++ {
		c.queue[i] = nil
	}
	c.queue = c.queue[count:]
	if len(c.queue) == 0 {
		c.queue = nil
	}
	// enqueue counts raw packet bytes, so subtract raw packet bytes here to
	// avoid drifting negative and disabling maxClientQueueBytes.
	c.queued -= pktBytes
	if c.queued < 0 {
		c.queued = 0
	}
	return batch
}

// replayBucket holds one client's active nonces in insertion order. Because
// every nonce gets the same TTL, insertion order is also expiry order, so the
// front of order is both the oldest entry for global LRU eviction and the
// first entry to expire.
type replayBucket struct {
	entries map[string]time.Time
	order   []string
}

type replayDecision int

const (
	replayOK replayDecision = iota
	replayDuplicate
	replayQuota
)

const replayTTL = 2 * proto.MaxAuthSkew

func (s *Server) purgeReplayBucketLocked(b *replayBucket, now time.Time) int {
	removed := 0
	for len(b.order) > 0 {
		nonce := b.order[0]
		exp, ok := b.entries[nonce]
		if ok && exp.After(now) {
			break
		}
		delete(b.entries, nonce)
		b.order = b.order[1:]
		removed++
	}
	if len(b.entries) == 0 {
		b.order = nil
	}
	return removed
}

// checkReplay records one signed-request nonce for clientID. Duplicate nonces
// return replayDuplicate (401); a client that exceeds its own bucket quota
// returns replayQuota (429) without affecting any other client's bucket. When
// the global table is full the globally oldest entry is evicted.
func (s *Server) checkReplay(clientID, nonce string) replayDecision {
	now := s.now()
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	b := s.replay[clientID]
	if b == nil {
		b = &replayBucket{entries: make(map[string]time.Time)}
		s.replay[clientID] = b
	}
	s.replayTotal -= s.purgeReplayBucketLocked(b, now)
	if s.replayTotal < 0 {
		s.replayTotal = 0
	}
	if _, ok := b.entries[nonce]; ok {
		return replayDuplicate
	}
	if len(b.entries) >= maxReplayPerClient {
		return replayQuota
	}
	for s.replayTotal >= maxReplayEntries {
		var victim *replayBucket
		var victimExp time.Time
		for _, cand := range s.replay {
			if len(cand.order) == 0 {
				continue
			}
			exp := cand.entries[cand.order[0]]
			if victim == nil || exp.Before(victimExp) {
				victim = cand
				victimExp = exp
			}
		}
		if victim == nil {
			break
		}
		victimNonce := victim.order[0]
		delete(victim.entries, victimNonce)
		victim.order = victim.order[1:]
		s.replayTotal--
	}
	b.entries[nonce] = now.Add(replayTTL)
	b.order = append(b.order, nonce)
	s.replayTotal++
	if s.replayTotal > maxReplayEntries {
		s.replayTotal = maxReplayEntries
	}
	return replayOK
}

// replayQuotaRetryAfter reports a Retry-After value in whole seconds until the
// client's oldest bucket entry expires (bounded to the replay TTL).
func (s *Server) replayQuotaRetryAfter(clientID string) int {
	now := s.now()
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	b := s.replay[clientID]
	if b == nil || len(b.order) == 0 {
		return 1
	}
	oldest := b.entries[b.order[0]]
	d := oldest.Sub(now)
	if d <= 0 {
		return 1
	}
	secs := int((d + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	maxSecs := int(replayTTL / time.Second)
	if secs > maxSecs {
		secs = maxSecs
	}
	return secs
}

func (s *Server) clientFromSignedRequest(w http.ResponseWriter, r *http.Request, body []byte) (*serverClient, bool) {
	id := r.Header.Get(HeaderClient)
	c := s.clients[id]
	if c == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	nonce, err := proto.VerifyRequest(r.Method, r.URL.RequestURI(), r.Header, body, c.macKey, s.now())
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, false
	}
	switch s.checkReplay(c.id, nonce) {
	case replayDuplicate:
		http.Error(w, "replayed request", http.StatusUnauthorized)
		return nil, false
	case replayQuota:
		w.Header().Set("Retry-After", strconv.Itoa(s.replayQuotaRetryAfter(c.id)))
		http.Error(w, "rate limited", http.StatusTooManyRequests)
		return nil, false
	}
	return c, true
}

func (s *Server) clientFromWebSocketRequest(w http.ResponseWriter, r *http.Request) (*serverClient, bool) {
	// Never record unknown WebSocket handshakes as pending requests; a deleted
	// device retrying with its old token must not re-appear in pending.json.
	return s.clientFromSignedRequest(w, r, nil)
}

// handleConfig returns the gateway-distributed tunnel policy. Clients call it
// once before establishing the WebSocket data plane and cache the response as
// the last server-issued policy; there is no polling endpoint.
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2048))
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if len(body) != 0 {
		http.Error(w, "request body must be empty", http.StatusBadRequest)
		return
	}
	c, ok := s.clientFromSignedRequest(w, r, body)
	if !ok {
		return
	}
	// The virtual IP belongs to the authenticated client, not to the shared
	// policy. Copy the policy so the response never mutates (or persists) a
	// client-specific field into s.cfg.Policy.
	response := ConfigResponse{Policy: s.cfg.Policy}
	if ip := c.ip.To4(); ip != nil {
		response.VirtualIP = ip.String()
	}
	s.logger.Printf("下发隧道策略 client=%s virtual_ip=%s version=%d routes=%d dns=%d mtu=%d",
		c.id, response.VirtualIP, s.cfg.Policy.Version, len(s.cfg.Policy.Routes), len(s.cfg.Policy.DNS), s.cfg.Policy.MTU)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(response)
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	c, ok := s.clientFromWebSocketRequest(w, r)
	if !ok {
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Printf("WebSocket 升级失败 client=%s: %v", c.id, err)
		return
	}
	conn.SetReadLimit(wsMaxMessageBytes)

	sessionCtx, cancel := context.WithCancel(context.Background())
	c.replaceWebSocket(conn, cancel)
	s.addWebSocket(conn)

	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		s.webSocketWriter(sessionCtx, c, conn)
	}()

	readErr := s.webSocketReader(c, conn)
	cancel()
	_ = conn.Close()
	select {
	case <-writerDone:
	case <-time.After(2 * time.Second):
	}
	s.removeWebSocket(conn)
	c.clearWebSocket(conn)
	if readErr != nil && sessionCtx.Err() == nil {
		s.logger.Printf("WebSocket 会话结束 client=%s: %v", c.id, readErr)
	}
}

func (s *Server) addWebSocket(conn *websocket.Conn) {
	s.wsMu.Lock()
	s.wsConns[conn] = struct{}{}
	s.wsMu.Unlock()
}

func (s *Server) removeWebSocket(conn *websocket.Conn) {
	s.wsMu.Lock()
	delete(s.wsConns, conn)
	s.wsMu.Unlock()
}

func (s *Server) closeWebSockets() {
	s.wsMu.Lock()
	conns := make([]*websocket.Conn, 0, len(s.wsConns))
	for conn := range s.wsConns {
		conns = append(conns, conn)
	}
	s.wsMu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

func (c *serverClient) replaceWebSocket(conn *websocket.Conn, cancel context.CancelFunc) {
	c.connMu.Lock()
	oldConn := c.conn
	oldCancel := c.connCancel
	c.conn = conn
	c.connCancel = cancel
	c.connMu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if oldConn != nil {
		_ = oldConn.Close()
	}
}

func (c *serverClient) clearWebSocket(conn *websocket.Conn) {
	c.connMu.Lock()
	if c.conn == conn {
		c.conn = nil
		c.connCancel = nil
	}
	c.connMu.Unlock()
}

func (s *Server) webSocketReader(c *serverClient, conn *websocket.Conn) error {
	var expectedSeq uint64 = 1
	for {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		if messageType != websocket.BinaryMessage {
			return fmt.Errorf("WebSocket 收到非二进制消息类型 %d", messageType)
		}
		seq, plain, err := proto.OpenSeq(c.encKey, data)
		if err != nil {
			return fmt.Errorf("解密上行数据失败: %w", err)
		}
		if seq != expectedSeq {
			return fmt.Errorf("上行帧序号不连续: 收到 %d，期望 %d", seq, expectedSeq)
		}
		expectedSeq++
		packets, err := proto.DecodeFrames(plain)
		if err != nil {
			return fmt.Errorf("解码上行数据失败: %w", err)
		}
		for _, packet := range packets {
			trimmed, ok := ipv4Packet(packet)
			if !ok {
				drops := c.invalidDrops.Add(1)
				if drops == 1 || drops%100 == 0 {
					s.logger.Printf("丢弃无效上行包 client=%s count=%d", c.id, drops)
				}
				continue
			}
			src, dst, ok := packetSrcDst(trimmed)
			if !ok || !src.Equal(c.ip) {
				drops := c.invalidDrops.Add(1)
				if drops == 1 || drops%100 == 0 {
					s.logger.Printf("丢弃源地址无效上行包 client=%s count=%d", c.id, drops)
				}
				continue
			}
			if !s.cfg.Policy.AllowsDestination(dst) {
				drops := c.policyDrops.Add(1)
				if drops == 1 || drops%100 == 0 {
					s.logger.Printf("丢弃策略外上行包 client=%s src=%s dst=%s count=%d",
						c.id, src, dst, drops)
				}
				continue
			}
			if err := s.dev.WritePacket(trimmed); err != nil {
				return fmt.Errorf("写入 TUN 失败: %w", err)
			}
		}
	}
}

func (s *Server) webSocketWriter(ctx context.Context, c *serverClient, conn *websocket.Conn) {
	nextPing := time.Now().Add(wsPingInterval)
	var nextSeq uint64 = 1
	for {
		wait := time.Until(nextPing)
		if wait < 0 {
			wait = 0
		}
		batch, err := c.waitNextBatch(ctx, wait)
		if err != nil {
			return
		}
		if len(batch) > 0 {
			plain, err := proto.EncodeFrames(batch)
			if err != nil {
				s.logger.Printf("编码下行数据失败 client=%s: %v", c.id, err)
				_ = conn.Close()
				return
			}
			sealed, err := proto.SealSeq(c.encKey, nextSeq, plain)
			if err != nil {
				s.logger.Printf("加密下行数据失败 client=%s: %v", c.id, err)
				_ = conn.Close()
				return
			}
			nextSeq++
			if err := conn.SetWriteDeadline(time.Now().Add(wsWriteWait)); err != nil {
				_ = conn.Close()
				return
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, sealed); err != nil {
				if ctx.Err() == nil {
					s.logger.Printf("发送下行数据失败 client=%s: %v", c.id, err)
				}
				_ = conn.Close()
				return
			}
			continue
		}
		if !time.Now().Before(nextPing) {
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsWriteWait)); err != nil {
				if ctx.Err() == nil {
					s.logger.Printf("发送 WebSocket Ping 失败 client=%s: %v", c.id, err)
				}
				_ = conn.Close()
				return
			}
			nextPing = time.Now().Add(wsPingInterval)
		}
	}
}

func hashPairCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

type pairClaimState int

const (
	pairClaimMismatch pairClaimState = iota
	pairClaimReady
	pairClaimExpired
)

// pairClaimState inspects the stored claim without mutating or consuming it.
// A matching hash with an expired timestamp returns pairClaimExpired so LuCI
// can re-approve the existing device and the same pair code can then be
// claimed again.
func (c *serverClient) pairClaimState(pairHash string, now time.Time) pairClaimState {
	c.claimMu.Lock()
	defer c.claimMu.Unlock()
	if c.pairClaimHash == "" || subtle.ConstantTimeCompare([]byte(c.pairClaimHash), []byte(pairHash)) != 1 {
		return pairClaimMismatch
	}
	if c.pairClaimExpires == 0 || now.Unix() > c.pairClaimExpires {
		return pairClaimExpired
	}
	return pairClaimReady
}

func pairHintFor(pairHash string) string {
	if len(pairHash) > 8 {
		return pairHash[:8]
	}
	return pairHash
}

func writePairJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writePairJSON(w, http.StatusMethodNotAllowed, map[string]any{"approved": false, "error": "method_not_allowed"})
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		id = strings.TrimSpace(r.Header.Get(HeaderClient))
	}
	pairCode := strings.TrimSpace(r.Header.Get(HeaderPairCode))
	if !idRE.MatchString(id) || !pairCodeRE.MatchString(pairCode) {
		writePairJSON(w, http.StatusBadRequest, map[string]any{
			"approved": false,
			"error":    "invalid_pair_request",
			"message":  "缺少有效的设备 ID 或一次性配对码",
		})
		return
	}
	pairHash := hashPairCode(pairCode)
	pairHint := pairHintFor(pairHash)
	c := s.clients[id]
	if c != nil {
		switch c.pairClaimState(pairHash, s.now()) {
		case pairClaimReady:
			// Idempotent claim: the same pair code keeps returning the same
			// credentials until PairClaimTTL expires. Nothing is cleared or
			// written to disk, so a lost response or restart is recoverable.
			writePairJSON(w, http.StatusOK, map[string]any{
				"approved":    true,
				"client_id":   c.id,
				"token":       c.token,
				"virtual_ip":  c.ip.String(),
				"gateway_url": s.cfg.Listen,
				"pair_hint":   pairHint,
			})
		case pairClaimExpired:
			// Keep the claim on disk so LuCI can re-approve the existing
			// device and extend pair_claim_expires for this same pair code.
			writePairJSON(w, http.StatusGone, map[string]any{
				"approved":  false,
				"error":     "pair_claim_expired",
				"pair_hint": pairHint,
				"message":   "配对凭据已过期，请在路由器上重新批准后重试",
			})
		default:
			// Never reveal the expected hint/token for a mismatched claim.
			writePairJSON(w, http.StatusConflict, map[string]any{
				"approved": false,
				"error":    "already_paired",
				"message":  "该设备已配对但配对码不匹配，请在路由器上重新批准或删除设备后重试",
			})
		}
		return
	}
	// 未获批的客户端轮询此接口时写入审批请求（含配对码哈希与限流）。
	result, err := s.recordPending(id, pairHash, r.RemoteAddr)
	switch result {
	case pendingAccepted:
		writePairJSON(w, http.StatusOK, map[string]any{"approved": false, "pair_hint": pairHint})
	case pendingConflict:
		writePairJSON(w, http.StatusConflict, map[string]any{
			"approved": false,
			"error":    "pair_code_conflict",
			"message":  "该设备 ID 正被另一个配对请求占用，请稍后重试",
		})
	case pendingRateLimited:
		w.Header().Set("Retry-After", "60")
		writePairJSON(w, http.StatusTooManyRequests, map[string]any{
			"approved": false,
			"error":    "rate_limited",
			"message":  "配对请求过于频繁，请稍后重试",
		})
	default:
		s.logger.Printf("记录待审批配对请求失败 id=%s: %v", id, err)
		writePairJSON(w, http.StatusInternalServerError, map[string]any{
			"approved": false,
			"error":    "pending_write_failed",
			"message":  "网关无法保存待审批请求，请检查网关日志后重试",
		})
	}
}

// handleHealth lets a client verify, before submitting a pairing request,
// that the WebVPN path to this gateway is reachable and the gateway is alive.
// It deliberately requires no authentication and reveals no configuration.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `{"ok":true}`)
}

type pendingEntry struct {
	PendingClient
	// unsynced marks a newly accepted request that has not been confirmed in
	// pending.json yet. Entries removed from disk by LuCI (approve/remove) are
	// never resurrected by a later flush.
	unsynced bool
}

type pendingResult int

const (
	pendingAccepted pendingResult = iota
	pendingConflict
	pendingRateLimited
	pendingError
)

func (s *Server) ensurePendingLoadedLocked() error {
	if s.pendingLoaded {
		return nil
	}
	entries, ok := loadPendingClientsChecked(s.pendingFile)
	if !ok {
		return fmt.Errorf("pending.json 解析失败: %s", s.pendingFile)
	}
	cache := make(map[string]*pendingEntry, len(entries))
	for _, e := range entries {
		cache[e.ID] = &pendingEntry{PendingClient: e}
	}
	s.pendingCache = cache
	s.pendingLoaded = true
	return nil
}

func (s *Server) purgeExpiredPendingLocked(now time.Time) bool {
	removed := false
	for id, e := range s.pendingCache {
		if now.Sub(e.LastSeen) >= PendingTTL {
			delete(s.pendingCache, id)
			removed = true
		}
	}
	if removed {
		s.pendingDirty = true
	}
	return removed
}

// allowPendingNewLocked applies the unauthenticated new-ID limits. An ID that
// was already admitted within the current window keeps its slot and bypasses
// the new-ID caps, so legitimate retries are not starved by random IDs.
func (s *Server) allowPendingNewLocked(id, remoteIP string, now time.Time) bool {
	if s.pendingWin.IsZero() || now.Sub(s.pendingWin) >= pendingGlobalWindow {
		s.pendingWin = now
		s.pendingCnt = 0
		s.pendingNewIP = make(map[string]int)
	}
	if last, ok := s.pendingSeen[id]; ok {
		if now.Sub(last) < pendingGlobalWindow {
			s.pendingSeen[id] = now
			return true
		}
	}
	if s.pendingCnt >= pendingGlobalLimit {
		return false
	}
	if remoteIP != "" && s.pendingNewIP[remoteIP] >= pendingNewPerIPLimit {
		return false
	}
	if len(s.pendingSeen) > 512 {
		for k, ts := range s.pendingSeen {
			if now.Sub(ts) >= pendingGlobalWindow {
				delete(s.pendingSeen, k)
			}
		}
	}
	s.pendingSeen[id] = now
	s.pendingCnt++
	if remoteIP != "" {
		s.pendingNewIP[remoteIP]++
	}
	return true
}

func (s *Server) rollbackPendingNewLocked(id, remoteIP string) {
	delete(s.pendingSeen, id)
	if s.pendingCnt > 0 {
		s.pendingCnt--
	}
	if remoteIP != "" && s.pendingNewIP[remoteIP] > 0 {
		s.pendingNewIP[remoteIP]--
	}
}

func pendingEntriesEqual(a, b []PendingClient) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].RemoteAddr != b[i].RemoteAddr ||
			!a[i].FirstSeen.Equal(b[i].FirstSeen) || !a[i].LastSeen.Equal(b[i].LastSeen) ||
			a[i].Count != b[i].Count || a[i].PairHash != b[i].PairHash {
			return false
		}
	}
	return true
}

// flushPendingLocked merges the in-memory pending updates into pending.json
// under the shared .wvtun.lock. It must be called with pendingMu held. Entries
// deleted from disk by LuCI are dropped from the cache rather than re-added;
// new local entries are appended. The maxPendingEntries cap drops the oldest
// entries by last_seen.
func (s *Server) flushPendingLocked(now time.Time) error {
	if s.pendingFile == "" {
		return errors.New("未配置 pending_file")
	}
	err := withFileLock(s.pendingFile, func() error {
		diskEntries, ok := loadPendingClientsChecked(s.pendingFile)
		if !ok {
			return fmt.Errorf("pending.json 解析失败: %s", s.pendingFile)
		}
		out := make([]PendingClient, 0, len(diskEntries)+len(s.pendingCache))
		seen := make(map[string]bool, len(diskEntries)+len(s.pendingCache))
		for _, d := range diskEntries {
			if now.Sub(d.LastSeen) >= PendingTTL {
				continue
			}
			if ce, ok := s.pendingCache[d.ID]; ok {
				if ce.LastSeen.After(d.LastSeen) {
					d.LastSeen = ce.LastSeen
				}
				if ce.Count > d.Count {
					d.Count = ce.Count
				}
				if d.PairHash == "" && ce.PairHash != "" {
					d.PairHash = ce.PairHash
				}
				if ce.RemoteAddr != "" {
					d.RemoteAddr = ce.RemoteAddr
				}
				if d.FirstSeen.IsZero() {
					d.FirstSeen = ce.FirstSeen
				}
			}
			out = append(out, d)
			seen[d.ID] = true
		}
		// Append local entries that are new (not yet on disk). Entries that
		// were previously synced but are absent from disk were removed by
		// LuCI and are deliberately not resurrected.
		for _, ce := range s.pendingCache {
			if seen[ce.ID] || !ce.unsynced {
				continue
			}
			if now.Sub(ce.LastSeen) >= PendingTTL {
				continue
			}
			out = append(out, ce.PendingClient)
			seen[ce.ID] = true
		}
		for len(out) > maxPendingEntries {
			oldest := 0
			for i := 1; i < len(out); i++ {
				if out[i].LastSeen.Before(out[oldest].LastSeen) {
					oldest = i
				}
			}
			out = append(out[:oldest], out[oldest+1:]...)
		}
		if !pendingEntriesEqual(diskEntries, out) {
			if err := savePendingClients(s.pendingFile, out); err != nil {
				return err
			}
		}
		cache := make(map[string]*pendingEntry, len(out))
		for _, e := range out {
			cache[e.ID] = &pendingEntry{PendingClient: e}
		}
		s.pendingCache = cache
		s.pendingLoaded = true
		s.pendingDirty = false
		s.pendingLastFlush = now
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

func (s *Server) recordPending(id, pairHash, remote string) (pendingResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return pendingError, errors.New("缺少设备 ID")
	}
	remoteIP := remoteHost(remote)
	now := s.now()
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if err := s.ensurePendingLoadedLocked(); err != nil {
		return pendingError, err
	}
	s.purgeExpiredPendingLocked(now)
	if e, ok := s.pendingCache[id]; ok {
		// The first accepted pair_hash locks the ID for the pending TTL.
		if e.PairHash != "" && pairHash != "" && e.PairHash != pairHash {
			return pendingConflict, nil
		}
		hashChanged := false
		if e.PairHash == "" && pairHash != "" {
			e.PairHash = pairHash
			hashChanged = true
		}
		e.LastSeen = now
		e.Count++
		e.RemoteAddr = remote
		s.pendingDirty = true
		force := hashChanged || e.unsynced || now.Sub(s.pendingLastFlush) >= pendingWriteDebounce
		if force {
			if err := s.flushPendingLocked(now); err != nil {
				return pendingError, err
			}
			if _, still := s.pendingCache[id]; !still {
				return pendingError, errors.New("pending 条目已从磁盘删除，请重试")
			}
		}
		return pendingAccepted, nil
	}
	if !s.allowPendingNewLocked(id, remoteIP, now) {
		return pendingRateLimited, nil
	}
	s.pendingCache[id] = &pendingEntry{
		PendingClient: PendingClient{
			ID:         id,
			RemoteAddr: remote,
			FirstSeen:  now,
			LastSeen:   now,
			Count:      1,
			PairHash:   pairHash,
		},
		unsynced: true,
	}
	s.pendingDirty = true
	if err := s.flushPendingLocked(now); err != nil {
		delete(s.pendingCache, id)
		s.rollbackPendingNewLocked(id, remoteIP)
		return pendingError, err
	}
	return pendingAccepted, nil
}

// maintainPending is called periodically by the server to expire stale
// requests and flush debounced last_seen/count updates even when no new poll
// arrives at the exact debounce boundary.
func (s *Server) maintainPending() {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if err := s.ensurePendingLoadedLocked(); err != nil {
		return
	}
	now := s.now()
	removed := s.purgeExpiredPendingLocked(now)
	due := s.pendingDirty && now.Sub(s.pendingLastFlush) >= pendingWriteDebounce
	if !removed && !due {
		return
	}
	if err := s.flushPendingLocked(now); err != nil {
		s.logger.Printf("周期性落盘 pending.json 失败: %v", err)
	}
}

func (s *Server) runPendingJanitor(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.maintainPending()
		}
	}
}

func loadPendingClients(path string) []PendingClient {
	entries, _ := loadPendingClientsChecked(path)
	return entries
}

func loadPendingClientsChecked(path string) ([]PendingClient, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, true
		}
		return nil, false
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, true
	}
	var entries []PendingClient
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, false
	}
	return entries, true
}

func savePendingClients(path string, entries []PendingClient) error {
	if entries == nil {
		entries = []PendingClient{}
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic0600(path, data)
}

func writeFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wvtun-*.tmp")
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
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// remoteHost extracts the host portion of an http.Request RemoteAddr.
func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return remoteAddr
}
