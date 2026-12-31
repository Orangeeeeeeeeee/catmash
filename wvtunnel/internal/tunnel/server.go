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
	maxReplayEntries      = 8192
	maxPendingEntries     = 100
	pendingPerIDCooldown  = time.Second
	pendingGlobalLimit    = 60
	pendingNewPerIPLimit  = 10
	pendingGlobalWindow   = time.Minute
	pendingHashKeepWindow = 10 * time.Second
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

	// One-time pairing claim ticket written by LuCI on approve and cleared on
	// first successful /wv/pair/status claim.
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
	cfg         ServerConfig
	configPath  string
	dev         tundev.Device
	logger      *log.Logger
	now         func() time.Time
	clients     map[string]*serverClient
	byIP        map[string]*serverClient
	replayMu    sync.Mutex
	replay      map[string]time.Time
	pendingMu    sync.Mutex
	pendingFile  string
	pendingSeen  map[string]time.Time
	pendingNewIP map[string]int
	pendingWin   time.Time
	pendingCnt   int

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
		cfg:         cfg,
		dev:         dev,
		logger:      logger,
		now:         time.Now,
		clients:     make(map[string]*serverClient),
		byIP:        make(map[string]*serverClient),
		replay:      make(map[string]time.Time),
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

// SetConfigPath lets the server clear consumed one-time pair claims on disk.
func (s *Server) SetConfigPath(path string) {
	s.configPath = path
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(PathWebSocket, s.handleWebSocket)
	mux.HandleFunc(PathConfig, s.handleConfig)
	mux.HandleFunc(PathPairStatus, s.handlePairStatus)
	mux.HandleFunc(PathHealth, s.handleHealth)
	return mux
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

func (s *Server) isReplay(clientID, nonce string) bool {
	key := clientID + "\x00" + nonce
	now := s.now()
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	if exp, ok := s.replay[key]; ok && exp.After(now) {
		return true
	}
	if len(s.replay) > 2048 {
		for k, exp := range s.replay {
			if !exp.After(now) {
				delete(s.replay, k)
			}
		}
	}
	if len(s.replay) >= maxReplayEntries {
		// Fail closed once the replay table hits its hard cap so a flood of
		// nonces cannot exhaust router memory inside the skew window.
		return true
	}
	s.replay[key] = now.Add(2 * proto.MaxAuthSkew)
	return false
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
	if s.isReplay(c.id, nonce) {
		http.Error(w, "replayed request", http.StatusUnauthorized)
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
	for {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		if messageType != websocket.BinaryMessage {
			return fmt.Errorf("WebSocket 收到非二进制消息类型 %d", messageType)
		}
		plain, err := proto.Open(c.encKey, data)
		if err != nil {
			return fmt.Errorf("解密上行数据失败: %w", err)
		}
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
			sealed, err := proto.Seal(c.encKey, plain)
			if err != nil {
				s.logger.Printf("加密下行数据失败 client=%s: %v", c.id, err)
				_ = conn.Close()
				return
			}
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

func (c *serverClient) consumePairClaim(pairHash string, now time.Time) bool {
	c.claimMu.Lock()
	defer c.claimMu.Unlock()
	if c.pairClaimHash == "" || c.pairClaimExpires == 0 {
		return false
	}
	if now.Unix() > c.pairClaimExpires {
		c.pairClaimHash = ""
		c.pairClaimExpires = 0
		return false
	}
	if subtle.ConstantTimeCompare([]byte(c.pairClaimHash), []byte(pairHash)) != 1 {
		return false
	}
	c.pairClaimHash = ""
	c.pairClaimExpires = 0
	return true
}

func (s *Server) clearPairClaimOnDisk(clientID string) {
	if s.configPath == "" {
		return
	}
	withFileLock(s.configPath, func() {
		raw, err := os.ReadFile(s.configPath)
		if err != nil {
			return
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return
		}
		rawClients, ok := doc["clients"].([]any)
		if !ok {
			return
		}
		changed := false
		for _, item := range rawClients {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if id, _ := m["id"].(string); id == clientID {
				if _, hasHash := m["pair_claim_hash"]; hasHash {
					delete(m, "pair_claim_hash")
					changed = true
				}
				if _, hasExp := m["pair_claim_expires"]; hasExp {
					delete(m, "pair_claim_expires")
					changed = true
				}
			}
		}
		if !changed {
			return
		}
		out, err := json.Marshal(doc)
		if err != nil {
			s.logger.Printf("序列化清理 pair_claim 后的网关配置失败 client=%s: %v", clientID, err)
			return
		}
		if err := writeFileAtomic0600(s.configPath, out); err != nil {
			s.logger.Printf("清理 pair_claim_hash 写盘失败 client=%s: %v", clientID, err)
		}
	})
}

func (s *Server) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(map[string]any{"approved": false, "error": "method_not_allowed"})
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		id = strings.TrimSpace(r.Header.Get(HeaderClient))
	}
	pairCode := strings.TrimSpace(r.Header.Get(HeaderPairCode))
	if !idRE.MatchString(id) || !pairCodeRE.MatchString(pairCode) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"approved": false,
			"error":    "invalid_pair_request",
			"message":  "缺少有效的设备 ID 或一次性配对码",
		})
		return
	}
	pairHash := hashPairCode(pairCode)
	c := s.clients[id]
	if c == nil {
		// 未获批的客户端轮询此接口时写入审批请求（含配对码哈希与限流）。
		s.recordPending(id, pairHash, r.RemoteAddr)
		_ = json.NewEncoder(w).Encode(map[string]any{"approved": false})
		return
	}
	if !c.consumePairClaim(pairHash, s.now()) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"approved": false,
			"error":    "already_paired",
			"message":  "该设备已完成配对；如需重新领取令牌，请在路由器上删除该设备后重新配对",
		})
		return
	}
	s.clearPairClaimOnDisk(c.id)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"approved":    true,
		"client_id":   c.id,
		"token":       c.token,
		"virtual_ip":  c.ip.String(),
		"gateway_url": s.cfg.Listen,
	})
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
	_, _ = fmt.Fprintf(w, `{"ok":true,"service":"wvtun-gateway","version":%d}`, ProtocolVersion)
}

func (s *Server) allowPendingWrite(id, remoteIP string, now time.Time) bool {
	if s.pendingWin.IsZero() || now.Sub(s.pendingWin) >= pendingGlobalWindow {
		s.pendingWin = now
		s.pendingCnt = 0
		s.pendingNewIP = make(map[string]int)
	}
	if last, ok := s.pendingSeen[id]; ok {
		if now.Sub(last) < pendingPerIDCooldown {
			return false
		}
		// Existing pending IDs bypass the new-ID global/per-IP flood cap so
		// random IDs cannot starve an already-pending legitimate client.
		s.pendingSeen[id] = now
		return true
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

func remoteHost(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err == nil {
		return host
	}
	return strings.TrimSpace(remote)
}

func (s *Server) recordPending(id, pairHash, remote string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	now := s.now()
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if !s.allowPendingWrite(id, remoteHost(remote), now) {
		return
	}
	withFileLock(s.pendingFile, func() {
		entries, ok := loadPendingClientsChecked(s.pendingFile)
		if !ok {
			s.logger.Printf("pending.json 解析失败，已跳过写入以保留原文件: %s", s.pendingFile)
			return
		}
		found := false
		for i := range entries {
			if entries[i].ID == id {
				// Prevent a competing caller from hijacking a fresh pending pair_hash.
				if pairHash != "" && (entries[i].PairHash == "" || now.Sub(entries[i].LastSeen) > pendingHashKeepWindow) {
					entries[i].PairHash = pairHash
				}
				entries[i].LastSeen = now
				entries[i].Count++
				entries[i].RemoteAddr = remote
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, PendingClient{
				ID:         id,
				RemoteAddr: remote,
				FirstSeen:  now,
				LastSeen:   now,
				Count:      1,
				PairHash:   pairHash,
			})
			if len(entries) > maxPendingEntries {
				entries = entries[len(entries)-maxPendingEntries:]
			}
		}
		if err := savePendingClients(s.pendingFile, entries); err != nil {
			s.logger.Printf("写入 pending.json 失败: %v", err)
		}
	})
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
