package cn.edu.gzist.webvpntunnel.data

import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.CookieJar
import okhttp3.FormBody
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request

class WebVpnHttpException(val code: Int) : IOException("HTTP $code")

/**
 * Minimal implementation of the Sunlogin (WebVPN) handshake:
 *
 * 1. GET /login, read the static `_csrf` and `captcha_id` hidden fields.
 * 2. POST /do-login with the AES-encrypted password.
 * 3. If the server answers NEED_CONFIRM, POST /do-confirm-login.
 *
 * The portal does not rotate `_csrf` or `captcha_id` in its JS after a failed
 * login; `TOO_MANY_ATTEMPTS` / `IP_FORBIDDEN` are additional business errors
 * that should also reveal the captcha input.
 */
class WebVpnClient(
    baseUrl: HttpUrl = DEFAULT_BASE_URL,
    val cookieJar: InMemoryCookieJar = InMemoryCookieJar(),
    private val http: OkHttpClient = defaultHttpClient(cookieJar),
) {
    private val baseUrl: HttpUrl = if (baseUrl.encodedPath.endsWith("/")) {
        baseUrl
    } else {
        baseUrl.newBuilder().encodedPath(baseUrl.encodedPath + "/").build()
    }

    suspend fun fetchLoginPage(): LoginPage = withContext(Dispatchers.IO) {
        val request = Request.Builder()
            .url(baseUrl.resolve("login")!!)
            .header("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
            .header("User-Agent", USER_AGENT)
            .get()
            .build()
        http.newCall(request).execute().use { response ->
            if (!response.isSuccessful) throw WebVpnHttpException(response.code)
            val body = response.body?.string().orEmpty()
            LoginPageParser.parse(body)
        }
    }

    suspend fun login(
        page: LoginPage,
        username: String,
        password: String,
        captcha: String,
    ): LoginResponse = withContext(Dispatchers.IO) {
        val form = FormBody.Builder()
            .add("_csrf", page.csrf)
            .add("auth_type", "local")
            .add("username", username)
            .add("password", WebVpnCrypto.encryptPassword(password))
            .add("needCaptcha", page.needCaptcha.toString())
            .add("captcha_id", page.captchaId)
            .add("captcha", captcha)
            .build()
        val request = Request.Builder()
            .url(baseUrl.resolve("do-login")!!)
            .header("Accept", "application/json, text/javascript, */*; q=0.01")
            .header("X-Requested-With", "XMLHttpRequest")
            .header("Referer", baseUrl.resolve("login").toString())
            .header("User-Agent", USER_AGENT)
            .post(form)
            .build()
        executeJson(request)
    }

    suspend fun confirmLogin(): LoginResponse = withContext(Dispatchers.IO) {
        val request = Request.Builder()
            .url(baseUrl.resolve("do-confirm-login")!!)
            .header("Accept", "application/json, text/javascript, */*; q=0.01")
            .header("X-Requested-With", "XMLHttpRequest")
            .header("Referer", baseUrl.resolve("login").toString())
            .header("User-Agent", USER_AGENT)
            .post(FormBody.Builder().build())
            .build()
        executeJson(request)
    }

    suspend fun fetchCaptcha(captchaId: String): ByteArray = withContext(Dispatchers.IO) {
        if (captchaId.isBlank()) throw IOException("缺少验证码标识")
        val url = baseUrl.newBuilder()
            .addPathSegment("captcha")
            .addPathSegment("$captchaId.png")
            .addQueryParameter("reload", System.currentTimeMillis().toString())
            .build()
        val request = Request.Builder()
            .url(url)
            .header("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
            .header("Referer", baseUrl.resolve("login").toString())
            .header("User-Agent", USER_AGENT)
            .get()
            .build()
        http.newCall(request).execute().use { response ->
            if (!response.isSuccessful) throw WebVpnHttpException(response.code)
            val contentType = response.header("Content-Type").orEmpty()
            val bytes = response.body?.bytes() ?: throw IOException("验证码响应为空")
            if (bytes.isEmpty()) throw IOException("验证码响应为空")
            if (contentType.isNotEmpty() && !contentType.startsWith("image/")) {
                throw IOException("验证码响应格式异常")
            }
            bytes
        }
    }

    /**
     * Returns true only when the current cookies are accepted by the WebVPN root
     * and the server renders the authenticated portal. Anonymous requests are
     * redirected to /login, so redirects are deliberately not followed here.
     */
    suspend fun checkSession(): Boolean = withContext(Dispatchers.IO) {
        val noRedirect = http.newBuilder()
            .followRedirects(false)
            .followSslRedirects(false)
            .build()
        val request = Request.Builder()
            .url(baseUrl)
            .header("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
            .header("User-Agent", USER_AGENT)
            .get()
            .build()
        noRedirect.newCall(request).execute().use { response ->
            if (response.code != 200) return@withContext false
            val body = response.body?.string().orEmpty()
            body.isNotBlank() &&
                !body.contains("id=\"login\"") &&
                !body.contains("name=\"_csrf\"") &&
                (body.contains("个人信息") || body.contains("logout") || body.contains("wengine-vpn"))
        }
    }

    /** Best-effort logout; used after a pairing attempt so it does not hold a WebVPN seat. */
    suspend fun logout(): Boolean = withContext(Dispatchers.IO) {
        try {
            val request = Request.Builder()
                .url(baseUrl.resolve("logout")!!)
                .header("User-Agent", USER_AGENT)
                .get()
                .build()
            http.newCall(request).execute().use { it.isSuccessful || it.code in 300..399 }
        } catch (_: Exception) {
            false
        }
    }

    private fun executeJson(request: Request): LoginResponse {
        http.newCall(request).execute().use { response ->
            if (!response.isSuccessful) throw WebVpnHttpException(response.code)
            val body = response.body?.string().orEmpty()
            return LoginResponseParser.parse(body)
        }
    }

    companion object {
        val DEFAULT_BASE_URL: HttpUrl = "https://webvpn.gzist.edu.cn/".toHttpUrl()

        const val USER_AGENT =
            "Mozilla/5.0 (Linux; Android 15; Mobile) AppleWebKit/537.36 (KHTML, like Gecko) " +
                "Chrome/131.0.0.0 Mobile Safari/537.36"

        fun defaultHttpClient(cookieJar: CookieJar): OkHttpClient = OkHttpClient.Builder()
            .cookieJar(cookieJar)
            .retryOnConnectionFailure(false)
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(25, TimeUnit.SECONDS)
            .writeTimeout(25, TimeUnit.SECONDS)
            .callTimeout(40, TimeUnit.SECONDS)
            .build()

        /**
         * Client used to call the gateway through the WebVPN reverse proxy.
         * Redirects must not be followed: WebVPN answers an unreachable gateway
         * with a 302 to /wengine-vpn/failed, which must surface as an error.
         */
        fun gatewayHttpClient(cookieJar: CookieJar, callTimeoutSeconds: Long = 40): OkHttpClient =
            OkHttpClient.Builder()
                .cookieJar(cookieJar)
                .retryOnConnectionFailure(false)
                .followRedirects(false)
                .followSslRedirects(false)
                .connectTimeout(15, TimeUnit.SECONDS)
                .readTimeout(25, TimeUnit.SECONDS)
                .writeTimeout(25, TimeUnit.SECONDS)
                .callTimeout(callTimeoutSeconds, TimeUnit.SECONDS)
                .build()
    }
}
