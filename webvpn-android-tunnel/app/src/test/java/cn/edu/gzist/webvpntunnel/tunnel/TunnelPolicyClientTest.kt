package cn.edu.gzist.webvpntunnel.tunnel

import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelPolicyClientTest {
    private val fakeToken = "fake-token-for-test-0123456789abc"
    private val validBody =
        """{"version":1,"routes":["10.0.1.0/24","192.168.1.100/32"],"dns":["10.0.1.53"],"mtu":1400}"""

    private fun httpClient(): OkHttpClient = OkHttpClient.Builder()
        .followRedirects(false)
        .followSslRedirects(false)
        .build()

    private fun withServer(block: (MockWebServer) -> Unit) {
        val server = MockWebServer()
        server.start()
        try {
            block(server)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun fetchesPolicyWithSignedHeaders() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(validBody),
        )
        val base = server.url("/http-18443/ENCRYPTED/wv/").toString()
        val before = System.currentTimeMillis()

        val policy = runBlocking {
            TunnelPolicyClient.fetch(httpClient(), base, "android-test1234", fakeToken)
        }
        val after = System.currentTimeMillis()

        assertEquals(1, policy.version)
        assertEquals(listOf("10.0.1.0/24", "192.168.1.100/32"), policy.routes)
        assertEquals(listOf("10.0.1.53"), policy.dns)
        assertEquals(1400, policy.mtu)

        val request = server.takeRequest()
        assertEquals("GET", request.method)
        assertEquals("/http-18443/ENCRYPTED/wv/config", request.path)
        assertEquals("application/json", request.getHeader("Accept"))
        assertEquals("android-test1234", request.getHeader("X-GZ-Client"))
        val ts = request.getHeader("X-GZ-Ts")!!.toLong()
        assertTrue(ts in before..after)
        val nonce = request.getHeader("X-GZ-Nonce")!!
        assertTrue(Regex("^[0-9a-f]{32}$").matches(nonce))
        assertEquals(
            GatewaySigner.sign(
                macKey = GatewaySigner.macKey(fakeToken),
                method = "GET",
                uri = "/wv/config",
                ts = ts,
                nonce = nonce,
                body = ByteArray(0),
            ),
            request.getHeader("X-GZ-Sign"),
        )
    }

    @Test
    fun acceptsMissingDnsAndAppendsConfigToBaseWithoutTrailingSlash() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"version":4,"routes":["10.1.0.0/16"],"mtu":1380}"""),
        )
        val base = server.url("/http-18443/ENCRYPTED/wv").toString()

        val policy = runBlocking {
            TunnelPolicyClient.fetch(httpClient(), base, "android-test1234", fakeToken)
        }

        assertEquals(emptyList<String>(), policy.dns)
        assertEquals(4, policy.version)
        assertEquals("/http-18443/ENCRYPTED/wv/config", server.takeRequest().path)
    }

    @Test
    fun parsesRouterAssignedVirtualIpFromConfig() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody(
                    """{"version":5,"routes":["10.1.0.0/16"],"mtu":1380,"virtual_ip":"10.200.0.2"}""",
                ),
        )

        val policy = runBlocking {
            TunnelPolicyClient.fetch(
                httpClient(),
                server.url("/http-18443/ENCRYPTED/wv/").toString(),
                "android-test1234",
                fakeToken,
            )
        }

        assertEquals("10.200.0.2", policy.virtualIp)
    }

    @Test
    fun configUrlHandlesTrailingSlash() {
        assertEquals(
            "https://webvpn.gzist.edu.cn/http-18443/abc/wv/config",
            TunnelPolicyClient.configUrl("https://webvpn.gzist.edu.cn/http-18443/abc/wv/"),
        )
        assertEquals(
            "https://webvpn.gzist.edu.cn/http-18443/abc/wv/config",
            TunnelPolicyClient.configUrl("https://webvpn.gzist.edu.cn/http-18443/abc/wv"),
        )
    }

    @Test
    fun redirectIsTreatedAsLoginFailure() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(302)
                .setHeader("Location", "https://webvpn.gzist.edu.cn/wengine-vpn/failed"),
        )

        val error = assertThrows(TunnelPolicyException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(
                    httpClient(),
                    server.url("/http-18443/ENCRYPTED/wv/").toString(),
                    "android-test1234",
                    fakeToken,
                )
            }
        }

        assertTrue(error.message!!.contains("302"))
        assertTrue(error.message!!.contains("重定向"))
    }

    @Test
    fun unauthorizedStatusIsPermanent() = withServer { server ->
        server.enqueue(MockResponse().setResponseCode(401).setBody("error"))
        val error = assertThrows(TunnelPolicyUnauthorizedException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(
                    httpClient(),
                    server.url("/http-18443/ENCRYPTED/wv/").toString(),
                    "android-test1234",
                    fakeToken,
                )
            }
        }
        assertTrue(error.message!!.contains("HTTP 401"))
    }

    @Test
    fun retryableStatusesAreClassifiedAsRetryable() = withServer { server ->
        for (code in listOf(404, 408, 429, 500, 503)) {
            server.enqueue(MockResponse().setResponseCode(code).setBody("error"))
            if (code == 408) {
                // OkHttp transparently retries a 408 once, so queue a second reply.
                server.enqueue(MockResponse().setResponseCode(code).setBody("error"))
            }
            val error = assertThrows(TunnelPolicyRetryableException::class.java) {
                runBlocking {
                    TunnelPolicyClient.fetch(
                        httpClient(),
                        server.url("/http-18443/ENCRYPTED/wv/").toString(),
                        "android-test1234",
                        fakeToken,
                    )
                }
            }
            assertTrue("code=$code msg=${error.message}", error.message!!.contains("HTTP $code"))
        }
    }

    @Test
    fun rateLimitCarriesRetryAfterSeconds() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(429)
                .setHeader("Retry-After", "17")
                .setBody("slow down"),
        )
        val error = assertThrows(TunnelPolicyRetryableException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(
                    httpClient(),
                    server.url("/http-18443/ENCRYPTED/wv/").toString(),
                    "android-test1234",
                    fakeToken,
                )
            }
        }
        assertTrue(error.message!!.contains("429"))
        assertEquals(17, error.retryAfterSeconds)
    }

    @Test
    fun forbiddenStatusIsNonRetryableFailure() = withServer { server ->
        server.enqueue(MockResponse().setResponseCode(403).setBody("error"))
        val error = assertThrows(TunnelPolicyException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(
                    httpClient(),
                    server.url("/http-18443/ENCRYPTED/wv/").toString(),
                    "android-test1234",
                    fakeToken,
                )
            }
        }
        assertTrue(error.message!!.contains("HTTP 403"))
    }

    @Test
    fun invalidJsonIsTreatedAsFailure() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "text/html")
                .setBody("<html>login</html>"),
        )

        val error = assertThrows(TunnelPolicyException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(
                    httpClient(),
                    server.url("/http-18443/ENCRYPTED/wv/").toString(),
                    "android-test1234",
                    fakeToken,
                )
            }
        }

        assertTrue(error.message!!.contains("不是有效 JSON"))
    }

    @Test
    fun invalidPolicyIsTreatedAsFailure() = withServer { server ->
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setHeader("Content-Type", "application/json")
                .setBody("""{"version":1,"routes":["0.0.0.0/0"],"dns":[],"mtu":1400}"""),
        )

        val error = assertThrows(TunnelPolicyException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(
                    httpClient(),
                    server.url("/http-18443/ENCRYPTED/wv/").toString(),
                    "android-test1234",
                    fakeToken,
                )
            }
        }

        assertTrue(error.message!!.contains("0.0.0.0/0"))
    }

    @Test
    fun connectionFailureIsWrappedInChineseError() {
        val server = MockWebServer()
        server.start()
        val base = server.url("/http-18443/ENCRYPTED/wv/").toString()
        server.shutdown()

        val error = assertThrows(TunnelPolicyException::class.java) {
            runBlocking {
                TunnelPolicyClient.fetch(httpClient(), base, "android-test1234", fakeToken)
            }
        }

        assertTrue(error.message!!.contains("拉取隧道策略失败"))
        assertTrue(error.message!!.contains("无法连接路由器网关"))
    }
}
