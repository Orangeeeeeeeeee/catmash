package cn.edu.gzist.webvpntunnel.data

import org.junit.Assert.assertEquals
import org.junit.Test

class WebVpnCryptoTest {
    @Test
    fun matchesExtensionVectors() {
        val vectors = listOf(
            "Test@123" to
                "77726476706e6973617765736f6d6521d26dc874bb0adc79",
            "密码Abc123!" to
                "77726476706e6973617765736f6d652163a73de75bbaaf28d3852a70c2",
            "a".repeat(16) to
                "77726476706e6973617765736f6d6521e769da619a5a8f2bd1d57922829dac31",
            "x".repeat(17) to
                "77726476706e6973617765736f6d6521fe70c37883439632c8cc603b9b84b52891",
        )

        for ((password, expected) in vectors) {
            assertEquals("password=$password", expected, WebVpnCrypto.encryptPassword(password))
        }
    }

    @Test
    fun keepsPrefixForEmptyPassword() {
        assertEquals(
            "77726476706e6973617765736f6d6521",
            WebVpnCrypto.encryptPassword(""),
        )
    }
}
