package cn.edu.gzist.webvpntunnel.tunnel

import java.io.IOException
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelEngineSessionTest {
    private fun response(code: Int, retryAfter: String? = null): Response {
        val builder = Response.Builder()
            .request(Request.Builder().url("https://webvpn.invalid/wv/ws").build())
            .protocol(Protocol.HTTP_1_1)
            .code(code)
            .message("test")
            .body("".toResponseBody())
        if (retryAfter != null) builder.header("Retry-After", retryAfter)
        return builder.build()
    }

    @Test
    fun redirectOnWebSocketHandshakeRequiresWebVpnRelogin() {
        for (code in listOf(301, 302, 303, 307, 308)) {
            val error = TunnelEngine.classifyWebSocketFailure(
                response(code),
                IOException("Expected HTTP 101 response but was '$code'"),
            )
            assertTrue("HTTP $code should require WebVPN relogin", error is WebVpnSessionExpiredException)
        }
    }

    @Test
    fun gatewayUnauthorizedAndRateLimitedAreNotTreatedAsSessionExpiry() {
        assertFalse(
            TunnelEngine.classifyWebSocketFailure(response(401), IOException("unauthorized")) is WebVpnSessionExpiredException,
        )
        assertFalse(
            TunnelEngine.classifyWebSocketFailure(response(429), IOException("rate limited")) is WebVpnSessionExpiredException,
        )
    }

    @Test
    fun plainNetworkFailureIsNotTreatedAsSessionExpiry() {
        assertFalse(
            TunnelEngine.classifyWebSocketFailure(null, IOException("timeout")) is WebVpnSessionExpiredException,
        )
    }
}
