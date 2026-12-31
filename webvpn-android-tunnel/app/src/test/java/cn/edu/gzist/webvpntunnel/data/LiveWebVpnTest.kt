package cn.edu.gzist.webvpntunnel.data

import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.delay
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test

/**
 * Opt-in smoke test against https://webvpn.gzist.edu.cn.
 * Run with WEBVPN_LIVE_TEST=1. Uses a non-existent account by default and
 * therefore only verifies the failure/captcha path; override
 * WEBVPN_TEST_USERNAME / WEBVPN_TEST_PASSWORD to test a real login.
 */
class LiveWebVpnTest {
    @Test
    fun liveFailureFlowRequestsCaptcha() = runBlocking {
        assumeTrue("set WEBVPN_LIVE_TEST=1 to run", System.getenv("WEBVPN_LIVE_TEST") == "1")

        val client = WebVpnClient()
        val page = client.fetchLoginPage()

        assertTrue(page.csrf.isNotBlank())
        assertTrue(page.captchaId.isNotBlank())
        println("live page: csrf=${page.csrf.length} chars, captchaId=${page.captchaId}")

        val png = client.fetchCaptcha(page.captchaId)
        assertTrue("captcha image too small: ${png.size}", png.size > 100)
        assertEquals(0x89, png[0].toInt() and 0xFF)
        println("live captcha: ${png.size} bytes")

        val username = System.getenv("WEBVPN_TEST_USERNAME") ?: "2024999999"
        val password = System.getenv("WEBVPN_TEST_PASSWORD") ?: "Webvpn@Test2026"

        val first = client.login(page, username, password, "")
        println("live first login: $first")
        assertFalse(first.success)

        val refreshed = client.fetchCaptcha(page.captchaId)
        assertTrue("refreshed captcha too small", refreshed.size > 100)
        println("live refreshed captcha: ${refreshed.size} bytes")

        val retryDelay = System.getenv("WEBVPN_LIVE_RETRY_DELAY_MS")?.toLongOrNull() ?: 0L
        if (retryDelay > 0) delay(retryDelay)

        val second = client.login(page, username, password, "")
        println("live second login (empty captcha): $second")
        assertTrue(
            "unexpected error after one failure: ${second.error}",
            second.error in setOf(
                "CAPTCHA_FAILED",
                "INVALID_ACCOUNT",
                "TOO_MANY_ATTEMPTS",
                "IP_FORBIDDEN",
            ),
        )
    }
}
