package cn.edu.gzist.webvpntunnel.tunnel

import org.json.JSONObject
import java.security.SecureRandom

/**
 * Pairing protocol helpers shared by the UI, the settings store and the
 * gateway session.
 *
 * A device identity is `android-` followed by 32 lowercase hex characters
 * (128 random bits), persisted across launches. The pairing code is a random
 * 256-bit value kept for the whole pairing lifecycle; the 8-character
 * `pair_hint` shown on both sides is derived from it so the administrator can
 * verify the request before approving it.
 */
const val PAIR_HINT_LENGTH = 8

private val DEVICE_ID_PATTERN = Regex("^android-[0-9a-f]{32}$")
private val PAIR_CODE_PATTERN = Regex("^[0-9a-f]{64}$")
private val PAIR_HINT_PATTERN = Regex("^[0-9a-f]{8}$")

fun newDeviceId(random: SecureRandom = SecureRandom()): String {
    val bytes = ByteArray(16)
    random.nextBytes(bytes)
    return "android-" + GatewaySigner.hex(bytes)
}

fun isValidDeviceId(value: String): Boolean = DEVICE_ID_PATTERN.matches(value)

fun newPairCode(random: SecureRandom = SecureRandom()): String {
    val bytes = ByteArray(32)
    random.nextBytes(bytes)
    return GatewaySigner.hex(bytes)
}

fun isValidPairCode(value: String): Boolean = PAIR_CODE_PATTERN.matches(value)

/** Display form of the pairing check code: first 8 hex of SHA-256(pairCode). */
fun pairHint(pairCode: String): String =
    GatewaySigner.hex(GatewaySigner.sha256(pairCode.toByteArray(Charsets.UTF_8)))
        .take(PAIR_HINT_LENGTH)

fun normalizePairHint(value: String?): String? {
    val hint = value?.trim()?.lowercase() ?: return null
    return hint.takeIf { PAIR_HINT_PATTERN.matches(it) }
}

/**
 * Reuses the persisted pairing code (when valid), otherwise the in-memory one,
 * and only generates a new code when neither exists. Retries and session
 * recreations must call this instead of generating a fresh code, otherwise an
 * already approved claim on the gateway no longer matches.
 */
fun resolvePendingPairCode(persisted: String?, current: String? = null): String =
    persisted?.takeIf(::isValidPairCode)
        ?: current?.takeIf(::isValidPairCode)
        ?: newPairCode()

/**
 * Bounded exponential backoff with jitter for pairing polling:
 * 2s → 4s → 8s → 10s (capped), with up to 20% positive jitter.
 */
internal class PairPollBackoff(
    private val initialMs: Long = 2_000L,
    private val maxMs: Long = 10_000L,
    private val jitterRatio: Double = 0.2,
    private val random: () -> Double = { Math.random() },
) {
    private var currentMs = initialMs

    fun nextDelayMs(): Long {
        val base = currentMs
        currentMs = minOf(maxMs, currentMs * 2)
        val jitter = (base * jitterRatio * random()).toLong().coerceAtLeast(0L)
        return base + jitter
    }

    fun reset() {
        currentMs = initialMs
    }
}

/** Result of polling `/wv/pair/status`. */
sealed interface PairStatusResult {
    val pairHint: String?

    data class Pending(override val pairHint: String? = null) : PairStatusResult

    data class Approved(
        val token: String,
        val virtualIp: String = "",
        override val pairHint: String? = null,
    ) : PairStatusResult

    data class Expired(
        val message: String,
        override val pairHint: String? = null,
    ) : PairStatusResult

    /** 409 `pair_code_conflict`: another code is bound to this device ID. */
    data class Conflict(
        val message: String,
        override val pairHint: String? = null,
    ) : PairStatusResult

    /** 409 `already_paired` (or legacy 409): needs administrator action. */
    data class AlreadyPaired(
        val message: String,
        override val pairHint: String? = null,
    ) : PairStatusResult

    data class RateLimited(
        override val pairHint: String? = null,
        val message: String = "路由器请求过于频繁，正在自动重试…",
        val retryAfterSeconds: Int? = null,
    ) : PairStatusResult

    data class Retryable(
        override val pairHint: String? = null,
        val message: String,
    ) : PairStatusResult

    data class Failed(
        override val pairHint: String? = null,
        val message: String,
    ) : PairStatusResult
}

internal fun parseRetryAfterSeconds(header: String?): Int? =
    header?.trim()?.toIntOrNull()?.takeIf { it > 0 }?.coerceAtMost(60)

/**
 * Classifies a `/wv/pair/status` HTTP response. 408/429/5xx/404 are
 * retryable, 410 means the claim expired (keep polling, the administrator
 * must approve again), 409 distinguishes a code conflict from an already
 * paired device and 401 is a terminal auth failure. Never treat a transient
 * 429/5xx as "unauthorized".
 */
fun parsePairStatusResponse(
    code: Int,
    body: String,
    retryAfterHeader: String? = null,
): PairStatusResult {
    val json = runCatching { JSONObject(body) }.getOrNull()
    val hint = normalizePairHint(json?.optString("pair_hint"))
    val serverMessage = json?.optString("message")?.trim()?.takeIf { it.isNotEmpty() }
    val serverError = json?.optString("error")?.trim()?.lowercase().orEmpty()

    return when {
        code == 200 -> {
            if (json == null) {
                return PairStatusResult.Failed(hint, "路由器审批响应格式异常")
            }
            if (json.optBoolean("approved", false)) {
                val token = json.optString("token")
                if (token.isBlank()) {
                    return PairStatusResult.Failed(hint, "路由器已通过，但返回的访问令牌为空")
                }
                val rawVip = json.optString("virtual_ip")
                val virtualIp = if (rawVip.isBlank()) {
                    ""
                } else {
                    normalizeVirtualIp(rawVip)
                        ?: return PairStatusResult.Failed(hint, "路由器返回的虚拟 IP 无效：$rawVip")
                }
                PairStatusResult.Approved(token = token, virtualIp = virtualIp, pairHint = hint)
            } else {
                PairStatusResult.Pending(hint)
            }
        }

        code == 410 -> PairStatusResult.Expired(
            serverMessage ?: "配对请求已过期，请在路由器上重新批准",
            hint,
        )

        code == 409 -> {
            val looksAlreadyPaired = serverError == "already_paired" ||
                serverMessage?.contains("已完成配对") == true
            when {
                serverError == "pair_code_conflict" || (serverError.isEmpty() && !looksAlreadyPaired && serverMessage?.contains("配对码") == true) ->
                    PairStatusResult.Conflict(
                        serverMessage ?: "该设备 ID 的配对码与路由器记录不一致，正在等待旧配对过期；请保持等待",
                        hint,
                    )

                looksAlreadyPaired || serverError.isEmpty() -> PairStatusResult.AlreadyPaired(
                    serverMessage ?: "该设备已完成配对或路由器仍保留旧配对记录；请在路由器上删除该设备后重新配对",
                    hint,
                )

                else -> PairStatusResult.Conflict(
                    serverMessage ?: "路由器返回配对冲突（HTTP 409），请保持等待或取消后重试",
                    hint,
                )
            }
        }

        code == 429 -> PairStatusResult.RateLimited(
            pairHint = hint,
            retryAfterSeconds = parseRetryAfterSeconds(retryAfterHeader),
        )

        code == 408 || code == 404 || code in 500..599 -> PairStatusResult.Retryable(
            hint,
            "路由器暂时不可用（HTTP $code），正在重试…",
        )

        code in 300..399 -> PairStatusResult.Failed(
            hint,
            "WebVPN 会话已失效（HTTP $code），请重新登录",
        )

        code == 401 -> PairStatusResult.Failed(
            hint,
            "路由器拒绝了配对状态查询（HTTP 401），请重新登录 WebVPN",
        )

        else -> PairStatusResult.Failed(hint, "路由器返回 HTTP $code")
    }
}
