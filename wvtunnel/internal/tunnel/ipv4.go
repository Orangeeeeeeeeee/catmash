package tunnel

import (
	"encoding/binary"
	"net"
)

// ipv4Packet validates an IPv4 packet and trims any trailing bytes so that the
// tunnel always carries exactly the IP Total Length.
func ipv4Packet(pkt []byte) ([]byte, bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return nil, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || ihl > len(pkt) {
		return nil, false
	}
	total := int(binary.BigEndian.Uint16(pkt[2:4]))
	if total < ihl || total > len(pkt) {
		return nil, false
	}
	return pkt[:total], true
}

func packetSrcDst(pkt []byte) (src, dst net.IP, ok bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return nil, nil, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || ihl > len(pkt) {
		return nil, nil, false
	}
	total := int(binary.BigEndian.Uint16(pkt[2:4]))
	if total < ihl || total > len(pkt) {
		return nil, nil, false
	}
	src = net.IP(append([]byte(nil), pkt[12:16]...))
	dst = net.IP(append([]byte(nil), pkt[16:20]...))
	return src, dst, true
}
