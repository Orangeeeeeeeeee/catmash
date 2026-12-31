package cn.edu.gzist.webvpntunnel.tunnel

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class FrameCodecTest {
    private fun ipv4Packet(
        src: String,
        dst: String,
        payload: ByteArray = ByteArray(0),
    ): ByteArray {
        val total = 20 + payload.size
        val bytes = ByteArray(total)
        bytes[0] = 0x45
        bytes[2] = ((total ushr 8) and 0xFF).toByte()
        bytes[3] = (total and 0xFF).toByte()
        bytes[8] = 64
        bytes[9] = 17
        src.split('.').forEachIndexed { i, part -> bytes[12 + i] = part.toInt().toByte() }
        dst.split('.').forEachIndexed { i, part -> bytes[16 + i] = part.toInt().toByte() }
        payload.copyInto(bytes, 20)
        return bytes
    }

    private fun assertEncodeFails(messagePart: String, block: () -> Unit) {
        val error = assertThrows(IllegalArgumentException::class.java, block)
        assertTrue("msg=${error.message}", error.message!!.contains(messagePart))
    }

    @Test
    fun sequenceNumberIsBigEndianPrefixAndRoundTrips() {
        val a = ipv4Packet("10.1.0.2", "10.200.0.5", byteArrayOf(1, 2, 3))
        val b = ipv4Packet("10.1.0.3", "10.200.0.5")

        val encoded = encodeSeqFrames(0x0102030405060708L, listOf(a, b))

        assertArrayEquals(
            byteArrayOf(1, 2, 3, 4, 5, 6, 7, 8),
            encoded.copyOfRange(0, FRAME_SEQ_BYTES),
        )
        val decoded = decodeSeqFrames(encoded, 0x0102030405060708L)
        assertEquals(2, decoded.size)
        assertArrayEquals(a, decoded[0])
        assertArrayEquals(b, decoded[1])
    }

    @Test
    fun firstSequenceNumberIsOne() {
        val encoded = encodeSeqFrames(1L, listOf(ipv4Packet("10.1.0.2", "10.200.0.5")))
        assertEquals(0, encoded[0].toInt())
        assertEquals(0, encoded[6].toInt())
        assertEquals(1, encoded[7].toInt())
    }

    @Test
    fun emptyBatchIsNeverSent() {
        assertEncodeFails("空批次") { encodeSeqFrames(1L, emptyList()) }
    }

    @Test
    fun mismatchedSequenceFailsSession() {
        val encoded = encodeSeqFrames(7L, listOf(ipv4Packet("10.1.0.2", "10.200.0.5")))
        val error = assertThrows(IllegalArgumentException::class.java) {
            decodeSeqFrames(encoded, 8L)
        }
        assertTrue(error.message!!.contains("帧序号不匹配"))
        assertTrue(error.message!!.contains("期望 8"))
        assertTrue(error.message!!.contains("收到 7"))
    }

    @Test
    fun truncatedOrEmptySequenceFramesAreRejected() {
        assertEncodeFails("缺少帧序号") { decodeSeqFrames(ByteArray(3), 1L) }
        val seqOnly = ByteArray(8)
        seqOnly[7] = 1
        assertEncodeFails("空批次") { decodeSeqFrames(seqOnly, 1L) }
    }

    @Test
    fun malformedFrameBatchIsRejected() {
        assertEncodeFails("帧不完整") { decodeFrames(byteArrayOf(0, 1), 1) }
        assertEncodeFails("帧长度无效") { decodeFrames(byteArrayOf(0, 5, 1, 2), 0) }
    }

    @Test
    fun oversizedPacketAndBatchAreRejected() {
        assertEncodeFails("数据包长度无效") {
            encodeFrames(listOf(ByteArray(MAX_PACKET_BYTES + 1)))
        }
        assertEncodeFails("数据包长度无效") { encodeFrames(listOf(ByteArray(0))) }
        assertEncodeFails("批次过大") {
            encodeFrames(List(MAX_BATCH_PACKETS + 1) { byteArrayOf(1) })
        }
        assertEncodeFails("批次过大") {
            encodeFrames(List(40) { ByteArray(MAX_PACKET_BYTES) })
        }
    }

    @Test
    fun trimsIpv4PacketToValidatedLength() {
        val packet = ipv4Packet("10.1.0.2", "10.200.0.5", byteArrayOf(9, 9))
        val padded = packet + byteArrayOf(0, 0, 0)

        assertArrayEquals(packet, trimIpv4Packet(padded, padded.size))
        assertNull(trimIpv4Packet(ByteArray(10), 10))
        assertNull(trimIpv4Packet(byteArrayOf(0x65) + ByteArray(19), 20))

        val wrongTotal = packet.copyOf()
        wrongTotal[2] = 0
        wrongTotal[3] = 100
        assertNull(trimIpv4Packet(wrongTotal, wrongTotal.size))

        val badIhl = packet.copyOf()
        badIhl[0] = 0x44
        assertNull(trimIpv4Packet(badIhl, badIhl.size))
    }

    @Test
    fun refusesPacketsSourcedFromOwnVirtualIp() {
        val packet = ipv4Packet("10.200.0.5", "10.200.0.5")
        assertEquals(DownlinkDropReason.SOURCE_SELF, downlinkDropReason(packet, "10.200.0.5/32"))
    }

    @Test
    fun refusesBroadcastAndMulticastDestinations() {
        val broadcast = ipv4Packet("10.1.0.2", "255.255.255.255")
        assertEquals(
            DownlinkDropReason.BROADCAST_DESTINATION,
            downlinkDropReason(broadcast, "10.200.0.5"),
        )
        assertEquals(
            DownlinkDropReason.MULTICAST_DESTINATION,
            downlinkDropReason(ipv4Packet("10.1.0.2", "224.0.0.1"), "10.200.0.5"),
        )
        assertEquals(
            DownlinkDropReason.MULTICAST_DESTINATION,
            downlinkDropReason(ipv4Packet("10.1.0.2", "239.255.255.250"), "10.200.0.5"),
        )
    }

    @Test
    fun refusesOtherDestinationsAndKeepsOurOwnTraffic() {
        assertEquals(
            DownlinkDropReason.OTHER_DESTINATION,
            downlinkDropReason(ipv4Packet("10.1.0.2", "10.200.0.6"), "10.200.0.5"),
        )
        assertNull(
            downlinkDropReason(ipv4Packet("10.1.0.2", "10.200.0.5"), "10.200.0.5"),
        )
    }

    @Test
    fun invalidPacketsAndVirtualIpsAreRejectedAsInvalid() {
        assertEquals(
            DownlinkDropReason.INVALID_PACKET,
            downlinkDropReason(ByteArray(4), "10.200.0.5"),
        )
        assertEquals(
            DownlinkDropReason.INVALID_PACKET,
            downlinkDropReason(ipv4Packet("10.1.0.2", "10.200.0.5"), "not-an-ip"),
        )
    }

    @Test
    fun protocolConstantsMatchVersionTwo() {
        assertEquals(2, TUNNEL_PROTOCOL_VERSION)
        assertEquals(8, FRAME_SEQ_BYTES)
        assertEquals(256, MAX_BATCH_PACKETS)
    }
}
