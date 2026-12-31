package tunnel

import "time"

const (
	ProtocolVersion = 2
	PathWebSocket   = "/wv/ws"
	PathConfig      = "/wv/config"
	PathPairStatus  = "/wv/pair/status"
	PathHealth      = "/wv/health"
	HeaderClient    = "X-GZ-Client"
	HeaderPairCode  = "X-GZ-Pair-Code"

	// wsPingInterval and wsPongWait keep an otherwise idle WebSocket alive
	// through the WebVPN proxy while detecting a dead peer reasonably fast.
	wsPingInterval    = 25 * time.Second
	wsPongWait        = 70 * time.Second
	wsWriteWait       = 10 * time.Second
	wsMaxMessageBytes = 256 * 1024
)
