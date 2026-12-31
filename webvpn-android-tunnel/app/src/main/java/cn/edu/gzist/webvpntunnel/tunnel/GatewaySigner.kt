package cn.edu.gzist.webvpntunnel.tunnel

import java.security.MessageDigest
import java.security.SecureRandom
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * Shared crypto/signing helpers for the gateway protocol.
 *
 * The gateway authenticates every request with an HMAC-SHA256 signature over
 * the method, path, timestamp, nonce and the SHA-256 of the request body.
 * The MAC key is derived from the paired token: SHA-256("gzvpn-v1\0mac\0" + token).
 */
object GatewaySigner {
    const val EMPTY_BODY_SHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

    private const val KEY_PREFIX = "gzvpn-v1\u0000"
    private const val HEX_DIGITS = "0123456789abcdef"

    fun deriveKey(token: String, label: String): ByteArray {
        val md = MessageDigest.getInstance("SHA-256")
        md.update(KEY_PREFIX.toByteArray(Charsets.UTF_8))
        md.update(label.toByteArray(Charsets.UTF_8))
        md.update(byteArrayOf(0))
        md.update(token.toByteArray(Charsets.UTF_8))
        return md.digest()
    }

    fun macKey(token: String): ByteArray = deriveKey(token, "mac")

    fun sha256(data: ByteArray): ByteArray =
        MessageDigest.getInstance("SHA-256").digest(data)

    fun hmacSha256(key: ByteArray, data: ByteArray): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(key, "HmacSHA256"))
        return mac.doFinal(data)
    }

    fun hex(data: ByteArray): String = buildString(data.size * 2) {
        for (b in data) {
            val v = b.toInt() and 0xFF
            append(HEX_DIGITS[v ushr 4])
            append(HEX_DIGITS[v and 0x0F])
        }
    }

    /** 16 random bytes as 32 lowercase hex characters. */
    fun randomNonce(): String {
        val bytes = ByteArray(16)
        SecureRandom().nextBytes(bytes)
        return hex(bytes)
    }

    /** Signature over "METHOD\nURI\nTS\nNONCE\nSHA256HEX(body)". */
    fun sign(
        macKey: ByteArray,
        method: String,
        uri: String,
        ts: Long,
        nonce: String,
        body: ByteArray,
    ): String {
        val text = "${method.uppercase()}\n$uri\n$ts\n$nonce\n${hex(sha256(body))}"
        return hex(hmacSha256(macKey, text.toByteArray(Charsets.UTF_8)))
    }

    fun signedHeaders(
        macKey: ByteArray,
        method: String,
        uri: String,
        body: ByteArray,
        clientId: String,
        ts: Long = System.currentTimeMillis(),
        nonce: String = randomNonce(),
    ): Map<String, String> = linkedMapOf(
        "X-GZ-Ts" to ts.toString(),
        "X-GZ-Nonce" to nonce,
        "X-GZ-Sign" to sign(macKey, method, uri, ts, nonce, body),
        "X-GZ-Client" to clientId,
    )
}
