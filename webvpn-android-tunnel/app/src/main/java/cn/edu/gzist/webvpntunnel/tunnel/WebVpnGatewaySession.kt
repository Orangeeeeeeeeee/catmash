package cn.edu.gzist.webvpntunnel.tunnel

import cn.edu.gzist.webvpntunnel.data.LoginPage
import cn.edu.gzist.webvpntunnel.data.LoginResponse
import cn.edu.gzist.webvpntunnel.data.WebVpnClient
import cn.edu.gzist.webvpntunnel.data.WebVpnCrypto
import java.io.IOException
import java.net.URLEncoder
import java.security.SecureRandom
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.Request
import org.json.JSONObject

data class GatewayStatus(
    val ok: Boolean,
    val message: String,
)

sealed interface TokenVerifyResult {
    data class Valid(val policy: TunnelPolicy) : TokenVerifyResult
    data class Unauthorized(val message: String) : TokenVerifyResult
    data class Failed(val message: String) : TokenVerifyResult
}

data class PairStatusResult(
    val approved: Boolean = false,
    val token: String = "",
    val virtualIp: String = "",
    val error: String? = null,
    val message: String? = null,
)

/**
 * One WebVPN authenticated session used to prepare a pairing request.
 *
 * Pairing must travel through the campus WebVPN reverse proxy; the gateway's
 * campus address is not reachable from the phone directly. The same cookie jar
 * is therefore used for the login page, the session check and every gateway
 * call.
 */
class WebVpnGatewaySession(val baseUrlText: String) {
    private val base = baseUrlText.toHttpUrlOrNull()
        ?: throw IllegalArgumentException("WebVPN 地址格式不正确")
    val client = WebVpnClient(base)
    private val gatewayHttp = WebVpnClient.gatewayHttpClient(client.cookieJar)
    private var loginPage: LoginPage? = null
    private val pairCode: String = run {
        val bytes = ByteArray(32)
        SecureRandom().nextBytes(bytes)
        GatewaySigner.hex(bytes)
    }

    suspend fun ensureLoginPage(force: Boolean = false): LoginPage {
        if (!force) loginPage?.let { return it }
        val page = client.fetchLoginPage()
        loginPage = page
        return page
    }

    suspend fun loadCaptcha(forcePage: Boolean = false): ByteArray {
        val page = ensureLoginPage(forcePage)
        return client.fetchCaptcha(page.captchaId)
    }

    suspend fun login(username: String, password: String, captcha: String): LoginResponse {
        val page = ensureLoginPage()
        var response = client.login(page, username, password, captcha)
        if (!response.success && response.error == "NEED_CONFIRM") {
            response = client.confirmLogin()
        }
        return response
    }

    suspend fun checkSession(): Boolean = client.checkSession()

    suspend fun logout() {
        client.logout()
    }

    suspend fun checkGateway(gatewayHost: String, gatewayPort: Int): GatewayStatus {
        val url = gatewayBaseUrl(gatewayHost, gatewayPort) + "health"
        return withContext(Dispatchers.IO) {
            try {
                val request = Request.Builder()
                    .url(url)
                    .header("Accept", "application/json")
                    .get()
                    .build()
                gatewayHttp.newCall(request).execute().use { response ->
                    if (response.code in 300..399) {
                        return@withContext GatewayStatus(
                            ok = false,
                            message = "路由器网关不可达：WebVPN 返回 ${response.code}，请检查校内 18443 网关服务",
                        )
                    }
                    if (!response.isSuccessful) {
                        return@withContext GatewayStatus(false, "路由器网关返回 HTTP ${response.code}")
                    }
                    val body = response.body?.string().orEmpty()
                    val json = runCatching { JSONObject(body) }.getOrNull()
                    if (json?.optBoolean("ok", false) == true) {
                        GatewayStatus(true, "路由器网关在线")
                    } else {
                        GatewayStatus(false, "路由器网关健康检查响应异常")
                    }
                }
            } catch (e: IOException) {
                GatewayStatus(false, "无法通过 WebVPN 连接路由器网关：${e.message ?: e.javaClass.simpleName}")
            }
        }
    }

    suspend fun verifyToken(
        gatewayHost: String,
        gatewayPort: Int,
        clientId: String,
        token: String,
    ): TokenVerifyResult = try {
        val policy = TunnelPolicyClient.fetch(gatewayHttp, gatewayBaseUrl(gatewayHost, gatewayPort), clientId, token)
        TokenVerifyResult.Valid(policy)
    } catch (e: TunnelPolicyUnauthorizedException) {
        TokenVerifyResult.Unauthorized(e.message ?: "令牌已失效")
    } catch (e: Exception) {
        TokenVerifyResult.Failed(e.message ?: "校验访问令牌失败，请稍后重试")
    }

    suspend fun pairStatus(
        gatewayHost: String,
        gatewayPort: Int,
        clientId: String,
    ): PairStatusResult = withContext(Dispatchers.IO) {
        val id = URLEncoder.encode(clientId, "UTF-8")
        val url = gatewayBaseUrl(gatewayHost, gatewayPort) + "pair/status?id=$id"
        try {
            val request = Request.Builder()
                .url(url)
                .header("Accept", "application/json")
                .header("X-GZ-Pair-Code", pairCode)
                .get()
                .build()
            gatewayHttp.newCall(request).execute().use { response ->
                if (response.code in 300..399) {
                    return@withContext PairStatusResult(
                        error = "路由器网关不可达（WebVPN 返回 ${response.code}）",
                    )
                }
                val body = response.body?.string().orEmpty()
                if (response.code == 409) {
                    val msg = runCatching { JSONObject(body).optString("message") }.getOrNull()
                        ?.takeIf { it.isNotBlank() }
                        ?: "该设备已完成配对；如需重新领取令牌，请在路由器上删除该设备后重新配对"
                    return@withContext PairStatusResult(error = msg)
                }
                if (!response.isSuccessful) {
                    return@withContext PairStatusResult(error = "路由器返回 HTTP ${response.code}")
                }
                val json = JSONObject(body)
                if (json.optBoolean("approved", false)) {
                    val rawVip = json.optString("virtual_ip")
                    val normalizedVip = if (rawVip.isNotBlank()) {
                        normalizeVirtualIp(rawVip)
                            ?: return@withContext PairStatusResult(error = "路由器返回的虚拟 IP 无效：$rawVip")
                    } else {
                        ""
                    }
                    PairStatusResult(
                        approved = true,
                        token = json.optString("token"),
                        virtualIp = normalizedVip,
                    )
                } else {
                    PairStatusResult(approved = false)
                }
            }
        } catch (e: IOException) {
            PairStatusResult(error = "查询审批状态失败：${e.message ?: e.javaClass.simpleName}")
        } catch (e: org.json.JSONException) {
            PairStatusResult(error = "路由器审批响应格式异常")
        }
    }

    private fun gatewayBaseUrl(gatewayHost: String, gatewayPort: Int): String {
        val host = gatewayHost.trim().removePrefix("http://").removePrefix("https://").trimEnd('/')
        val encoded = WebVpnCrypto.encryptTarget(host)
        return "${base.toString()}http-$gatewayPort/$encoded/wv/"
    }
}
