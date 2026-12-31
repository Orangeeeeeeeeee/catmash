package cn.edu.gzist.webvpntunnel.data

import java.io.IOException
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class WebVpnClientTest {
    private lateinit var server: MockWebServer
    private lateinit var client: WebVpnClient

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        client = WebVpnClient(baseUrl = server.url("/"))
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun fullLoginHandshakeUsesEncryptedPasswordAndCookies() = runBlocking {
        server.enqueue(
            MockResponse()
                .setHeader("Content-Type", "text/html; charset=UTF-8")
                .setHeader("Set-Cookie", "JSESSIONID=pre-login; Path=/; HttpOnly")
                .setBody(
                    """
                    <input type="hidden" name="_csrf" value="csrf-1">
                    <input type="hidden" name="captcha_id" value="cap-1">
                    <input type="hidden" name="needCaptcha" value="false">
                    """.trimIndent(),
                ),
        )

        val page = client.fetchLoginPage()

        assertEquals("csrf-1", page.csrf)
        assertEquals("cap-1", page.captchaId)
        val pageRequest = server.takeRequest()
        assertEquals("GET", pageRequest.method)
        assertEquals("/login", pageRequest.path)

        server.enqueue(
            MockResponse()
                .setHeader("Content-Type", "application/json")
                .setHeader("Set-Cookie", "SESSION=abc; Path=/; HttpOnly")
                .setBody("""{"success":true,"url":"/wengine-vpn/index.html"}"""),
        )

        val response = client.login(
            page = page,
            username = "20240001",
            password = "Test@123",
            captcha = "",
        )

        assertTrue(response.success)
        assertEquals("/wengine-vpn/index.html", response.url)
        val loginRequest = server.takeRequest()
        assertEquals("POST", loginRequest.method)
        assertEquals("/do-login", loginRequest.path)
        assertEquals("XMLHttpRequest", loginRequest.getHeader("X-Requested-With"))
        assertTrue(loginRequest.getHeader("Referer")!!.endsWith("/login"))
        val form = loginRequest.body.readUtf8()
        assertTrue(form.contains("_csrf=csrf-1"))
        assertTrue(form.contains("auth_type=local"))
        assertTrue(form.contains("username=20240001"))
        assertTrue(form.contains("needCaptcha=false"))
        assertTrue(form.contains("captcha_id=cap-1"))
        assertTrue(form.contains("captcha="))
        assertTrue(
            form.contains(
                "password=" + WebVpnCrypto.encryptPassword("Test@123"),
            ),
        )

        server.enqueue(
            MockResponse()
                .setHeader("Content-Type", "application/json")
                .setBody("""{"success":true,"data":"https://webvpn.gzist.edu.cn/portal"}"""),
        )

        val confirm = client.confirmLogin()

        assertTrue(confirm.success)
        assertEquals("https://webvpn.gzist.edu.cn/portal", confirm.url)
        val confirmRequest = server.takeRequest()
        assertEquals("POST", confirmRequest.method)
        assertEquals("/do-confirm-login", confirmRequest.path)
        val cookieHeader = confirmRequest.getHeader("Cookie")
        assertNotNull(cookieHeader)
        assertTrue(cookieHeader!!.contains("SESSION=abc"))
    }

    @Test
    fun sendsCaptchaIdInFormWhenCaptchaIsFilled() = runBlocking {
        val page = LoginPage(csrf = "csrf", captchaId = "cap-9", needCaptcha = false)
        server.enqueue(
            MockResponse()
                .setHeader("Content-Type", "application/json")
                .setBody("""{"success":false,"error":"CAPTCHA_FAILED","message":"验证码错误"}"""),
        )

        val response = client.login(page, "20240001", "secret", "a1b2")

        assertEquals("CAPTCHA_FAILED", response.error)
        val request = server.takeRequest()
        val form = request.body.readUtf8()
        assertTrue(form.contains("captcha=a1b2"))
        assertTrue(form.contains("captcha_id=cap-9"))
        assertTrue(form.contains("needCaptcha=false"))
    }

    @Test
    fun fetchesCaptchaBytesWithReloadNonce() = runBlocking {
        val png = byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 1, 2, 3)
        server.enqueue(
            MockResponse()
                .setHeader("Content-Type", "image/png")
                .setBody(Buffer().write(png)),
        )

        val bytes = client.fetchCaptcha("cap-1")

        assertArrayEquals(png, bytes)
        val request = server.takeRequest()
        assertTrue(
            request.path!!.startsWith("/captcha/cap-1.png?reload="),
        )
        assertTrue(request.getHeader("Accept")!!.contains("image/"))
    }

    @Test
    fun nonImageCaptchaResponseIsRejected() {
        server.enqueue(
            MockResponse()
                .setHeader("Content-Type", "text/html")
                .setBody("<html>login</html>"),
        )

        assertThrows(IOException::class.java) {
            runBlocking { client.fetchCaptcha("cap-1") }
        }
    }

    @Test
    fun missingCaptchaIdIsRejected() {
        assertThrows(IOException::class.java) {
            runBlocking { client.fetchCaptcha("") }
        }
    }

    @Test
    fun httpErrorsBecomeWebVpnHttpException() {
        server.enqueue(MockResponse().setResponseCode(500))

        val error = assertThrows(WebVpnHttpException::class.java) {
            runBlocking { client.fetchLoginPage() }
        }

        assertEquals(500, error.code)
    }
}
