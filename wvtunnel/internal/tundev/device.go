// Package tundev wraps a layer-3 TUN device for both OpenWrt/Linux and
// Windows. Windows uses Wintun through golang.zx2c4.com/wireguard/tun; the
// wintun.dll file must sit next to the Windows executable.
package tundev

import (
	"fmt"
	"io"

	wgtun "golang.zx2c4.com/wireguard/tun"
)

type Device interface {
	ReadPacket(buf []byte) (int, error)
	WritePacket(pkt []byte) error
	Name() string
	Close() error
}

// wireguard's Linux TUN implementation enables IFF_VNET_HDR and expects every
// outbound buffer to reserve a virtio_net_hdr (10 bytes) in front of the IP
// packet. The offset argument points at the IP header in both the Linux and
// Windows backends. Keep a small zeroed headroom so the same call works on both;
// on Linux handleGRO clears the header when no offload flags are set.
const tunWriteHeadroom = 10

type wireguardDevice struct {
	dev  wgtun.Device
	name string
}

func Open(name string, mtu int) (Device, error) {
	dev, err := wgtun.CreateTUN(name, mtu)
	if err != nil {
		return nil, fmt.Errorf("创建 TUN 设备 %s 失败: %w", name, err)
	}
	actual := name
	if n, err := dev.Name(); err == nil && n != "" {
		actual = n
	}
	return &wireguardDevice{dev: dev, name: actual}, nil
}

func (d *wireguardDevice) ReadPacket(buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, io.ErrShortBuffer
	}
	sizes := []int{0}
	for {
		n, err := d.dev.Read([][]byte{buf}, sizes, 0)
		if err != nil {
			return 0, err
		}
		if n == 0 || sizes[0] <= 0 {
			continue
		}
		if sizes[0] > len(buf) {
			return 0, io.ErrShortBuffer
		}
		return sizes[0], nil
	}
}

func (d *wireguardDevice) WritePacket(pkt []byte) error {
	if len(pkt) == 0 {
		return nil
	}
	buf := make([]byte, tunWriteHeadroom+len(pkt))
	copy(buf[tunWriteHeadroom:], pkt)
	n, err := d.dev.Write([][]byte{buf}, tunWriteHeadroom)
	if err != nil {
		return err
	}
	// The wireguard Device contract says the return value is a packet count,
	// but its Linux backend returns the number of bytes written (including the
	// virtio header), while Windows returns len(bufs). For a single packet both
	// are positive on success.
	if n <= 0 {
		return fmt.Errorf("写入 TUN 未成功: %d", n)
	}
	return nil
}

func (d *wireguardDevice) Name() string {
	return d.name
}

func (d *wireguardDevice) Close() error {
	return d.dev.Close()
}
