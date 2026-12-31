package cn.edu.gzist.webvpntunnel.tunnel

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class GatewaySignerTest {
    private val fakeToken = "fake-token-for-test-0123456789abc"
    private val expectedMacKeyHex =
        "56889b8035311e42530d0716cc6961681b5a19149dc2ff149d43c3aac8b6016f"

    @Test
    fun derivesMacKeyFromToken() {
        assertEquals(expectedMacKeyHex, GatewaySigner.hex(GatewaySigner.macKey(fakeToken)))
        assertNotEquals(
            GatewaySigner.hex(GatewaySigner.macKey(fakeToken)),
            GatewaySigner.hex(GatewaySigner.deriveKey(fakeToken, "enc")),
        )
    }

    @Test
    fun signsEmptyConfigRequestWithFixedVector() {
        val ts = 1700000000000L
        val nonce = "00112233445566778899aabbccddeeff"
        val signature = GatewaySigner.sign(
            macKey = GatewaySigner.macKey(fakeToken),
            method = "GET",
            uri = "/wv/config",
            ts = ts,
            nonce = nonce,
            body = ByteArray(0),
        )

        assertEquals(
            "a99d61c1a94f4fab18535ae948dee907cda5758e0654b0b25bc8aad372e3e451",
            signature,
        )
    }

    @Test
    fun signsNonEmptyBodyWithBodyHash() {
        val ts = 1700000000000L
        val nonce = "00112233445566778899aabbccddeeff"
        val signature = GatewaySigner.sign(
            macKey = GatewaySigner.macKey(fakeToken),
            method = "POST",
            uri = "/wv/config",
            ts = ts,
            nonce = nonce,
            body = "{\"a\":1}".toByteArray(Charsets.UTF_8),
        )

        assertEquals(
            "a1c4b1bea280ef616f92429c38b85136d10f699a0facbbf131182bbd65f997bc",
            signature,
        )
    }

    @Test
    fun emptyBodyHashConstantMatchesSha256() {
        assertEquals(GatewaySigner.EMPTY_BODY_SHA256, GatewaySigner.hex(GatewaySigner.sha256(ByteArray(0))))
    }

    @Test
    fun signedHeadersContainAllRequiredFields() {
        val ts = 1700000000000L
        val nonce = "00112233445566778899aabbccddeeff"
        val headers = GatewaySigner.signedHeaders(
            macKey = GatewaySigner.macKey(fakeToken),
            method = "GET",
            uri = "/wv/config",
            body = ByteArray(0),
            clientId = "android-test1234",
            ts = ts,
            nonce = nonce,
        )

        assertEquals("1700000000000", headers["X-GZ-Ts"])
        assertEquals(nonce, headers["X-GZ-Nonce"])
        assertEquals("android-test1234", headers["X-GZ-Client"])
        assertEquals(
            "a99d61c1a94f4fab18535ae948dee907cda5758e0654b0b25bc8aad372e3e451",
            headers["X-GZ-Sign"],
        )
        assertEquals(
            setOf("X-GZ-Ts", "X-GZ-Nonce", "X-GZ-Sign", "X-GZ-Client"),
            headers.keys,
        )
    }

    @Test
    fun randomNonceIs32LowercaseHexChars() {
        val nonce = GatewaySigner.randomNonce()

        assertEquals(32, nonce.length)
        assertTrue(Regex("^[0-9a-f]{32}$").matches(nonce))
    }

    @Test
    fun signatureChangesWithNonceAndMethod() {
        val key = GatewaySigner.macKey(fakeToken)
        val a = GatewaySigner.sign(key, "GET", "/wv/config", 1700000000000L, "00112233445566778899aabbccddeeff", ByteArray(0))
        val b = GatewaySigner.sign(key, "GET", "/wv/config", 1700000000000L, "ffeeddccbbaa99887766554433221100", ByteArray(0))
        val c = GatewaySigner.sign(key, "POST", "/wv/config", 1700000000000L, "00112233445566778899aabbccddeeff", ByteArray(0))

        assertNotEquals(a, b)
        assertNotEquals(a, c)
    }
}
