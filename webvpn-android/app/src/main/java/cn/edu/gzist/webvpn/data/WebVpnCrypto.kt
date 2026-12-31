package cn.edu.gzist.webvpn.data

import javax.crypto.Cipher
import javax.crypto.spec.IvParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * Mirrors `encryptPassword` from lib/webvpn-crypto.js.
 *
 * The extension encrypts the UTF-8 password with AES-CFB using the same 16-byte
 * key and IV (no padding) and prefixes the result with the hex-encoded key.
 */
object WebVpnCrypto {
    private const val PASSWORD_KEY = "wrdvpnisawesome!"
    private const val IV_PREFIX_HEX = "77726476706e6973617765736f6d6521"
    private val KEY_BYTES = PASSWORD_KEY.toByteArray(Charsets.UTF_8)

    fun encryptPassword(password: String): String {
        val cipher = Cipher.getInstance("AES/CFB/NoPadding")
        cipher.init(
            Cipher.ENCRYPT_MODE,
            SecretKeySpec(KEY_BYTES, "AES"),
            IvParameterSpec(KEY_BYTES),
        )
        val encrypted = cipher.doFinal(password.toByteArray(Charsets.UTF_8))
        return IV_PREFIX_HEX + encrypted.toHex()
    }

    private fun ByteArray.toHex(): String = buildString(size * 2) {
        for (byte in this@toHex) {
            val value = byte.toInt() and 0xFF
            append(HEX[value ushr 4])
            append(HEX[value and 0x0F])
        }
    }

    private const val HEX = "0123456789abcdef"
}
