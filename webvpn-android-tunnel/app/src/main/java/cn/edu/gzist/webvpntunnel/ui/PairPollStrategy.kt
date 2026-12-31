package cn.edu.gzist.webvpntunnel.ui

import cn.edu.gzist.webvpntunnel.tunnel.PairPollBackoff
import cn.edu.gzist.webvpntunnel.tunnel.PairStatusResult

/** One poll-loop decision derived from a single [PairStatusResult]. */
internal sealed interface PairPollDecision {
    data class Approved(val token: String, val virtualIp: String) : PairPollDecision
    data class Retry(val delayMs: Long, val message: String) : PairPollDecision
    data class Stop(val message: String) : PairPollDecision
}

/**
 * Pure state machine for `GET /wv/pair/status` polling.
 *
 * - Pending / 410 claim-expired / 409 pair_code_conflict / retryable network errors keep
 *   polling with the SAME pairing code and exponential backoff.
 * - 429 honors Retry-After (capped by caller-provided mapping) and never looks like Unauthorized.
 * - 409 already_paired / non-retryable failures stop and surface an explicit message.
 * - `pairHint` always mirrors the latest 8-character verification code from the server
 *   (falling back to the locally derived hint).
 */
internal class PairPollStrategy(
    private val initialHint: String? = null,
    private val backoff: PairPollBackoff = PairPollBackoff(),
    private val retryAfterDelayMs: (Int) -> Long = { seconds -> seconds * 1_000L },
) {
    /** Latest 8-character verification code shown to the user. */
    var pairHint: String? = initialHint
        private set

    fun onResult(result: PairStatusResult): PairPollDecision {
        result.pairHint?.let { pairHint = it }
        return when (result) {
            is PairStatusResult.Pending -> PairPollDecision.Retry(
                delayMs = backoff.nextDelayMs(),
                message = "审批请求已提交，等待管理员在路由器上批准…",
            )
            is PairStatusResult.Approved -> PairPollDecision.Approved(result.token, result.virtualIp)
            is PairStatusResult.Expired -> PairPollDecision.Retry(
                delayMs = backoff.nextDelayMs(),
                message = "配对凭据已过期，请在路由器上重新批准（沿用同一配对码），批准后将自动继续…",
            )
            is PairStatusResult.Conflict -> PairPollDecision.Retry(
                delayMs = backoff.nextDelayMs(),
                message = "配对码冲突：${result.message}（保持同一配对码继续重试）",
            )
            is PairStatusResult.AlreadyPaired -> PairPollDecision.Stop(
                "该设备 ID 已被其他配对请求占用：${result.message}。请取消后重新发起配对。",
            )
            is PairStatusResult.RateLimited -> {
                val retryAfterMs = result.retryAfterSeconds?.let { retryAfterDelayMs(it) } ?: 0L
                PairPollDecision.Retry(
                    delayMs = maxOf(backoff.nextDelayMs(), retryAfterMs),
                    message = "路由器请求过于频繁，将稍后重试…",
                )
            }
            is PairStatusResult.Retryable -> PairPollDecision.Retry(
                delayMs = backoff.nextDelayMs(),
                message = "网络波动，正在重试：${result.message}",
            )
            is PairStatusResult.Failed -> PairPollDecision.Stop(result.message)
        }
    }
}
