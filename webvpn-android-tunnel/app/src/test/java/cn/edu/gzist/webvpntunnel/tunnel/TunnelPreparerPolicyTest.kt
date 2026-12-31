package cn.edu.gzist.webvpntunnel.tunnel

import cn.edu.gzist.webvpntunnel.data.TunnelPolicyCache
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelPreparerPolicyTest {
    private val fetchedPolicy = TunnelPolicy(
        version = 2,
        routes = listOf("10.0.1.0/24"),
        dns = listOf("10.0.1.53"),
        mtu = 1400,
    )
    private val cachedPolicy = TunnelPolicy(
        version = 1,
        routes = listOf("192.168.1.100/32"),
        dns = emptyList(),
        mtu = 1380,
    )

    @Test
    fun successfulFetchIsUsedAndPersisted() {
        val cache = FakePolicyCache(cached = cachedPolicy)
        val statuses = mutableListOf<String>()

        val resolution = runBlocking {
            TunnelPreparer.resolvePolicy(
                fetchPolicy = { fetchedPolicy },
                policyCache = cache,
                onStatus = { statuses += it },
            )
        }

        assertEquals(fetchedPolicy, resolution.policy)
        assertFalse(resolution.fromCache)
        assertNull(resolution.warning)
        assertEquals(fetchedPolicy, cache.cached)
        assertEquals(1, cache.saves)
        assertTrue(statuses.isEmpty())
    }

    @Test
    fun failureFallsBackToCachedPolicyWithWarning() {
        val cache = FakePolicyCache(cached = cachedPolicy)
        val statuses = mutableListOf<String>()

        val resolution = runBlocking {
            TunnelPreparer.resolvePolicy(
                fetchPolicy = { throw TunnelPolicyException("拉取隧道策略失败：网关返回 HTTP 500") },
                policyCache = cache,
                onStatus = { statuses += it },
            )
        }

        assertEquals(cachedPolicy, resolution.policy)
        assertTrue(resolution.fromCache)
        assertEquals("策略拉取失败，沿用上次下发配置（版本 1）：拉取隧道策略失败：网关返回 HTTP 500", resolution.warning)
        assertTrue(statuses.single().contains("策略拉取失败，沿用上次下发配置（版本 1）"))
        assertTrue(statuses.single().contains("HTTP 500"))
        assertEquals(0, cache.saves)
    }

    @Test
    fun failureWithoutCacheRefusesToConnect() {
        val cache = FakePolicyCache(cached = null)

        val error = assertThrows(IllegalStateException::class.java) {
            runBlocking {
                TunnelPreparer.resolvePolicy(
                    fetchPolicy = { throw TunnelPolicyException("拉取隧道策略失败：网关返回 HTTP 404") },
                    policyCache = cache,
                    onStatus = {},
                )
            }
        }

        assertTrue(error.message!!.contains("路由器尚未下发隧道策略"))
        assertTrue(error.message!!.contains("无法获取策略"))
        assertTrue(error.message!!.contains("HTTP 404"))
        assertNull(cache.cached)
    }

    @Test
    fun failureWithoutPolicyCacheObjectRefusesToConnect() {
        val error = assertThrows(IllegalStateException::class.java) {
            runBlocking {
                TunnelPreparer.resolvePolicy(
                    fetchPolicy = { throw TunnelPolicyException("拉取隧道策略失败：无法连接路由器网关") },
                    policyCache = null,
                    onStatus = {},
                )
            }
        }

        assertTrue(error.message!!.contains("路由器尚未下发隧道策略"))
        assertTrue(error.message!!.contains("无法获取策略"))
    }

    @Test
    fun persistenceFailureDoesNotBlockConnection() {
        val cache = FakePolicyCache(cached = cachedPolicy).apply {
            saveResult = false
            throwOnSave = true
        }

        val resolution = runBlocking {
            TunnelPreparer.resolvePolicy(
                fetchPolicy = { fetchedPolicy },
                policyCache = cache,
                onStatus = {},
            )
        }

        assertEquals(fetchedPolicy, resolution.policy)
        assertFalse(resolution.fromCache)
        assertNull(resolution.warning)
        assertEquals(1, cache.saves)
        assertEquals(cachedPolicy, cache.cached)
    }

    @Test
    fun cancellationIsPropagatedInsteadOfFallingBack() {
        val cache = FakePolicyCache(cached = cachedPolicy)

        assertThrows(CancellationException::class.java) {
            runBlocking {
                TunnelPreparer.resolvePolicy(
                    fetchPolicy = { throw CancellationException("cancelled") },
                    policyCache = cache,
                    onStatus = {},
                )
            }
        }
        assertEquals(0, cache.saves)
    }

    @Test
    fun serverVirtualIpWinsOverSavedLease() {
        assertEquals(
            "10.200.0.9/32",
            TunnelPreparer.resolveVirtualIp("10.200.0.9", "10.200.0.5/32"),
        )
    }

    @Test
    fun missingServerVirtualIpFallsBackToSavedLease() {
        assertEquals(
            "10.200.0.5/32",
            TunnelPreparer.resolveVirtualIp(null, "10.200.0.5/32"),
        )
        assertEquals(
            "10.200.0.5/32",
            TunnelPreparer.resolveVirtualIp("", "10.200.0.5"),
        )
    }

    @Test
    fun missingVirtualIpEverywhereRefusesConnection() {
        val error = assertThrows(IllegalStateException::class.java) {
            TunnelPreparer.resolveVirtualIp(null, "")
        }
        assertTrue(error.message!!.contains("尚未分配虚拟 IP"))
    }

    @Test
    fun invalidServerVirtualIpRefusesConnection() {
        val error = assertThrows(IllegalStateException::class.java) {
            TunnelPreparer.resolveVirtualIp("10.200.0.0", "10.200.0.5/32")
        }
        assertTrue(error.message!!.contains("路由器下发的虚拟 IP 无效"))
    }

    @Test
    fun invalidSavedVirtualIpRefusesConnection() {
        val error = assertThrows(IllegalStateException::class.java) {
            TunnelPreparer.resolveVirtualIp(null, "10.200.0.0/32")
        }
        assertTrue(error.message!!.contains("上次保存的虚拟 IP 无效"))
    }

    private class FakePolicyCache(var cached: TunnelPolicy? = null) : TunnelPolicyCache {
        var saves = 0
        var saveResult = true
        var throwOnSave = false

        override fun loadPolicy(): TunnelPolicy? = cached

        override fun savePolicy(policy: TunnelPolicy): Boolean {
            saves++
            if (throwOnSave) throw IllegalStateException("disk full")
            if (saveResult) cached = policy
            return saveResult
        }
    }
}
