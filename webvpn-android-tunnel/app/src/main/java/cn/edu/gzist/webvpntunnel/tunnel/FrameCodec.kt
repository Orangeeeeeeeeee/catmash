package cn.edu.gzist.webvpntunnel.tunnel

/**
 * Tunnel data-plane encoding, protocol version 2.
 *
 * Every WebSocket binary message carries an 8-byte big-endian uint64 sequence
 * number (starting at 1 in each direction and connection) in front of the
 * frame batch, and the whole plaintext is sealed with AES-GCM. Receivers must
 * see strictly consecutive sequence numbers; a mismatch fails the session so
 * it reconnects.
 */
internal const val TUNNEL_PROTOCOL_VERSION = 2
internal const val FRAME_SEQ_BYTES = 8
internal const val MAX_BATCH_PACKETS = 256
internal const val MAX_BATCH_PLAIN_BYTES = 128 * 1024
internal const val MAX_PACKET_BYTES = 65535

internal fun encodeSeqFrames(seq: Long, packets: List<ByteArray>): ByteArray {
    if (packets.isEmpty()) throw IllegalArgumentException("空批次不发送")
    val frames = encodeFrames(packets)
    val out = ByteArray(FRAME_SEQ_BYTES + frames.size)
    for (i in 0 until FRAME_SEQ_BYTES) {
        out[i] = ((seq ushr (56 - i * 8)) and 0xFF).toByte()
    }
    System.arraycopy(frames, 0, out, FRAME_SEQ_BYTES, frames.size)
    return out
}

internal fun decodeSeqFrames(data: ByteArray, expectedSeq: Long): List<ByteArray> {
    if (data.size < FRAME_SEQ_BYTES) throw IllegalArgumentException("缺少帧序号")
    var seq = 0L
    for (i in 0 until FRAME_SEQ_BYTES) {
        seq = (seq shl 8) or (data[i].toLong() and 0xFF)
    }
    if (seq != expectedSeq) {
        throw IllegalArgumentException("帧序号不匹配：期望 $expectedSeq，收到 $seq")
    }
    if (data.size == FRAME_SEQ_BYTES) throw IllegalArgumentException("空批次")
    return decodeFrames(data, FRAME_SEQ_BYTES)
}

internal fun encodeFrames(packets: List<ByteArray>): ByteArray {
    var total = 0
    for (p in packets) {
        if (p.isEmpty() || p.size > MAX_PACKET_BYTES) throw IllegalArgumentException("数据包长度无效")
        total += 2 + p.size
    }
    if (packets.size > MAX_BATCH_PACKETS || total > MAX_BATCH_PLAIN_BYTES) {
        throw IllegalArgumentException("批次过大")
    }
    val out = java.io.ByteArrayOutputStream(total)
    for (p in packets) {
        out.write((p.size ushr 8) and 0xFF)
        out.write(p.size and 0xFF)
        out.write(p)
    }
    return out.toByteArray()
}

internal fun decodeFrames(data: ByteArray, startOffset: Int = 0): List<ByteArray> {
    val out = ArrayList<ByteArray>()
    var offset = startOffset
    while (offset < data.size) {
        if (data.size - offset < 2) throw IllegalArgumentException("帧不完整")
        val n = ((data[offset].toInt() and 0xFF) shl 8) or (data[offset + 1].toInt() and 0xFF)
        offset += 2
        if (n == 0 || n > MAX_PACKET_BYTES || data.size - offset < n) throw IllegalArgumentException("帧长度无效")
        out.add(data.copyOfRange(offset, offset + n))
        offset += n
        if (out.size > MAX_BATCH_PACKETS) throw IllegalArgumentException("帧过多")
    }
    return out
}

internal fun trimIpv4Packet(buf: ByteArray, length: Int): ByteArray? {
    if (length < 20 || (buf[0].toInt() ushr 4) != 4) return null
    val ihl = (buf[0].toInt() and 0x0F) * 4
    if (ihl < 20 || ihl > length) return null
    val total = ((buf[2].toInt() and 0xFF) shl 8) or (buf[3].toInt() and 0xFF)
    if (total < ihl || total > length) return null
    return buf.copyOf(total)
}

internal enum class DownlinkDropReason {
    INVALID_PACKET,
    SOURCE_SELF,
    BROADCAST_DESTINATION,
    MULTICAST_DESTINATION,
    OTHER_DESTINATION,
}

private fun ipv4At(packet: ByteArray, offset: Int): String =
    "${packet[offset].toInt() and 0xFF}.${packet[offset + 1].toInt() and 0xFF}." +
        "${packet[offset + 2].toInt() and 0xFF}.${packet[offset + 3].toInt() and 0xFF}"

/**
 * Returns null when the downlink IPv4 packet is acceptable, otherwise why it
 * must be dropped. Rejects packets sourced from our own virtual IP (gateway
 * reflection), broadcast/multicast destinations and destinations other than
 * our virtual IP. Invalid packets are skipped without closing the session.
 */
internal fun downlinkDropReason(packet: ByteArray, virtualIp: String): DownlinkDropReason? {
    val vip = TunnelPolicy.canonicalIpv4(virtualIp.substringBefore('/'))
        ?: return DownlinkDropReason.INVALID_PACKET
    if (packet.size < 20 || (packet[0].toInt() and 0xF0) != 0x40) {
        return DownlinkDropReason.INVALID_PACKET
    }
    val ihl = (packet[0].toInt() and 0x0F) * 4
    if (ihl < 20 || packet.size < ihl) return DownlinkDropReason.INVALID_PACKET
    val src = ipv4At(packet, 12)
    val dst = ipv4At(packet, 16)
    if (src == vip) return DownlinkDropReason.SOURCE_SELF
    if (dst == "255.255.255.255") return DownlinkDropReason.BROADCAST_DESTINATION
    if (dst.substringBefore('.').toIntOrNull() in 224..239) {
        return DownlinkDropReason.MULTICAST_DESTINATION
    }
    if (dst != vip) return DownlinkDropReason.OTHER_DESTINATION
    return null
}

/** Extracts destination IPv4 text for diagnostics and tests. */
internal fun ipv4Destination(packet: ByteArray): String? {
    if (packet.size < 20) return null
    return ipv4At(packet, 16)
}
