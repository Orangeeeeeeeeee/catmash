package cn.edu.gzist.webvpntunnel.tunnel

import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

/** Raised for any invalid or missing router-pushed tunnel policy. */
open class TunnelPolicyException(message: String) : IllegalArgumentException(message)

/**
 * Tunnel policy pushed by the router gateway: a list of IPv4 CIDRs to route
 * through the tunnel, optional IPv4 DNS servers and the tunnel MTU.
 */
data class TunnelPolicy(
    val version: Int,
    val routes: List<String>,
    val dns: List<String>,
    val mtu: Int,
    /**
     * Optional router-assigned virtual IP delivered as `virtual_ip` in
     * `/wv/config`. Null when the gateway did not include the field.
     */
    val virtualIp: String? = null,
) {
    fun toJson(): String = JSONObject().apply {
        put("version", version)
        put("routes", JSONArray(routes))
        put("dns", JSONArray(dns))
        put("mtu", mtu)
        if (virtualIp != null) put("virtual_ip", virtualIp)
    }.toString()

    companion object {
        const val MIN_MTU = 576
        const val MAX_MTU = 9000

        /**
         * Parses and validates a policy JSON document. Throws
         * [TunnelPolicyException] with a Chinese message on any problem.
         */
        fun parseJson(text: String): TunnelPolicy {
            val root = try {
                JSONObject(text)
            } catch (_: JSONException) {
                throw TunnelPolicyException("隧道策略响应不是有效 JSON，可能 WebVPN 登录已失效")
            }

            val rawVersion = readInt(root, "version")
            if (rawVersion < 0) throw TunnelPolicyException("隧道策略字段 version 不能为负数：$rawVersion")
            // Same rule as the Go gateway: version 0 (legacy or hand-edited
            // policy) normalizes to version 1.
            val version = if (rawVersion == 0) 1 else rawVersion

            val routes = parseRoutes(root)
            val dns = parseDns(root)
            for (server in dns) {
                if (routes.none { routeContainsIpv4(it, server) }) {
                    throw TunnelPolicyException("隧道策略 DNS $server 不在路由网段内，已拒绝")
                }
            }
            val mtu = readInt(root, "mtu")
            if (mtu !in MIN_MTU..MAX_MTU) {
                throw TunnelPolicyException("隧道策略 MTU 超出范围（$MIN_MTU–$MAX_MTU）：$mtu")
            }
            val virtualIp = parseVirtualIp(root)
            return TunnelPolicy(version = version, routes = routes, dns = dns, mtu = mtu, virtualIp = virtualIp)
        }

        private fun parseVirtualIp(root: JSONObject): String? {
            if (!root.has("virtual_ip") || root.isNull("virtual_ip")) return null
            val raw = root.opt("virtual_ip") as? String
                ?: throw TunnelPolicyException("隧道策略字段 virtual_ip 必须是 IPv4 地址")
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) return null
            val canonical = canonicalIpv4(trimmed)
                ?: throw TunnelPolicyException("隧道策略字段 virtual_ip 必须是 IPv4 地址：$raw")
            if (canonical == "0.0.0.0") {
                throw TunnelPolicyException("隧道策略字段 virtual_ip 不能为 0.0.0.0")
            }
            val lastOctet = canonical.substringAfterLast('.')
            if (lastOctet == "0" || lastOctet == "255") {
                throw TunnelPolicyException("隧道策略字段 virtual_ip 不能是网络或广播地址：$raw")
            }
            return canonical
        }

        private fun readInt(root: JSONObject, key: String): Int {
            if (!root.has(key) || root.isNull(key)) {
                throw TunnelPolicyException("隧道策略缺少 $key 字段")
            }
            val raw = root.opt(key)
            val value = when (raw) {
                is Int -> raw
                is Long -> if (raw in Int.MIN_VALUE..Int.MAX_VALUE) raw.toInt() else null
                is Number -> {
                    val d = raw.toDouble()
                    if (d.isFinite() && d == Math.rint(d) && d >= Int.MIN_VALUE && d <= Int.MAX_VALUE) {
                        d.toInt()
                    } else {
                        null
                    }
                }
                else -> null
            } ?: throw TunnelPolicyException("隧道策略字段 $key 必须是整数")
            return value
        }

        private fun parseRoutes(root: JSONObject): List<String> {
            if (!root.has("routes") || root.isNull("routes")) {
                throw TunnelPolicyException("隧道策略缺少 routes 字段")
            }
            val array = root.optJSONArray("routes")
                ?: throw TunnelPolicyException("隧道策略 routes 字段必须是数组")
            if (array.length() == 0) {
                throw TunnelPolicyException("隧道策略路由列表为空")
            }
            val seen = HashSet<String>()
            val routes = ArrayList<String>(array.length())
            for (i in 0 until array.length()) {
                if (array.isNull(i)) {
                    throw TunnelPolicyException("隧道策略 routes 包含空条目")
                }
                val raw = array.opt(i) as? String
                    ?: throw TunnelPolicyException("隧道策略 routes 包含非字符串条目")
                val cidr = parseCidr(raw)
                if (overlapsReserved(cidr.network, cidr.prefix)) {
                    throw TunnelPolicyException("隧道策略路由包含保留网段：${cidr.text}")
                }
                if (!seen.add(cidr.text)) {
                    throw TunnelPolicyException("隧道策略包含重复路由：${cidr.text}")
                }
                routes.add(cidr.text)
            }
            return routes
        }

        private fun parseDns(root: JSONObject): List<String> {
            if (!root.has("dns") || root.isNull("dns")) return emptyList()
            val array = root.optJSONArray("dns")
                ?: throw TunnelPolicyException("隧道策略 dns 字段必须是数组")
            val dns = ArrayList<String>(array.length())
            val seen = HashSet<String>()
            for (i in 0 until array.length()) {
                if (array.isNull(i)) {
                    throw TunnelPolicyException("隧道策略 dns 包含空条目")
                }
                val raw = array.opt(i) as? String
                    ?: throw TunnelPolicyException("隧道策略 dns 包含非字符串条目")
                val canonical = canonicalIpv4(raw.trim())
                    ?: throw TunnelPolicyException("隧道策略包含非法 IPv4 DNS 地址：$raw")
                val octets = canonical.split(".")
                val first = octets[0].toInt()
                if (first == 0 && octets.all { it == "0" }) {
                    throw TunnelPolicyException("隧道策略 DNS 不能为 0.0.0.0")
                }
                if (first in 224..239) {
                    throw TunnelPolicyException("隧道策略 DNS 不能为组播地址：$canonical")
                }
                if (!seen.add(canonical)) {
                    throw TunnelPolicyException("隧道策略包含重复 DNS 地址：$canonical")
                }
                dns.add(canonical)
            }
            return dns
        }

        private data class Cidr(val text: String, val network: Long, val prefix: Int)

        private val RESERVED_NETWORKS = listOf(
            0x00000000L to 8, // "this network"
            0x7F000000L to 8, // loopback
            0xA9FE0000L to 16, // link-local
            0xE0000000L to 4, // multicast
            0xF0000000L to 4, // reserved / broadcast
        )

        private fun overlapsReserved(network: Long, prefix: Int): Boolean {
            for ((reservedNetwork, reservedPrefix) in RESERVED_NETWORKS) {
                val minPrefix = minOf(prefix, reservedPrefix)
                val mask = if (minPrefix == 0) {
                    0L
                } else {
                    (0xFFFFFFFFL shl (32 - minPrefix)) and 0xFFFFFFFFL
                }
                if ((network and mask) == (reservedNetwork and mask)) return true
            }
            return false
        }

        private fun ipv4ToLong(canonical: String): Long {
            val octets = canonical.split(".").map { it.toInt() }
            return (octets[0].toLong() shl 24) or
                (octets[1].toLong() shl 16) or
                (octets[2].toLong() shl 8) or
                octets[3].toLong()
        }

        private fun routeContainsIpv4(canonicalRoute: String, canonicalIp: String): Boolean {
            val parts = canonicalRoute.split("/")
            val prefix = parts[1].toInt()
            val mask = if (prefix == 32) {
                0xFFFFFFFFL
            } else {
                (0xFFFFFFFFL shl (32 - prefix)) and 0xFFFFFFFFL
            }
            return (ipv4ToLong(parts[0]) and mask) == (ipv4ToLong(canonicalIp) and mask)
        }

        private fun parseCidr(rawValue: String): Cidr {
            val raw = rawValue.trim()
            val parts = raw.split("/")
            if (parts.size != 2) {
                throw TunnelPolicyException("隧道策略包含非法 IPv4 CIDR：$rawValue")
            }
            val ip = canonicalIpv4(parts[0])
                ?: throw TunnelPolicyException("隧道策略包含非法 IPv4 CIDR：$rawValue")
            val prefixRaw = parts[1]
            if (!Regex("^[0-9]{1,2}$").matches(prefixRaw) || (prefixRaw.length > 1 && prefixRaw.startsWith('0'))) {
                throw TunnelPolicyException("隧道策略包含非法 IPv4 CIDR：$rawValue")
            }
            val prefix = prefixRaw.toInt()
            if (prefix !in 0..32) {
                throw TunnelPolicyException("隧道策略包含非法 IPv4 CIDR：$rawValue")
            }
            if (prefix == 0) {
                throw TunnelPolicyException("隧道策略包含默认路由 0.0.0.0/0，已拒绝")
            }
            // Mask host bits to match Go's net.ParseCIDR and LuCI's parse_cidr.
            val octets = ip.split(".").map { it.toInt() }
            val value = ((octets[0].toLong() shl 24) or (octets[1].toLong() shl 16) or (octets[2].toLong() shl 8) or octets[3].toLong())
            val mask = if (prefix == 32) 0xFFFFFFFFL else (0xFFFFFFFFL shl (32 - prefix)) and 0xFFFFFFFFL
            val net = value and mask
            val normalized = "${(net shr 24) and 0xFF}.${(net shr 16) and 0xFF}.${(net shr 8) and 0xFF}.${net and 0xFF}"
            return Cidr("$normalized/$prefix", net, prefix)
        }

        fun canonicalIpv4(value: String): String? {
            val octets = value.split(".")
            if (octets.size != 4) return null
            val numbers = IntArray(4)
            for (i in 0..3) {
                val part = octets[i]
                if (!Regex("^[0-9]{1,3}$").matches(part)) return null
                // Reject leading zeros to stay consistent with Go and LuCI.
                if (part.length > 1 && part.startsWith('0')) return null
                val n = part.toInt()
                if (n !in 0..255) return null
                numbers[i] = n
            }
            return numbers.joinToString(".")
        }
    }
}
