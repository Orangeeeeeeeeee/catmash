package cn.edu.gzist.webvpntunnel.ui

import cn.edu.gzist.webvpntunnel.tunnel.PairPollBackoff
import cn.edu.gzist.webvpntunnel.tunnel.PairStatusResult
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PairPollStrategyTest {
    private val hint = "0123abcd"

    private fun strategy(initialHint: String? = null) = PairPollStrategy(
        initialHint = initialHint,
        backoff = PairPollBackoff(
            initialMs = 1_000L,
            maxMs = 8_000L,
            jitterRatio = 0.0,
            random = { 0.0 },
        ),
    )

    @Test
    fun pendingKeepsPollingWithBackoffAndServerHint() {
        val strategy = strategy("oldhint0")

        val first = strategy.onResult(PairStatusResult.Pending(hint))
        val second = strategy.onResult(PairStatusResult.Pending(hint))

        assertEquals(hint, strategy.pairHint)
        assertTrue(first is PairPollDecision.Retry)
        assertEquals(1_000L, (first as PairPollDecision.Retry).delayMs)
        assertTrue(second is PairPollDecision.Retry)
        assertEquals(2_000L, (second as PairPollDecision.Retry).delayMs)
    }

    @Test
    fun expiredClaimKeepsPollingWithSameCode() {
        val strategy = strategy(hint)
        val decision = strategy.onResult(PairStatusResult.Expired("配对请求已过期"))

        assertTrue(decision is PairPollDecision.Retry)
        assertTrue((decision as PairPollDecision.Retry).message.contains("重新批准"))
        assertEquals(hint, strategy.pairHint)
    }

    @Test
    fun codeConflictKeepsPollingAndSurfacesHint() {
        val strategy = strategy()
        val decision = strategy.onResult(PairStatusResult.Conflict("冲突", hint))

        assertTrue(decision is PairPollDecision.Retry)
        assertTrue((decision as PairPollDecision.Retry).message.contains("配对码冲突"))
        assertEquals(hint, strategy.pairHint)
    }

    @Test
    fun alreadyPairedStopsWithClearMessage() {
        val strategy = strategy()
        val decision = strategy.onResult(PairStatusResult.AlreadyPaired("该设备已完成配对", hint))

        assertTrue(decision is PairPollDecision.Stop)
        assertTrue((decision as PairPollDecision.Stop).message.contains("重新发起配对"))
        assertEquals(hint, strategy.pairHint)
    }

    @Test
    fun rateLimitedHonorsRetryAfterAndNeverStopsAsUnauthorized() {
        val strategy = strategy()
        val decision = strategy.onResult(
            PairStatusResult.RateLimited(hint, retryAfterSeconds = 9),
        )

        assertTrue(decision is PairPollDecision.Retry)
        val retry = decision as PairPollDecision.Retry
        assertEquals(9_000L, retry.delayMs)
        assertTrue(retry.message.contains("频繁"))
    }

    @Test
    fun rateLimitedUsesBackoffWhenRetryAfterMissing() {
        val strategy = strategy()
        val decision = strategy.onResult(PairStatusResult.RateLimited(hint)) as PairPollDecision.Retry

        assertEquals(1_000L, decision.delayMs)
    }

    @Test
    fun retryableNetworkErrorKeepsPolling() {
        val strategy = strategy()
        val decision = strategy.onResult(
            PairStatusResult.Retryable(hint, "路由器暂时不可用（HTTP 503）"),
        ) as PairPollDecision.Retry

        assertEquals(1_000L, decision.delayMs)
        assertTrue(decision.message.contains("网络波动"))
        assertEquals(hint, strategy.pairHint)
    }

    @Test
    fun failedResultStops() {
        val strategy = strategy()
        val decision = strategy.onResult(PairStatusResult.Failed(hint, "需要重新登录"))

        assertTrue(decision is PairPollDecision.Stop)
        assertEquals("需要重新登录", (decision as PairPollDecision.Stop).message)
    }

    @Test
    fun approvedReturnsTokenAndVirtualIp() {
        val strategy = strategy(hint)
        val decision = strategy.onResult(
            PairStatusResult.Approved("tok", "10.200.0.5", hint),
        )

        assertEquals(PairPollDecision.Approved("tok", "10.200.0.5"), decision)
    }
}
