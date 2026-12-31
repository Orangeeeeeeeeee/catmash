package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"gzvpn/internal/proto"
)

// ErrUnauthorized is returned when the gateway explicitly rejects a client's
// credentials (HTTP 401), signaling callers to stop reconnecting.
var ErrUnauthorized = errors.New("设备认证失败（可能已被路由器删除或令牌已失效），请重新配对")

// ErrRateLimited is returned for HTTP 429 from the gateway (for example the
// per-client replay quota). It is retryable: callers must keep retrying with
// backoff instead of treating it like ErrUnauthorized and permanently stopping.
var ErrRateLimited = errors.New("网关限流（HTTP 429），请稍后重试")

// Connection is the subset of websocket.Conn used by the tunnel client.
type Connection interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(int, []byte) error
	WriteControl(int, []byte, time.Time) error
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
	SetPingHandler(func(string) error)
	SetPongHandler(func(string) error)
	Close() error
}

// Gateway is the client's view of the gateway data plane.
type Gateway interface {
	EncKey() []byte
	Dial(ctx context.Context) (Connection, error)
}

// GatewayEndpoint connects to the gateway's /wv/ws endpoint. When the traffic
// goes through WebVPN, wsURL already points at the WebVPN ws-<port> path and
// jar supplies the WebVPN session cookies; both the handshake and the
// subsequent messages then travel inside that single WebSocket.
type GatewayEndpoint struct {
	wsURL    string
	clientID string
	token    string
	jar      http.CookieJar
	encKey   []byte
	macKey   []byte
}

func NewGatewayEndpoint(wsURL, clientID, token string, jar http.CookieJar) (*GatewayEndpoint, error) {
	u, err := url.Parse(wsURL)
	if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") {
		return nil, fmt.Errorf("无效的网关 WebSocket 地址 %q", wsURL)
	}
	if !strings.HasSuffix(u.Path, PathWebSocket) {
		return nil, fmt.Errorf("网关 WebSocket 地址必须以 %s 结尾", PathWebSocket)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("网关 WebSocket 地址不能带查询参数")
	}
	if !idRE.MatchString(clientID) {
		return nil, fmt.Errorf("无效的客户端 ID %q", clientID)
	}
	if len(token) < 16 {
		return nil, errors.New("客户端令牌过短")
	}
	return &GatewayEndpoint{
		wsURL:    wsURL,
		clientID: clientID,
		token:    token,
		jar:      jar,
		encKey:   proto.EncKey(token),
		macKey:   proto.MacKey(token),
	}, nil
}

// EncKey returns the key both ends use for WebSocket message payloads.
func (e *GatewayEndpoint) EncKey() []byte {
	return append([]byte(nil), e.encKey...)
}

// Dial opens a new WebSocket connection to the gateway. Every new connection
// gets a fresh request signature so WebVPN sees a normal authenticated HTTP
// upgrade request.
func (e *GatewayEndpoint) Dial(ctx context.Context) (Connection, error) {
	headers, err := proto.NewSignedHeaders(e.macKey, http.MethodGet, PathWebSocket, nil, time.Now())
	if err != nil {
		return nil, fmt.Errorf("生成 WebSocket 鉴权头失败: %w", err)
	}
	headers.Set(HeaderClient, e.clientID)

	dialer := websocket.Dialer{
		Proxy:             nil,
		HandshakeTimeout:  15 * time.Second,
		ReadBufferSize:    16 * 1024,
		WriteBufferSize:   16 * 1024,
		Jar:               e.jar,
		EnableCompression: false,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			NextProtos: []string{"http/1.1"},
		},
	}

	conn, resp, err := dialer.DialContext(ctx, e.wsURL, headers)
	if err != nil {
		if resp != nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			text := strings.TrimSpace(string(body))
			if text == "" {
				text = http.StatusText(resp.StatusCode)
			}
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, fmt.Errorf("%w（HTTP 401）: %s", ErrUnauthorized, text)
			}
			if resp.StatusCode == http.StatusTooManyRequests {
				return nil, fmt.Errorf("%w（WebSocket 握手 HTTP 429，Retry-After: %s）", ErrRateLimited, retryAfterText(resp))
			}
			return nil, fmt.Errorf("连接网关 WebSocket 失败（HTTP %d）: %s", resp.StatusCode, text)
		}
		return nil, fmt.Errorf("连接网关 WebSocket 失败: %w", err)
	}
	conn.SetReadLimit(wsMaxMessageBytes)
	return conn, nil
}

func retryAfterText(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	if v := strings.TrimSpace(resp.Header.Get("Retry-After")); v != "" {
		return v
	}
	return "未提供"
}
