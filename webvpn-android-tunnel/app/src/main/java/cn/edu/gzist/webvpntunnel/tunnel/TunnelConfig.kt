package cn.edu.gzist.webvpntunnel.tunnel

/**
 * Local startup configuration. Routing, DNS and MTU are not stored here any
 * more: they always come from the router-pushed [TunnelPolicy].
 */
data class TunnelConfig(
    val webvpnBaseUrl: String = "https://webvpn.gzist.edu.cn/",
    val username: String = "",
    val password: String = "",
    val captcha: String = "",
    val gatewayHost: String = "",
    val gatewayPort: Int = 18443,
    val clientID: String = "android-1",
    val token: String = "",
    // Only the router can assign this address. Empty means "not allocated yet".
    val virtualIP: String = "",
)

/**
 * Normalizes a router-assigned virtual IP to the `<ipv4>/32` form used in
 * [TunnelConfig]. Returns null for anything that is not a usable IPv4 host
 * address. A missing address is represented by an empty string, never by a
 * hard-coded default.
 */
fun normalizeVirtualIp(raw: String): String? {
    val text = raw.trim()
    if (text.isEmpty()) return null
    val host = when {
        text.endsWith("/32") -> text.removeSuffix("/32").trim()
        text.contains('/') -> return null
        else -> text
    }
    val ip = TunnelPolicy.canonicalIpv4(host) ?: return null
    val octets = ip.split(".")
    // 0.0.0.0 is not a tunnel address; a last octet of 0/255 is a network or
    // broadcast address. Rejecting `.0` also drops the old build's sentinel
    // default (10.200.0.0/32) saved by installs that never got a real lease.
    if (octets[0] == "0" && octets[1] == "0" && octets[2] == "0" && octets[3] == "0") return null
    if (octets[3] == "0" || octets[3] == "255") return null
    return "$ip/32"
}

/** User-facing virtual IP, or "未分配" when the router never assigned one. */
fun displayVirtualIp(virtualIP: String): String =
    normalizeVirtualIp(virtualIP)?.substringBefore('/') ?: "未分配"
