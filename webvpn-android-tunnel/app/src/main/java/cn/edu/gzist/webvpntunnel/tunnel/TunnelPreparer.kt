package cn.edu.gzist.webvpntunnel.tunnel

import cn.edu.gzist.webvpntunnel.data.LoginResponse
import cn.edu.gzist.webvpntunnel.data.TunnelPolicyCache
import cn.edu.gzist.webvpntunnel.data.WebVpnClient
import cn.edu.gzist.webvpntunnel.data.WebVpnCrypto
import kotlinx.coroutines.CancellationException
import okhttp3.OkHttpClient
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

data class PreparedTunnel(
    val wsUrl: String,
    val clientID: String,
    val token: String,
    val virtualIP: String,
    val policy: TunnelPolicy,
    val policyVersion: Int = policy.version,
    val policyFromCache: Boolean = false,
    val policyWarning: String? = null,
    val http: OkHttpClient,
)

/** Result of fetching (or falling back to the cached) router-pushed policy. */
data class PolicyResolution(
    val policy: TunnelPolicy,
    val fromCache: Boolean,
    val warning: String?,
)

object TunnelPreparer {
    suspend fun prepare(
        cfg: TunnelConfig,
        policyCache: TunnelPolicyCache? = null,
        onStatus: (String) -> Unit,
    ): PreparedTunnel {
        onStatus("正在登录 WebVPN")
        val baseUrl = cfg.webvpnBaseUrl.toHttpUrlOrNull()
            ?: throw IllegalArgumentException("WebVPN 地址格式无效：${cfg.webvpnBaseUrl}")
        val client = WebVpnClient(baseUrl)
        val page = client.fetchLoginPage()
        var resp: LoginResponse = client.login(page, cfg.username, cfg.password, cfg.captcha)
        if (!resp.success && resp.error == "NEED_CONFIRM") {
            onStatus("需要确认登录")
            resp = client.confirmLogin()
        }
        if (!resp.success) {
            throw IllegalStateException(resp.message ?: resp.error ?: "WebVPN 登录失败")
        }
        val encHost = WebVpnCrypto.encryptTarget(cfg.gatewayHost)
        val base = cfg.webvpnBaseUrl.trimEnd('/') + "/"
        val gatewayBase = base + "http-${cfg.gatewayPort}/$encHost/wv/"
        val wsUrl = base + "ws-${cfg.gatewayPort}/$encHost/wv/ws"
        val http = WebVpnClient.gatewayHttpClient(client.cookieJar, callTimeoutSeconds = 0)

        // Fetch the router policy exactly once per connection preparation.
        // WebSocket reconnects inside TunnelEngine never call this again.
        onStatus("WebVPN 登录成功，正在获取路由器下发的隧道策略")
        val resolution = resolvePolicy(
            fetchPolicy = { TunnelPolicyClient.fetch(http, gatewayBase, cfg.clientID, cfg.token) },
            policyCache = policyCache,
            onStatus = onStatus,
        )
        // A freshly fetched policy always wins. If the router omitted
        // virtual_ip (no lease for this client yet), fall back to the last
        // saved pairing/lease address; never invent a default.
        val fetchedVirtualIp = if (resolution.fromCache) null else resolution.policy.virtualIp
        val savedVirtualIp = cfg.virtualIP.ifBlank { resolution.policy.virtualIp.orEmpty() }
        val virtualIp = resolveVirtualIp(fetchedVirtualIp, savedVirtualIp)
        if (fetchedVirtualIp != null) {
            // Best effort: the connection still works if persistence fails.
            val saved = runCatching { policyCache?.saveVirtualIp(virtualIp) }.getOrNull()
            if (saved != true && policyCache != null) {
                runCatching { android.util.Log.w("TunnelPreparer", "failed to persist virtual IP") }
            }
        }
        return PreparedTunnel(
            wsUrl = wsUrl,
            clientID = cfg.clientID,
            token = cfg.token,
            virtualIP = virtualIp,
            policy = resolution.policy,
            policyVersion = resolution.policy.version,
            policyFromCache = resolution.fromCache,
            policyWarning = resolution.warning,
            http = http,
        )
    }

    /**
     * Picks the virtual IP for this connection. The server-provided value is
     * authoritative; otherwise the last pairing/lease value saved locally is
     * used. With neither, the connection is refused rather than guessing.
     */
    internal fun resolveVirtualIp(serverVirtualIp: String?, savedVirtualIp: String): String {
        val server = serverVirtualIp?.trim().orEmpty()
        if (server.isNotEmpty()) {
            return normalizeVirtualIp(server)
                ?: throw IllegalStateException("路由器下发的虚拟 IP 无效：$server")
        }
        val saved = savedVirtualIp.trim()
        if (saved.isNotEmpty()) {
            return normalizeVirtualIp(saved)
                ?: throw IllegalStateException("上次保存的虚拟 IP 无效，请重新完成路由器配对")
        }
        throw IllegalStateException("尚未分配虚拟 IP，请先登录 WebVPN 并完成路由器审批后再连接")
    }

    /**
     * Uses a freshly fetched policy when possible. On failure, falls back to
     * the last router-pushed policy if one is cached; without a cache it
     * refuses to connect rather than inventing local defaults.
     */
    internal suspend fun resolvePolicy(
        fetchPolicy: suspend () -> TunnelPolicy,
        policyCache: TunnelPolicyCache?,
        onStatus: (String) -> Unit,
        retryDelaysMs: List<Long> = listOf(500L, 1_000L, 2_000L),
        delay: suspend (Long) -> Unit = { kotlinx.coroutines.delay(it) },
    ): PolicyResolution {
        var lastRetryable: TunnelPolicyRetryableException? = null
        for (attempt in 0..retryDelaysMs.size) {
            try {
                val policy = fetchPolicy()
                // Persisting a successfully fetched policy is best effort: a
                // storage failure must not block an otherwise valid connection.
                runCatching { policyCache?.savePolicy(policy) }
                return PolicyResolution(policy = policy, fromCache = false, warning = null)
            } catch (e: CancellationException) {
                throw e
            } catch (e: TunnelPolicyUnauthorizedException) {
                // Do not fall back to a cached policy when the gateway explicitly
                // rejected our token (device removed or revoked), and do not
                // retry: 401 is permanent until the device is paired again.
                throw IllegalStateException(e.message ?: "设备认证失败，请重新配对")
            } catch (e: TunnelPolicyRetryableException) {
                lastRetryable = e
                if (attempt < retryDelaysMs.size) {
                    onStatus("策略拉取失败，正在重试：${e.message ?: "网络错误"}")
                    val retryAfterMs = e.retryAfterSeconds?.let { minOf(it * 1000L, 5_000L) } ?: 0L
                    delay(maxOf(retryDelaysMs[attempt], retryAfterMs))
                    continue
                }
            } catch (e: Exception) {
                return fallbackPolicy(e, policyCache, onStatus)
            }
        }
        return fallbackPolicy(
            lastRetryable ?: TunnelPolicyRetryableException("策略拉取失败"),
            policyCache,
            onStatus,
        )
    }

    private suspend fun fallbackPolicy(
        e: Exception,
        policyCache: TunnelPolicyCache?,
        onStatus: (String) -> Unit,
    ): PolicyResolution {
        val detail = e.message?.takeIf { it.isNotBlank() } ?: "未知错误"
        val cached = policyCache?.loadPolicy()
        if (cached != null) {
            val warning = "策略拉取失败，沿用上次下发配置（版本 ${cached.version}）"
            onStatus("$warning：$detail")
            return PolicyResolution(
                policy = cached,
                fromCache = true,
                warning = "$warning：$detail",
            )
        }
        throw IllegalStateException("路由器尚未下发隧道策略，无法获取策略：$detail")
    }
}
