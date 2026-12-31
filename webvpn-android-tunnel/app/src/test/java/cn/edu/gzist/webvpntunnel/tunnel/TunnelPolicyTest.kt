package cn.edu.gzist.webvpntunnel.tunnel

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.assertThrows
import org.junit.Test

class TunnelPolicyTest {
    private val validJson =
        """{"version":1,"routes":["10.0.1.0/24","192.168.1.100/32"],"dns":["10.0.1.53"],"mtu":1400}"""

    @Test
    fun parsesValidPolicy() {
        val policy = TunnelPolicy.parseJson(validJson)

        assertEquals(1, policy.version)
        assertEquals(listOf("10.0.1.0/24", "192.168.1.100/32"), policy.routes)
        assertEquals(listOf("10.0.1.53"), policy.dns)
        assertEquals(1400, policy.mtu)
    }

    @Test
    fun missingOrNullDnsBecomesEmptyList() {
        val missing = TunnelPolicy.parseJson(
            """{"version":1,"routes":["10.0.1.0/24"],"mtu":1400}""",
        )
        val nullDns = TunnelPolicy.parseJson(
            """{"version":1,"routes":["10.0.1.0/24"],"dns":null,"mtu":1400}""",
        )

        assertEquals(emptyList<String>(), missing.dns)
        assertEquals(emptyList<String>(), nullDns.dns)
        assertTrue(missing.dns.isEmpty())
    }

    @Test
    fun emptyDnsArrayIsAllowed() {
        val policy = TunnelPolicy.parseJson(
            """{"version":2,"routes":["10.0.1.0/24"],"dns":[],"mtu":9000}""",
        )

        assertEquals(emptyList<String>(), policy.dns)
        assertEquals(9000, policy.mtu)
    }

    @Test
    fun acceptsBoundaryMtuValues() {
        assertEquals(
            576,
            TunnelPolicy.parseJson("""{"version":1,"routes":["10.0.0.0/8"],"mtu":576}""").mtu,
        )
        assertEquals(
            9000,
            TunnelPolicy.parseJson("""{"version":1,"routes":["10.0.0.0/8"],"mtu":9000}""").mtu,
        )
    }

    @Test
    fun invalidJsonIsRejected() {
        for (text in listOf("", "not-json", "[]", "null", """{"version":1,"routes":["10.0.0.0/8",""")) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(text)
            }
            assertTrue(error.message!!.contains("不是有效 JSON"))
        }
    }

    @Test
    fun missingRequiredFieldsAreRejected() {
        val cases = mapOf(
            """{"routes":["10.0.0.0/8"],"mtu":1400}""" to "缺少 version",
            """{"version":1,"mtu":1400}""" to "缺少 routes",
            """{"version":1,"routes":["10.0.0.0/8"]}""" to "缺少 mtu",
        )
        for ((json, expected) in cases) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(json)
            }
            assertTrue(error.message!!, error.message!!.contains(expected))
        }
    }

    @Test
    fun nonIntegerVersionAndMtuAreRejected() {
        val badVersion = listOf(
            """{"version":"1","routes":["10.0.0.0/8"],"mtu":1400}""",
            """{"version":1.5,"routes":["10.0.0.0/8"],"mtu":1400}""",
            """{"version":-1,"routes":["10.0.0.0/8"],"mtu":1400}""",
        )
        for (json in badVersion) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(json)
            }
            assertTrue(error.message!!.contains("version"))
        }
        val badMtu = listOf(
            """{"version":1,"routes":["10.0.0.0/8"],"mtu":"1400"}""",
            """{"version":1,"routes":["10.0.0.0/8"],"mtu":1400.5}""",
            """{"version":1,"routes":["10.0.0.0/8"],"mtu":null}""",
        )
        for (json in badMtu) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(json)
            }
            assertTrue(error.message!!.contains("mtu"))
        }
    }

    @Test
    fun mtuOutOfRangeIsRejected() {
        for (mtu in listOf(575, 0, -1, 9001)) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson("""{"version":1,"routes":["10.0.0.0/8"],"mtu":$mtu}""")
            }
            assertTrue(error.message!!.contains("MTU 超出范围"))
        }
    }

    @Test
    fun emptyOrNonArrayRoutesAreRejected() {
        val empty = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson("""{"version":1,"routes":[],"mtu":1400}""")
        }
        assertTrue(empty.message!!.contains("路由列表为空"))

        val wrongType = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson("""{"version":1,"routes":"10.0.0.0/8","mtu":1400}""")
        }
        assertTrue(wrongType.message!!.contains("routes 字段必须是数组"))

        val nonString = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson("""{"version":1,"routes":["10.0.0.0/8",123],"mtu":1400}""")
        }
        assertTrue(nonString.message!!.contains("非字符串条目"))
    }

    @Test
    fun defaultRouteIsRejected() {
        val error = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["10.0.0.0/8","0.0.0.0/0"],"mtu":1400}""",
            )
        }
        assertTrue(error.message!!.contains("0.0.0.0/0"))
    }

    @Test
    fun duplicateRoutesAreRejected() {
        val error = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["10.0.1.0/24","10.0.1.0/24"],"mtu":1400}""",
            )
        }
        assertTrue(error.message!!.contains("重复路由"))

        val padded = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["10.0.1.0/24"," 10.0.1.0/24 "],"mtu":1400}""",
            )
        }
        assertTrue(padded.message!!.contains("重复路由"))
    }

    @Test
    fun invalidCidrsAreRejected() {
        val badRoutes = listOf(
            "10.0.0.0",
            "10.0.0.0/33",
            "10.0.0.0/-1",
            "10.0.0.256/24",
            "10.0.0/24",
            "10.0.0.0.0/24",
            "host.example/24",
            "10.0.0.0/24/32",
            "",
            "10.0.0.0/024",
        )
        for (route in badRoutes) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(
                    """{"version":1,"routes":["10.0.1.0/24","$route"],"mtu":1400}""",
                )
            }
            assertTrue("route=$route msg=${error.message}", error.message!!.contains("非法 IPv4 CIDR"))
        }
    }

    @Test
    fun invalidDnsEntriesAreRejected() {
        val badDns = listOf(
            "dns.local",
            "10.0.0.256",
            "10.0.0",
            "::1",
            "",
            "0.0.0.0",
            "224.0.0.1",
            "239.1.1.1",
        )
        for (dns in badDns) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(
                    """{"version":1,"routes":["10.0.1.0/24"],"dns":["$dns"],"mtu":1400}""",
                )
            }
            assertTrue("dns=$dns msg=${error.message}", error.message!!.contains("DNS"))
        }
    }

    @Test
    fun nonArrayDnsIsRejected() {
        val error = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["10.0.1.0/24"],"dns":"10.0.0.1","mtu":1400}""",
            )
        }
        assertTrue(error.message!!.contains("dns 字段必须是数组"))
    }

    @Test
    fun dnsOutsideRoutesIsRejected() {
        val error = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["10.0.1.0/24"],"dns":["10.0.0.1"],"mtu":1400}""",
            )
        }
        assertTrue(error.message!!.contains("不在路由网段内"))
    }

    @Test
    fun versionZeroNormalizesToOne() {
        val zero = TunnelPolicy.parseJson(
            """{"version":0,"routes":["10.0.1.0/24"],"mtu":1400}""",
        )
        val one = TunnelPolicy.parseJson(
            """{"version":1,"routes":["10.0.1.0/24"],"mtu":1400}""",
        )

        assertEquals(1, zero.version)
        assertEquals(one, zero.copy(version = 1))
    }

    @Test
    fun reservedRoutesAreRejected() {
        for (route in listOf("0.0.0.0/8", "127.0.0.0/8", "127.1.0.0/16", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32")) {
            val error = assertThrows("route=$route", TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(
                    """{"version":1,"routes":["10.0.1.0/24","$route"],"mtu":1400}""",
                )
            }
            assertTrue("route=$route msg=${error.message}", error.message!!.contains("保留网段"))
        }
    }

    @Test
    fun overlappingReservedRouteIsRejected() {
        // A wide /4 route spans both 224/4 and 240/4 reserved space.
        val error = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["240.0.0.0/3"],"mtu":1400}""",
            )
        }
        assertTrue(error.message!!.contains("保留网段"))
    }

    @Test
    fun toJsonRoundTripsAndIsCanonical() {
        val policy = TunnelPolicy(
            version = 3,
            routes = listOf("10.0.1.0/24", "192.168.1.100/32"),
            dns = listOf("10.0.1.53"),
            mtu = 1380,
        )

        val json = policy.toJson()
        assertEquals(policy, TunnelPolicy.parseJson(json))

        val noDns = TunnelPolicy(version = 1, routes = listOf("10.0.0.0/8"), dns = emptyList(), mtu = 1400)
        assertTrue(noDns.toJson().contains("\"dns\":[]"))
    }

    @Test
    fun extraFieldsAreIgnoredAndRoutesAreNormalized() {
        val policy = TunnelPolicy.parseJson(
            """{"version":1,"routes":[" 10.0.1.0/24 ","10.1.1.5/16"],"dns":[" 10.1.2.3 "],"mtu":1400,"future":true}""",
        )

        assertEquals(listOf("10.0.1.0/24", "10.1.0.0/16"), policy.routes)
        assertEquals(listOf("10.1.2.3"), policy.dns)
    }

    @Test(expected = TunnelPolicyException::class)
    fun leadingZerosInRouteAreRejected() {
        TunnelPolicy.parseJson(
            """{"version":1,"routes":["010.1.1.0/16"],"dns":[],"mtu":1400}""",
        )
    }

    @Test
    fun optionalVirtualIpIsParsedAndOnlySerializedWhenPresent() {
        val withIp = TunnelPolicy.parseJson(
            """{"version":1,"routes":["10.0.1.0/24"],"mtu":1400,"virtual_ip":"10.200.0.2"}""",
        )
        val missing = TunnelPolicy.parseJson(validJson)
        val nullIp = TunnelPolicy.parseJson(
            """{"version":1,"routes":["10.0.1.0/24"],"mtu":1400,"virtual_ip":null}""",
        )

        assertEquals("10.200.0.2", withIp.virtualIp)
        assertNull(missing.virtualIp)
        assertNull(nullIp.virtualIp)
        assertTrue(withIp.toJson().contains("\"virtual_ip\":\"10.200.0.2\""))
        assertFalse(missing.toJson().contains("virtual_ip"))
        assertEquals(withIp, TunnelPolicy.parseJson(withIp.toJson()))
    }

    @Test
    fun invalidVirtualIpIsRejected() {
        val badValues = listOf(
            "bad",
            "10.200.0.0",
            "10.200.0.255",
            "10.200.0.0/32",
            "0.0.0.0",
            "10.200.0.256",
        )
        for (value in badValues) {
            val error = assertThrows(TunnelPolicyException::class.java) {
                TunnelPolicy.parseJson(
                    """{"version":1,"routes":["10.0.1.0/24"],"mtu":1400,"virtual_ip":"$value"}""",
                )
            }
            assertTrue("value=$value msg=${error.message}", error.message!!.contains("virtual_ip"))
        }

        val wrongType = assertThrows(TunnelPolicyException::class.java) {
            TunnelPolicy.parseJson(
                """{"version":1,"routes":["10.0.1.0/24"],"mtu":1400,"virtual_ip":123}""",
            )
        }
        assertTrue(wrongType.message!!.contains("virtual_ip"))
    }

    @Test
    fun normalizeVirtualIpRejectsSentinelsAndFormatsForDisplay() {
        assertEquals("10.200.0.2/32", normalizeVirtualIp("10.200.0.2"))
        assertEquals("10.200.0.2/32", normalizeVirtualIp(" 10.200.0.2/32 "))
        assertNull(normalizeVirtualIp(""))
        assertNull(normalizeVirtualIp("10.200.0.0/32"))
        assertNull(normalizeVirtualIp("10.200.0.255"))
        assertNull(normalizeVirtualIp("0.0.0.0"))
        assertEquals("10.200.0.2", displayVirtualIp("10.200.0.2/32"))
        assertEquals("未分配", displayVirtualIp(""))
    }
}
