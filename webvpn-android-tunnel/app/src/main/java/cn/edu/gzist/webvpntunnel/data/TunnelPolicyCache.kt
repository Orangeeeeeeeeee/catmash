package cn.edu.gzist.webvpntunnel.data

import cn.edu.gzist.webvpntunnel.tunnel.TunnelPolicy

/**
 * Persistence for the last tunnel policy pushed by the router gateway.
 * There is no local fallback policy: [loadPolicy] returns null when the
 * router has never delivered one.
 */
interface TunnelPolicyCache {
    fun loadPolicy(): TunnelPolicy?

    fun savePolicy(policy: TunnelPolicy): Boolean

    /**
     * Persists the last router-issued virtual IP (canonical `<ipv4>/32`).
     * Default no-op keeps lightweight test caches source compatible.
     */
    fun saveVirtualIp(virtualIp: String): Boolean = true
}
