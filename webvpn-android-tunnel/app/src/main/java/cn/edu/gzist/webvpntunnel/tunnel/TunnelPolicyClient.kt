package cn.edu.gzist.webvpntunnel.tunnel

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.IOException

class TunnelPolicyUnauthorizedException(message: String) : TunnelPolicyException(message)

/**
 * Transient policy-fetch failure: network error, 404/408/429 or 5xx. The
 * caller may retry or fall back to the cached policy; it must never be
 * treated as a revoked device credential.
 */
class TunnelPolicyRetryableException(
    message: String,
    val retryAfterSeconds: Int? = null,
) : TunnelPolicyException(message)

internal fun isRetryableGatewayStatus(code: Int): Boolean =
    code == 404 || code == 408 || code == 429 || code in 500..599

/**
 * Fetches the router-pushed tunnel policy from `GET <gatewayBase>config`
 * (the gateway sees `/wv/config`) with X-GZ-* request signing.
 */
object TunnelPolicyClient {
    const val CONFIG_PATH = "/wv/config"
    private const val CONFIG_SEGMENT = "config"

    internal fun configUrl(gatewayBase: String): String {
        val base = if (gatewayBase.endsWith("/")) gatewayBase else "$gatewayBase/"
        return base + CONFIG_SEGMENT
    }

    suspend fun fetch(
        http: OkHttpClient,
        gatewayBase: String,
        clientID: String,
        token: String,
    ): TunnelPolicy = withContext(Dispatchers.IO) {
        val url = configUrl(gatewayBase)
        val macKey = GatewaySigner.macKey(token)
        val headers = GatewaySigner.signedHeaders(
            macKey = macKey,
            method = "GET",
            uri = CONFIG_PATH,
            body = ByteArray(0),
            clientId = clientID,
        )
        val request = try {
            Request.Builder()
                .url(url)
                .header("Accept", "application/json")
                .apply { headers.forEach { (name, value) -> header(name, value) } }
                .get()
                .build()
        } catch (_: IllegalArgumentException) {
            throw TunnelPolicyException("拉取隧道策略失败：网关地址无效")
        }

        val response = try {
            http.newCall(request).execute()
        } catch (e: IOException) {
            throw TunnelPolicyRetryableException(
                "拉取隧道策略失败：无法连接路由器网关（${e.message ?: "网络错误"}）",
            )
        }
        response.use { resp ->
            if (resp.isRedirect) {
                throw TunnelPolicyException(
                    "拉取隧道策略失败：网关返回 HTTP ${resp.code} 重定向，WebVPN 登录可能已失效或网关不支持策略接口",
                )
            }
            if (resp.code == 401) {
                throw TunnelPolicyUnauthorizedException("设备认证失败（HTTP 401，可能已被路由器删除或令牌已失效），请重新配对")
            }
            if (isRetryableGatewayStatus(resp.code)) {
                val message = when (resp.code) {
                    429 -> "拉取隧道策略失败：网关限流（HTTP 429）"
                    else -> "拉取隧道策略失败：网关返回 HTTP ${resp.code}"
                }
                throw TunnelPolicyRetryableException(
                    message,
                    retryAfterSeconds = if (resp.code == 429) {
                        parseRetryAfterSeconds(resp.header("Retry-After"))
                    } else {
                        null
                    },
                )
            }
            if (resp.code != 200) {
                throw TunnelPolicyException("拉取隧道策略失败：网关返回 HTTP ${resp.code}")
            }
            val body = try {
                resp.body?.string().orEmpty()
            } catch (_: IOException) {
                throw TunnelPolicyRetryableException("拉取隧道策略失败：读取网关响应失败")
            }
            return@withContext TunnelPolicy.parseJson(body)
        }
    }
}
