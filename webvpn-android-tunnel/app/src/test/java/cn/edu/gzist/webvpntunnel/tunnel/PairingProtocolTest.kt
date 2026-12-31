package cn.edu.gzist.webvpntunnel.tunnel

import java.security.SecureRandom
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PairingProtocolTest {
    private val hint = "0123abcd"

    @Test
    fun newDeviceIdIsAndroidPrefixPlus128BitLowercaseHex() {
        val id = newDeviceId()

        assertEquals(40, id.length)
        assertTrue(id.startsWith("android-"))
        assertTrue(id.removePrefix("android-").all { it in "0123456789abcdef" })
        assertTrue(isValidDeviceId(id))
    }

    @Test
    fun newDeviceIdsAreRandomAndDistinct() {
        val ids = (1..20).map { newDeviceId() }
        assertEquals(20, ids.toSet().size)
        assertNotEquals(ids[0], ids[1])
    }

    @Test
    fun legacyShortDeviceIdsAreRejected() {
        assertFalse(isValidDeviceId("android-12345678"))
        assertFalse(isValidDeviceId("android-1"))
        assertFalse(isValidDeviceId(""))
        assertFalse(isValidDeviceId("ios-0123456789abcdef0123456789abcdef"))
        assertFalse(isValidDeviceId("android-0123456789ABCDEF0123456789abcdef"))
        assertFalse(isValidDeviceId("android-0123456789abcdef0123456789abcde"))
        assertFalse(isValidDeviceId("android-0123456789abcdef0123456789abcdef0"))
    }

    @Test
    fun newPairCodeIs64LowercaseHexAndValidated() {
        val code = newPairCode()

        assertEquals(64, code.length)
        assertTrue(code.all { it in "0123456789abcdef" })
        assertTrue(isValidPairCode(code))
        assertFalse(isValidPairCode(code.dropLast(1)))
        assertFalse(isValidPairCode(code.uppercase()))
        assertFalse(isValidPairCode("not-a-code"))
        assertNotEquals(code, newPairCode())
    }

    @Test
    fun pairHintIsDeterministicEightHexCharacters() {
        val code = "0123456789abcdef".repeat(4)
        val expected = GatewaySigner.hex(
            GatewaySigner.sha256(code.toByteArray(Charsets.UTF_8)),
        ).take(8)

        assertEquals(8, pairHint(code).length)
        assertEquals(expected, pairHint(code))
        assertEquals(pairHint(code), pairHint(code))
        assertTrue(pairHint(code).all { it in "0123456789abcdef" })
    }

    @Test
    fun normalizePairHintAcceptsOnlyEightHexCharacters() {
        assertEquals(hint, normalizePairHint(" 0123ABCD "))
        assertNull(normalizePairHint(null))
        assertNull(normalizePairHint(""))
        assertNull(normalizePairHint("0123abc"))
        assertNull(normalizePairHint("0123abcd0"))
        assertNull(normalizePairHint("zzzzzzzz"))
    }

    @Test
    fun resolvePendingPairCodeKeepsPersistedOrCurrentCode() {
        val persisted = "a".repeat(64)
        val current = "b".repeat(64)

        assertEquals(persisted, resolvePendingPairCode(persisted, current))
        assertEquals(current, resolvePendingPairCode(null, current))
        assertEquals(current, resolvePendingPairCode("bad", current))
    }

    @Test
    fun resolvePendingPairCodeGeneratesOnlyWhenNothingValidExists() {
        val generated = resolvePendingPairCode(null, null)

        assertTrue(isValidPairCode(generated))
        assertTrue(isValidPairCode(resolvePendingPairCode("bad", "also-bad")))
    }

    @Test
    fun deterministicRandomProducesStableDeviceId() {
        val random = SecureRandom.getInstance("SHA1PRNG").apply { setSeed(42L) }
        val id = newDeviceId(random)

        assertTrue(isValidDeviceId(id))
        assertTrue(id.startsWith("android-"))
    }

    @Test
    fun approvedResponseReturnsTokenVirtualIpAndHint() {
        val result = parsePairStatusResponse(
            200,
            """{"approved":true,"token":"tok-123","virtual_ip":"10.200.0.5","pair_hint":"$hint"}""",
        )

        assertEquals(PairStatusResult.Approved("tok-123", "10.200.0.5/32", hint), result)
    }

    @Test
    fun approvedResponseWithoutVirtualIpIsAccepted() {
        val result = parsePairStatusResponse(
            200,
            """{"approved":true,"token":"tok-123","pair_hint":"$hint"}""",
        )

        assertEquals(PairStatusResult.Approved("tok-123", "", hint), result)
    }

    @Test
    fun approvedResponseWithInvalidTokenOrVirtualIpFails() {
        val noToken = parsePairStatusResponse(
            200,
            """{"approved":true,"token":"","pair_hint":"$hint"}""",
        )
        assertTrue(noToken is PairStatusResult.Failed)
        assertTrue((noToken as PairStatusResult.Failed).message.contains("访问令牌为空"))

        val badVip = parsePairStatusResponse(
            200,
            """{"approved":true,"token":"tok-123","virtual_ip":"999.1.1.1","pair_hint":"$hint"}""",
        )
        assertTrue(badVip is PairStatusResult.Failed)
        assertTrue((badVip as PairStatusResult.Failed).message.contains("虚拟 IP 无效"))
    }

    @Test
    fun pendingResponseCarriesHint() {
        val result = parsePairStatusResponse(200, """{"approved":false,"pair_hint":"$hint"}""")
        assertEquals(PairStatusResult.Pending(hint), result)
    }

    @Test
    fun expiredClaimIsRetryableExpiredResult() {
        val result = parsePairStatusResponse(
            410,
            """{"error":"pair_claim_expired","message":"配对请求已过期，请重新批准","pair_hint":"$hint"}""",
        )

        assertTrue(result is PairStatusResult.Expired)
        assertEquals(hint, result.pairHint)
        assertTrue((result as PairStatusResult.Expired).message.contains("重新批准"))
    }

    @Test
    fun conflictAndAlreadyPairedAreDistinguished() {
        val conflict = parsePairStatusResponse(
            409,
            """{"error":"pair_code_conflict","message":"该设备已有其他配对码的申请","pair_hint":"$hint"}""",
        )
        assertTrue(conflict is PairStatusResult.Conflict)
        assertEquals(hint, conflict.pairHint)

        val already = parsePairStatusResponse(
            409,
            """{"error":"already_paired","message":"该设备已完成配对","pair_hint":"$hint"}""",
        )
        assertTrue(already is PairStatusResult.AlreadyPaired)

        val legacy = parsePairStatusResponse(
            409,
            """{"message":"该设备已完成配对，请在路由器删除后重试"}""",
        )
        assertTrue(legacy is PairStatusResult.AlreadyPaired)
    }

    @Test
    fun rateLimitIsNotUnauthorizedAndKeepsRetryAfter() {
        val result = parsePairStatusResponse(
            429,
            """{"error":"rate_limited","pair_hint":"$hint"}""",
            retryAfterHeader = "12",
        )

        assertTrue(result is PairStatusResult.RateLimited)
        assertEquals(12, (result as PairStatusResult.RateLimited).retryAfterSeconds)
        assertEquals(hint, result.pairHint)
    }

    @Test
    fun transientStatusesAreRetryable() {
        for (code in listOf(404, 408, 500, 502, 503)) {
            val result = parsePairStatusResponse(code, """{"pair_hint":"$hint"}""")
            assertTrue("code=$code result=$result", result is PairStatusResult.Retryable)
            assertEquals(hint, result.pairHint)
            assertTrue((result as PairStatusResult.Retryable).message.contains(code.toString()))
        }
    }

    @Test
    fun permanentStatusesFail() {
        assertTrue(parsePairStatusResponse(401, "{}") is PairStatusResult.Failed)
        assertTrue(parsePairStatusResponse(400, "{}") is PairStatusResult.Failed)
        assertTrue(parsePairStatusResponse(302, "{}") is PairStatusResult.Failed)
        assertTrue(parsePairStatusResponse(200, "not-json") is PairStatusResult.Failed)
    }

    @Test
    fun retryAfterHeaderParsingIsBounded() {
        assertEquals(17, parseRetryAfterSeconds("17"))
        assertEquals(60, parseRetryAfterSeconds("3600"))
        assertNull(parseRetryAfterSeconds("0"))
        assertNull(parseRetryAfterSeconds("-3"))
        assertNull(parseRetryAfterSeconds("soon"))
        assertNull(parseRetryAfterSeconds(null))
    }

    @Test
    fun backoffGrowsExponentiallyWithJitterAndCapsAndResets() {
        val backoff = PairPollBackoff(
            initialMs = 2_000L,
            maxMs = 10_000L,
            jitterRatio = 0.2,
            random = { 0.0 },
        )

        assertEquals(2_000L, backoff.nextDelayMs())
        assertEquals(4_000L, backoff.nextDelayMs())
        assertEquals(8_000L, backoff.nextDelayMs())
        assertEquals(10_000L, backoff.nextDelayMs())
        assertEquals(10_000L, backoff.nextDelayMs())

        backoff.reset()
        assertEquals(2_000L, backoff.nextDelayMs())
    }

    @Test
    fun backoffJitterStaysWithinBounds() {
        val backoff = PairPollBackoff(
            initialMs = 2_000L,
            maxMs = 10_000L,
            jitterRatio = 0.2,
            random = { 1.0 },
        )
        val delay = backoff.nextDelayMs()

        assertTrue("delay=$delay", delay in 2_000L..2_400L)
        assertTrue(delay > 2_000L)
    }
}
