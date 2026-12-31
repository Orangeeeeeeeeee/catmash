package cn.edu.gzist.webvpntunnel.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class LoginPageParserTest {
    @Test
    fun parsesRealLoginPageFixture() {
        val html = javaClass.classLoader
            .getResourceAsStream("webvpn_login.html")!!
            .bufferedReader()
            .use { it.readText() }

        val page = LoginPageParser.parse(html)

        assertEquals(
            "QpZ7Z3xjeJ9BUKBbSAGbdXZs3n86MTc5ODQ0MTU3MTUyODIzNDYxOA",
            page.csrf,
        )
        assertEquals("yd2ZZMJbXhn4yxT", page.captchaId)
        assertFalse(page.needCaptcha)
    }

    @Test
    fun supportsAttributeQuoteVariants() {
        val html = """
            <input type='hidden' name='_csrf' value='csrf-1'>
            <input name=captcha_id value=cap-1>
            <input name="needCaptcha" value="true">
        """.trimIndent()

        val page = LoginPageParser.parse(html)

        assertEquals("csrf-1", page.csrf)
        assertEquals("cap-1", page.captchaId)
        assertTrue(page.needCaptcha)
    }

    @Test
    fun missingCsrfIsRejected() {
        val error = assertThrows(IllegalArgumentException::class.java) {
            LoginPageParser.parse("<input name=\"captcha_id\" value=\"cap\">")
        }
        assertEquals("登录页缺少 _csrf", error.message)
    }

    @Test
    fun missingCaptchaIdBecomesEmpty() {
        val page = LoginPageParser.parse(
            "<input type=\"hidden\" name=\"_csrf\" value=\"csrf\">",
        )
        assertEquals("", page.captchaId)
        assertFalse(page.needCaptcha)
    }
}
