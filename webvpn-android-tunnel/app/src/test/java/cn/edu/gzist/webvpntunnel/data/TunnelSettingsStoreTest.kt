package cn.edu.gzist.webvpntunnel.data

import cn.edu.gzist.webvpntunnel.tunnel.TunnelConfig
import cn.edu.gzist.webvpntunnel.tunnel.TunnelPolicy
import java.util.Base64
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelSettingsStoreTest {
    private val defaults = TunnelConfig(
        gatewayHost = "10.0.0.10",
        clientID = "android-00000000000000000000000000000000",
        virtualIP = "10.200.0.0/32",
    )

    @Test
    fun roundTripsFullConfigEncryptedWithoutPlaintext() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val config = TunnelConfig(
            webvpnBaseUrl = "https://webvpn.gzist.edu.cn/",
            username = "20260001",
            password = "S3cret-Pass!",
            captcha = "ABCD",
            gatewayHost = "10.0.0.10",
            gatewayPort = 19443,
            clientID = "android-0123456789abcdef0123456789abcdef",
            token = "token-abc",
            virtualIP = "10.200.0.5/32",
        )

        store.save(StoredTunnelSettings(config, rememberPassword = true, autoLogin = true))
        val loaded = store.load(TunnelConfig())

        assertEquals(config.copy(captcha = ""), loaded.config)
        assertTrue(loaded.rememberPassword)
        assertTrue(loaded.autoLogin)
        assertFalse(storage.values.values.any { it.contains("S3cret-Pass!") })
        assertFalse(storage.values.values.any { it.contains("token-abc") })
        assertTrue(storage.values.getValue("tunnel_password_encrypted").startsWith("enc:"))
        assertTrue(storage.values.getValue("tunnel_token_encrypted").startsWith("enc:"))
        assertEquals("true", storage.values["tunnel_remember_password"])
        assertEquals("true", storage.values["tunnel_auto_login"])
    }

    @Test
    fun disablingRememberPasswordRemovesPasswordAndAutoLogin() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val config = TunnelConfig(
            username = "20260001",
            password = "old-secret",
            token = "token-abc",
            gatewayHost = "10.0.0.10",
            clientID = "android-0123456789abcdef0123456789abcdef",
        )

        store.save(StoredTunnelSettings(config, rememberPassword = false, autoLogin = true))

        assertNull(storage.values["tunnel_password_encrypted"])
        assertEquals("false", storage.values["tunnel_remember_password"])
        assertEquals("false", storage.values["tunnel_auto_login"])

        val loaded = store.load(defaults)
        assertEquals("", loaded.config.password)
        assertFalse(loaded.rememberPassword)
        assertFalse(loaded.autoLogin)
        assertEquals("20260001", loaded.config.username)
        assertEquals("token-abc", loaded.config.token)

        storage.values["tunnel_password_encrypted"] = FakeCipher().encrypt("stale-secret")!!
        val reloaded = store.load(defaults)
        assertEquals("", reloaded.config.password)
        assertNull(storage.values["tunnel_password_encrypted"])
    }

    @Test
    fun corruptedCiphertextIsDiscardedOnLoad() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val config = TunnelConfig(username = "20260001", password = "secret", token = "token-abc")
        store.save(StoredTunnelSettings(config, rememberPassword = true, autoLogin = true))
        storage.values["tunnel_password_encrypted"] = "not-a-valid-cipher"
        storage.values["tunnel_token_encrypted"] = "enc:@@@not-base64@@@"

        val loaded = store.load(defaults)

        assertEquals("", loaded.config.password)
        assertEquals("", loaded.config.token)
        assertNull(storage.values["tunnel_password_encrypted"])
        assertNull(storage.values["tunnel_token_encrypted"])
        assertEquals("20260001", loaded.config.username)
    }

    @Test
    fun invalidGatewayPortFallsBackToDefaultAndLegacyRoutingKeysAreDiscarded() {
        val storage = InMemoryStorage()
        storage.values["tunnel_gateway_port"] = "not-a-number"
        storage.values["tunnel_nas_ip"] = "192.168.1.100"
        storage.values["tunnel_mtu"] = "-5"
        storage.values["tunnel_routes"] = "192.168.1.100/32"
        val store = TunnelSettingsStore(storage, FakeCipher())

        val loaded = store.load(defaults)

        assertEquals(18443, loaded.config.gatewayPort)
        assertNull(storage.values["tunnel_nas_ip"])
        assertNull(storage.values["tunnel_mtu"])
        assertNull(storage.values["tunnel_routes"])
        assertNull(store.loadPolicy())

        storage.values["tunnel_gateway_port"] = "0"
        val zeroLoaded = store.load(defaults)
        assertEquals(defaults.gatewayPort, zeroLoaded.config.gatewayPort)
    }

    @Test
    fun saveClearsLegacyRoutingKeysAndNeverWritesThem() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        storage.values["tunnel_nas_ip"] = "192.168.1.100"
        storage.values["tunnel_mtu"] = "1380"
        storage.values["tunnel_routes"] = "192.168.1.100/32"

        assertTrue(store.save(StoredTunnelSettings(TunnelConfig(), rememberPassword = true, autoLogin = true)))

        assertNull(storage.values["tunnel_nas_ip"])
        assertNull(storage.values["tunnel_mtu"])
        assertNull(storage.values["tunnel_routes"])
        val changes = storage.writes.single()
        assertNull(changes["tunnel_nas_ip"])
        assertNull(changes["tunnel_mtu"])
        assertNull(changes["tunnel_routes"])
    }

    @Test
    fun missingSwitchesDefaultToEnabledAndCaptchaIsNeverRestored() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())

        val loaded = store.load(defaults.copy(captcha = "ABCD"))

        assertTrue(loaded.rememberPassword)
        assertTrue(loaded.autoLogin)
        assertEquals("", loaded.config.captcha)
        assertEquals(defaults.username, loaded.config.username)
        assertEquals(defaults.gatewayHost, loaded.config.gatewayHost)
    }

    @Test
    fun shouldAutoLoginRequiresFreshLaunchAndCredentials() {
        val base = StoredTunnelSettings(
            config = TunnelConfig(username = "20260001", password = "secret"),
            rememberPassword = true,
            autoLogin = true,
        )

        assertTrue(shouldAutoLogin(base, freshLaunch = true))
        assertFalse(shouldAutoLogin(base, freshLaunch = false))
        assertFalse(shouldAutoLogin(base.copy(autoLogin = false), freshLaunch = true))
        assertFalse(shouldAutoLogin(base.copy(rememberPassword = false), freshLaunch = true))
        assertFalse(
            shouldAutoLogin(base.copy(config = base.config.copy(username = " ")), freshLaunch = true),
        )
        assertFalse(
            shouldAutoLogin(base.copy(config = base.config.copy(password = " ")), freshLaunch = true),
        )
        assertFalse(
            shouldAutoLogin(base.copy(config = base.config.copy(password = "")), freshLaunch = true),
        )
    }

    @Test
    fun emptyTokenRemovesStoredToken() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val withToken = TunnelConfig(username = "20260001", token = "token-abc")
        store.save(StoredTunnelSettings(withToken, rememberPassword = true, autoLogin = true))
        assertNotNull(storage.values["tunnel_token_encrypted"])

        store.save(StoredTunnelSettings(withToken.copy(token = ""), rememberPassword = true, autoLogin = true))

        assertNull(storage.values["tunnel_token_encrypted"])
        assertEquals("", store.load(defaults).config.token)
    }

    @Test
    fun encryptionFailureRemovesKeyAndNeverStoresPlaintext() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher(encryptionAvailable = false))
        val config = TunnelConfig(username = "20260001", password = "plain-password", token = "plain-token")

        store.save(StoredTunnelSettings(config, rememberPassword = true, autoLogin = true))

        assertNull(storage.values["tunnel_password_encrypted"])
        assertNull(storage.values["tunnel_token_encrypted"])
        assertFalse(storage.values.values.any { it.contains("plain-password") })
        assertFalse(storage.values.values.any { it.contains("plain-token") })
        assertEquals(1, storage.writes.size)
        assertTrue(storage.writes.single().values.none { it?.contains("plain-password") == true })
        assertTrue(storage.writes.single().values.none { it?.contains("plain-token") == true })
        assertEquals("", store.load(defaults).config.password)
        assertEquals("", store.load(defaults).config.token)
    }

    @Test
    fun saveWritesAllKeysInSingleAtomicWrite() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val config = TunnelConfig(
            webvpnBaseUrl = "https://webvpn.gzist.edu.cn/",
            username = "20260001",
            password = "S3cret-Pass!",
            gatewayHost = "10.0.0.10",
            gatewayPort = 19443,
            clientID = "android-0123456789abcdef0123456789abcdef",
            token = "token-abc",
            virtualIP = "10.200.0.5/32",
        )

        val saved = store.save(StoredTunnelSettings(config, rememberPassword = true, autoLogin = true))

        assertTrue(saved)
        assertEquals(1, storage.writes.size)
        val changes = storage.writes.single()
        assertEquals(
            setOf(
                "tunnel_webvpn_base_url",
                "tunnel_username",
                "tunnel_gateway_host",
                "tunnel_gateway_port",
                "tunnel_client_id",
                "tunnel_virtual_ip",
                "tunnel_nas_ip",
                "tunnel_mtu",
                "tunnel_routes",
                "tunnel_password_encrypted",
                "tunnel_token_encrypted",
                "tunnel_remember_password",
                "tunnel_auto_login",
            ),
            changes.keys,
        )
        assertTrue(changes.values.none { it?.contains("S3cret-Pass!") == true })
        assertTrue(changes.values.none { it?.contains("token-abc") == true })
        assertNull(changes["tunnel_nas_ip"])
        assertNull(changes["tunnel_mtu"])
        assertNull(changes["tunnel_routes"])
    }

    @Test
    fun noCachedPolicyReturnsNullAndDoesNotWrite() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())

        assertNull(store.loadPolicy())
        assertTrue(storage.writes.isEmpty())
    }

    @Test
    fun policyCacheRoundTripAndOverwrite() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val first = TunnelPolicy(
            version = 1,
            routes = listOf("10.0.1.0/24", "192.168.1.100/32"),
            dns = listOf("10.0.1.53"),
            mtu = 1400,
        )
        val second = TunnelPolicy(
            version = 2,
            routes = listOf("10.0.23.0/24"),
            dns = emptyList(),
            mtu = 1380,
        )

        assertTrue(store.savePolicy(first))
        assertEquals(first, store.loadPolicy())
        assertEquals(setOf("tunnel_policy_json"), storage.writes.single().keys)

        assertTrue(store.savePolicy(second))
        assertEquals(second, store.loadPolicy())
        assertEquals(2, storage.writes.size)
    }

    @Test
    fun legacyRoutingKeysAreNeverUsedAsPolicy() {
        val storage = InMemoryStorage()
        storage.values["tunnel_nas_ip"] = "192.168.1.100"
        storage.values["tunnel_mtu"] = "1400"
        storage.values["tunnel_routes"] = "192.168.1.100/32"
        val store = TunnelSettingsStore(storage, FakeCipher())

        assertNull(store.loadPolicy())
        assertEquals("192.168.1.100/32", storage.values["tunnel_routes"])
    }

    @Test
    fun corruptCachedPolicyIsDiscarded() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        storage.values["tunnel_policy_json"] = "{not-json"

        assertNull(store.loadPolicy())
        assertNull(storage.values["tunnel_policy_json"])
        assertEquals(setOf("tunnel_policy_json"), storage.writes.single().keys)

        storage.values["tunnel_policy_json"] =
            """{"version":1,"routes":["0.0.0.0/0"],"dns":[],"mtu":1400}"""
        assertNull(store.loadPolicy())
        assertNull(storage.values["tunnel_policy_json"])
    }

    @Test
    fun policySaveFailureReturnsFalse() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        storage.failWrites = true

        val saved = store.savePolicy(
            TunnelPolicy(version = 1, routes = listOf("10.0.1.0/24"), dns = emptyList(), mtu = 1400),
        )

        assertFalse(saved)
        assertNull(storage.values["tunnel_policy_json"])
    }

    @Test
    fun saveWithDeletionsStillUsesSingleWrite() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())

        val saved = store.save(
            StoredTunnelSettings(
                TunnelConfig(username = "20260001", password = "", token = ""),
                rememberPassword = false,
                autoLogin = true,
            ),
        )

        assertTrue(saved)
        assertEquals(1, storage.writes.size)
        val changes = storage.writes.single()
        assertTrue(changes.containsKey("tunnel_password_encrypted"))
        assertNull(changes["tunnel_password_encrypted"])
        assertNull(changes["tunnel_token_encrypted"])
        assertNull(storage.values["tunnel_password_encrypted"])
        assertNull(storage.values["tunnel_token_encrypted"])
    }

    @Test
    fun writeFailureReturnsFalseAndNeverStoresPlaintext() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val initial = TunnelConfig(username = "20260001", password = "old-secret", token = "old-token")
        assertTrue(store.save(StoredTunnelSettings(initial, rememberPassword = true, autoLogin = true)))
        val before = storage.values.toMap()

        storage.failWrites = true
        val saved = store.save(
            StoredTunnelSettings(
                initial.copy(password = "new-secret", token = "new-token"),
                rememberPassword = true,
                autoLogin = true,
            ),
        )

        assertFalse(saved)
        assertEquals(before, storage.values)
        assertEquals(2, storage.writes.size)
        assertTrue(storage.writes.last().values.none { it?.contains("new-secret") == true })
        assertTrue(storage.writes.last().values.none { it?.contains("new-token") == true })
    }

    @Test
    fun loadCleanupBatchesCorruptedSecretsAndDisabledPasswordIntoOneWrite() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        store.save(
            StoredTunnelSettings(
                TunnelConfig(username = "20260001", password = "secret", token = "token-abc"),
                rememberPassword = true,
                autoLogin = true,
            ),
        )
        storage.values["tunnel_remember_password"] = "false"
        storage.values["tunnel_password_encrypted"] = "stale-cipher"
        storage.values["tunnel_token_encrypted"] = "stale-token-cipher"
        storage.writes.clear()

        val loaded = store.load(defaults)

        assertEquals("", loaded.config.password)
        assertEquals("", loaded.config.token)
        assertFalse(loaded.rememberPassword)
        assertFalse(loaded.autoLogin)
        assertEquals(1, storage.writes.size)
        assertEquals(
            setOf("tunnel_password_encrypted", "tunnel_token_encrypted"),
            storage.writes.single().keys,
        )
        assertNull(storage.values["tunnel_password_encrypted"])
        assertNull(storage.values["tunnel_token_encrypted"])
    }

    @Test
    fun loadCleanupFailureStillReturnsWithoutCorruptedSecrets() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        storage.values["tunnel_remember_password"] = "false"
        storage.values["tunnel_password_encrypted"] = "stale-cipher"
        storage.failWrites = true

        val loaded = store.load(defaults)

        assertEquals("", loaded.config.password)
        assertFalse(loaded.rememberPassword)
        assertFalse(loaded.autoLogin)
        assertEquals(1, storage.writes.size)
        assertEquals("stale-cipher", storage.values["tunnel_password_encrypted"])
    }

    @Test
    fun loadWithoutCleanupDoesNotWrite() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())

        store.load(defaults)

        assertTrue(storage.writes.isEmpty())
    }

    @Test
    fun virtualIpRoundTripsNormalized() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        store.save(
            StoredTunnelSettings(
                TunnelConfig(virtualIP = "10.200.0.2"),
                rememberPassword = true,
                autoLogin = true,
            ),
        )

        assertEquals("10.200.0.2/32", store.load(defaults).config.virtualIP)
    }

    @Test
    fun legacySentinelVirtualIpIsDroppedSoUiShowsUnassigned() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        storage.values["tunnel_virtual_ip"] = "10.200.0.0/32"

        val loaded = store.load(defaults)

        assertEquals("", loaded.config.virtualIP)
        assertNull(storage.values["tunnel_virtual_ip"])
        assertEquals(
            setOf("tunnel_virtual_ip"),
            storage.writes.single().keys,
        )
    }

    @Test
    fun saveVirtualIpIgnoresUnusableValue() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())

        assertFalse(store.saveVirtualIp("10.200.0.0/32"))
        assertTrue(storage.writes.isEmpty())
        assertTrue(store.saveVirtualIp("10.200.0.7"))
        assertEquals("10.200.0.7/32", storage.values["tunnel_virtual_ip"])
    }

    @Test
    fun legacyIdentityIsReplacedAndClearsTokenVirtualIpAndPendingPairCode() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val validCode = "a".repeat(64)
        // Simulate an install from an older build that stored the short ID directly.
        storage.values["tunnel_client_id"] = "android-12345678"
        storage.values["tunnel_token_encrypted"] = FakeCipher().encrypt("old-token")!!
        storage.values["tunnel_virtual_ip"] = "10.200.0.9/32"
        storage.values["tunnel_pending_pair_code_encrypted"] = FakeCipher().encrypt(validCode)!!

        val loaded = store.load(TunnelConfig())

        assertTrue(loaded.identityUpgraded)
        assertEquals(32 + "android-".length, loaded.config.clientID.length)
        assertTrue(loaded.config.clientID.startsWith("android-"))
        assertTrue(loaded.config.clientID.substring(8).all { it in "0123456789abcdef" })
        assertEquals("", loaded.config.token)
        assertEquals("", loaded.config.virtualIP)
        assertNull(store.loadPendingPairCode())
        assertEquals(loaded.config.clientID, storage.values["tunnel_client_id"])
        assertNull(storage.values["tunnel_token_encrypted"])
    }

    @Test
    fun pendingPairCodeRoundTripsEncryptedAndIsClearedOnConsume() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val code = "0123456789abcdef".repeat(4)

        assertTrue(store.savePendingPairCode(code))
        assertEquals(code, store.loadPendingPairCode())
        assertTrue(storage.values.getValue("tunnel_pending_pair_code_encrypted").startsWith("enc:"))
        assertFalse(storage.values.values.any { it.contains(code) })

        assertTrue(store.savePendingPairCode(null))
        assertNull(store.loadPendingPairCode())
        assertNull(storage.values["tunnel_pending_pair_code_encrypted"])
    }

    @Test
    fun existingValidIdentityIsKept() {
        val storage = InMemoryStorage()
        val store = TunnelSettingsStore(storage, FakeCipher())
        val id = "android-fedcba9876543210fedcba9876543210"
        store.save(
            StoredTunnelSettings(
                TunnelConfig(clientID = id, token = "token-abc", virtualIP = "10.200.0.5/32"),
                rememberPassword = true,
                autoLogin = true,
            ),
        )

        val loaded = store.load(TunnelConfig())

        assertFalse(loaded.identityUpgraded)
        assertEquals(id, loaded.config.clientID)
        assertEquals("token-abc", loaded.config.token)
        assertEquals("10.200.0.5/32", loaded.config.virtualIP)
    }

    private class InMemoryStorage(
        var failWrites: Boolean = false,
    ) : SettingsStorage {
        val values = mutableMapOf<String, String>()
        val writes = mutableListOf<Map<String, String?>>()

        override fun getString(key: String): String? = values[key]

        override fun write(changes: Map<String, String?>): Boolean {
            writes += changes.toMap()
            if (failWrites) {
                return false
            }
            for ((key, value) in changes) {
                if (value == null) {
                    values.remove(key)
                } else {
                    values[key] = value
                }
            }
            return true
        }
    }

    private class FakeCipher(private val encryptionAvailable: Boolean = true) : SecretCipher {
        override fun encrypt(plainText: String): String? {
            if (!encryptionAvailable) {
                return null
            }
            val payload = Base64.getEncoder().encodeToString(plainText.toByteArray(Charsets.UTF_8))
            return "enc:$payload"
        }

        override fun decrypt(cipherText: String): String? {
            if (!cipherText.startsWith("enc:")) {
                return null
            }
            return try {
                String(
                    Base64.getDecoder().decode(cipherText.removePrefix("enc:")),
                    Charsets.UTF_8,
                )
            } catch (e: IllegalArgumentException) {
                null
            }
        }
    }
}
