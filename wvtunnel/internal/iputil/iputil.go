// Package iputil contains small helpers for inspecting and building IPv4
// packets, used by the gateway's validation and by the raw test client.
package iputil

import (
	"encoding/binary"
	"errors"
	"net"
)

func SrcDst(pkt []byte) (src, dst net.IP, ok bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return nil, nil, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || len(pkt) < ihl {
		return nil, nil, false
	}
	src = append(net.IP(nil), pkt[12:16]...)
	dst = append(net.IP(nil), pkt[16:20]...)
	return src, dst, true
}

func checksum(data []byte) uint16 {
	var sum uint32
	for len(data) >= 2 {
		sum += uint32(binary.BigEndian.Uint16(data[:2]))
		data = data[2:]
	}
	if len(data) == 1 {
		sum += uint32(data[0]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func BuildICMPEcho(src, dst net.IP, id, seq uint16, payload []byte) ([]byte, error) {
	src4, dst4 := src.To4(), dst.To4()
	if src4 == nil || dst4 == nil {
		return nil, errors.New("仅支持 IPv4")
	}
	total := 20 + 8 + len(payload)
	if total > 65535 {
		return nil, errors.New("ICMP 包过大")
	}
	pkt := make([]byte, total)
	ip := pkt[:20]
	ip[0] = 0x45
	ip[1] = 0
	binary.BigEndian.PutUint16(ip[2:4], uint16(total))
	binary.BigEndian.PutUint16(ip[4:6], 0x4242)
	binary.BigEndian.PutUint16(ip[6:8], 0)
	ip[8] = 64
	ip[9] = 1
	copy(ip[12:16], src4)
	copy(ip[16:20], dst4)
	binary.BigEndian.PutUint16(ip[10:12], checksum(ip))

	icmp := pkt[20:]
	icmp[0] = 8
	icmp[1] = 0
	binary.BigEndian.PutUint16(icmp[4:6], id)
	binary.BigEndian.PutUint16(icmp[6:8], seq)
	copy(icmp[8:], payload)
	binary.BigEndian.PutUint16(icmp[2:4], checksum(icmp))
	return pkt, nil
}

func ParseICMPEchoReply(pkt []byte) (id, seq uint16, ok bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return 0, 0, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || len(pkt) < ihl+8 || pkt[9] != 1 {
		return 0, 0, false
	}
	icmp := pkt[ihl:]
	if icmp[0] != 0 || icmp[1] != 0 {
		return 0, 0, false
	}
	return binary.BigEndian.Uint16(icmp[4:6]), binary.BigEndian.Uint16(icmp[6:8]), true
}
