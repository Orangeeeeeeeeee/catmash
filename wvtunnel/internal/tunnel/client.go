package tunnel

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"gzvpn/internal/proto"
	"gzvpn/internal/tundev"
)

const (
	// Small batches keep interactive latency low; a WebSocket message carries
	// the whole batch at once, so no request count is incurred per packet.
	uplinkFlushInterval = 10 * time.Millisecond
	reconnectInitial    = 500 * time.Millisecond
	reconnectMax        = 5 * time.Second
	sessionStableAfter  = 30 * time.Second
)

type Client struct {
	dev       tundev.Device
	ep        Gateway
	virtualIP net.IP
	subnet    *net.IPNet
	encKey    []byte
	logger    *log.Logger

	invalidDrops  atomic.Uint64
	rejectedDrops atomic.Uint64
}

// NewClient creates the tunnel data-plane client. An optional virtual subnet
// may be supplied (the CIDR of virtualIP); it enables directed-broadcast
// rejection on downlink packets. The gateway's gateway-distributed policy is
// the only source of routes/DNS/MTU; this argument is only the local subnet.
func NewClient(dev tundev.Device, ep Gateway, virtualIP net.IP, encKey []byte, logger *log.Logger, subnet ...*net.IPNet) (*Client, error) {
	if dev == nil {
		return nil, errors.New("缺少 TUN 设备")
	}
	if ep == nil {
		return nil, errors.New("缺少网关端点")
	}
	ip := virtualIP.To4()
	if ip == nil {
		return nil, errors.New("无效的虚拟 IPv4 地址")
	}
	if len(encKey) != 32 {
		return nil, errors.New("无效的隧道加密密钥")
	}
	if logger == nil {
		logger = log.Default()
	}
	var clientNet *net.IPNet
	if len(subnet) > 0 && subnet[0] != nil {
		netIP := subnet[0].IP.To4()
		if netIP == nil || len(subnet[0].Mask) != net.IPv4len {
			return nil, errors.New("无效的虚拟子网")
		}
		mask := append(net.IPMask(nil), subnet[0].Mask...)
		clientNet = &net.IPNet{IP: append(net.IP(nil), netIP...), Mask: mask}
	}
	return &Client{
		dev:       dev,
		ep:        ep,
		virtualIP: append(net.IP(nil), ip...),
		subnet:    clientNet,
		encKey:    append([]byte(nil), encKey...),
		logger:    logger,
	}, nil
}

// Run keeps one WebSocket session alive, reconnecting with bounded backoff.
// It does not close the TUN device; the caller owns it.
func (c *Client) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	frames := make(chan []byte, 512)
	tunErr := make(chan error, 1)
	go func() {
		if err := c.readTUN(ctx, frames); err != nil {
			select {
			case tunErr <- err:
			default:
			}
			cancel()
		}
	}()

	sessionErr := c.sessionLoop(ctx, frames)

	select {
	case err := <-tunErr:
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, net.ErrClosed) && !errors.Is(err, os.ErrClosed) {
			return err
		}
	default:
	}
	if sessionErr != nil && ctx.Err() == nil {
		return sessionErr
	}
	return nil
}

func (c *Client) sessionLoop(ctx context.Context, frames <-chan []byte) error {
	backoff := reconnectInitial
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		started := time.Now()
		err := c.session(ctx, frames)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if errors.Is(err, ErrUnauthorized) {
				return err
			}
			if errors.Is(err, ErrRateLimited) {
				// 429 is transient for this client (replay quota or a rate
				// limiter in front of the gateway): keep retrying with the
				// normal reconnect backoff, never permanently stop.
				c.logger.Printf("网关限流（HTTP 429），将退避重连: %v", err)
			} else {
				c.logger.Printf("WebSocket 连接中断，准备重连: %v", err)
			}
		}
		if time.Since(started) >= sessionStableAfter {
			backoff = reconnectInitial
		}
		if !sleepContext(ctx, backoff) {
			return ctx.Err()
		}
		backoff *= 2
		if backoff > reconnectMax {
			backoff = reconnectMax
		}
	}
}

func (c *Client) session(ctx context.Context, frames <-chan []byte) error {
	dialCtx, cancelDial := context.WithTimeout(ctx, 20*time.Second)
	conn, err := c.ep.Dial(dialCtx)
	cancelDial()
	if err != nil {
		return err
	}

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopClose := context.AfterFunc(sessionCtx, func() { _ = conn.Close() })
	defer stopClose()

	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	conn.SetPingHandler(func(appData string) error {
		if err := conn.SetReadDeadline(time.Now().Add(wsPongWait)); err != nil {
			return err
		}
		return conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(wsWriteWait))
	})

	writeErr := make(chan error, 1)
	go func() {
		writeErr <- c.writeLoop(sessionCtx, conn, frames)
	}()

	readErr := c.readLoop(conn)
	cancel()
	_ = conn.Close()

	var errWrite error
	select {
	case errWrite = <-writeErr:
	case <-time.After(2 * time.Second):
	}
	if readErr != nil {
		return readErr
	}
	if errWrite != nil {
		return errWrite
	}
	return errors.New("WebSocket 会话结束")
}

func (c *Client) writeLoop(ctx context.Context, conn Connection, frames <-chan []byte) error {
	ping := time.NewTicker(wsPingInterval)
	defer ping.Stop()

	var batch [][]byte
	batchBytes := 0
	var flushTimer *time.Timer
	var flushCh <-chan time.Time

	stopFlushTimer := func() {
		if flushTimer != nil {
			if !flushTimer.Stop() {
				select {
				case <-flushTimer.C:
				default:
				}
			}
		}
		flushCh = nil
	}
	defer stopFlushTimer()

	startFlushTimer := func() {
		if flushTimer == nil {
			flushTimer = time.NewTimer(uplinkFlushInterval)
		} else {
			stopFlushTimer()
			flushTimer.Reset(uplinkFlushInterval)
		}
		flushCh = flushTimer.C
	}

	var nextSeq uint64 = 1
	flush := func() error {
		stopFlushTimer()
		if len(batch) == 0 {
			return nil
		}
		plain, err := proto.EncodeFrames(batch)
		if err != nil {
			return err
		}
		sealed, err := proto.SealSeq(c.encKey, nextSeq, plain)
		if err != nil {
			return err
		}
		nextSeq++
		for i := range batch {
			batch[i] = nil
		}
		batch = batch[:0]
		batchBytes = 0
		if err := conn.SetWriteDeadline(time.Now().Add(wsWriteWait)); err != nil {
			return err
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, sealed); err != nil {
			_ = conn.Close()
			return err
		}
		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case pkt := <-frames:
			if len(pkt) == 0 || len(pkt) > proto.MaxPacketBytes {
				continue
			}
			size := 2 + len(pkt)
			if len(batch) >= proto.MaxBatchPackets || batchBytes+size > proto.MaxBatchPlainBytes {
				if err := flush(); err != nil {
					return err
				}
			}
			batch = append(batch, pkt)
			batchBytes += size
			if flushCh == nil {
				startFlushTimer()
			}
		case <-flushCh:
			if err := flush(); err != nil {
				return err
			}
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(wsWriteWait)); err != nil {
				_ = conn.Close()
				return err
			}
		}
	}
}

func (c *Client) readLoop(conn Connection) error {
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
			return fmt.Errorf("解密下行数据失败: %w", err)
		}
		if seq != expectedSeq {
			return fmt.Errorf("下行帧序号不连续: 收到 %d，期望 %d", seq, expectedSeq)
		}
		expectedSeq++
		packets, err := proto.DecodeFrames(plain)
		if err != nil {
			return fmt.Errorf("解码下行数据失败: %w", err)
		}
		for _, packet := range packets {
			trimmed, ok := ipv4Packet(packet)
			if !ok {
				// One malformed packet must not tear down the whole session;
				// skip it, count it and throttle the log (same behavior as the
				// Android client).
				drops := c.invalidDrops.Add(1)
				if drops == 1 || drops%100 == 0 {
					c.logger.Printf("丢弃无效下行 IPv4 包 count=%d", drops)
				}
				continue
			}
			src, dst, ok := packetSrcDst(trimmed)
			if !ok {
				drops := c.invalidDrops.Add(1)
				if drops == 1 || drops%100 == 0 {
					c.logger.Printf("丢弃无法解析地址的下行包 count=%d", drops)
				}
				continue
			}
			// Defense in depth: never accept a downlink packet claiming to
			// originate from our own virtual IP, and never inject broadcast or
			// multicast destinations into the client TUN.
			if src.Equal(c.virtualIP) || c.isBroadcastOrMulticast(dst) {
				drops := c.rejectedDrops.Add(1)
				if drops == 1 || drops%100 == 0 {
					c.logger.Printf("拒绝可疑下行包 src=%s dst=%s count=%d", src, dst, drops)
				}
				continue
			}
			if !dst.Equal(c.virtualIP) {
				continue
			}
			if err := c.dev.WritePacket(trimmed); err != nil {
				return fmt.Errorf("写入 TUN 失败: %w", err)
			}
		}
	}
}

func (c *Client) isBroadcastOrMulticast(dst net.IP) bool {
	ip4 := dst.To4()
	if ip4 == nil {
		return false
	}
	if ip4.IsMulticast() || ip4.Equal(net.IPv4bcast) || ip4.IsUnspecified() {
		return true
	}
	if c.subnet != nil {
		network := c.subnet.IP.To4()
		if network != nil && len(c.subnet.Mask) == net.IPv4len {
			broadcast := make(net.IP, net.IPv4len)
			for i := 0; i < net.IPv4len; i++ {
				broadcast[i] = network[i] | ^c.subnet.Mask[i]
			}
			if ip4.Equal(broadcast) {
				return true
			}
		}
	}
	return false
}

// readTUN reads packets from the TUN device and forwards them to the
// WebSocket writer.
//
// Difference from the Android client: Android's TunnelEngine uses a bounded
// channel and drops packets when the uplink queue is full, while this Go
// client blocks the single TUN reader until the frames channel has room (see
// the select below), applying backpressure to the kernel instead of dropping.
// Both behaviors are intentional; keep this comment in sync with any future
// queueing change.
func (c *Client) readTUN(ctx context.Context, frames chan<- []byte) error {
	buf := make([]byte, proto.MaxPacketBytes)
	for {
		n, err := c.dev.ReadPacket(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, os.ErrClosed) || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("读取 TUN 失败: %w", err)
		}
		if n <= 0 || n > len(buf) {
			continue
		}
		pkt := append([]byte(nil), buf[:n]...)
		select {
		case frames <- pkt:
		case <-ctx.Done():
			return nil
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
