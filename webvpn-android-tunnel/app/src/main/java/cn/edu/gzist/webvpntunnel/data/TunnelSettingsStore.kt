package cn.edu.gzist.webvpntunnel.data

import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Log
import cn.edu.gzist.webvpntunnel.tunnel.TunnelConfig
import cn.edu.gzist.webvpntunnel.tunnel.TunnelPolicy
import cn.edu.gzist.webvpntunnel.tunnel.TunnelPolicyException
import cn.edu.gzist.webvpntunnel.tunnel.isValidDeviceId
import cn.edu.gzist.webvpntunnel.tunnel.isValidPairCode
import cn.edu.gzist.webvpntunnel.tunnel.newDeviceId
import cn.edu.gzist.webvpntunnel.tunnel.normalizeVirtualIp
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

const val TUNNEL_PREFS_NAME = "tunnel_prefs"

private const val KEY_WEBVPN_BASE_URL = "tunnel_webvpn_base_url"
private const val KEY_USERNAME = "tunnel_username"
private const val KEY_PASSWORD_ENCRYPTED = "tunnel_password_encrypted"
private const val KEY_GATEWAY_HOST = "tunnel_gateway_host"
private const val KEY_GATEWAY_PORT = "tunnel_gateway_port"
private const val KEY_CLIENT_ID = "tunnel_client_id"
private const val KEY_TOKEN_ENCRYPTED = "tunnel_token_encrypted"
private const val KEY_PENDING_PAIR_CODE_ENCRYPTED = "tunnel_pending_pair_code_encrypted"
private const val KEY_VIRTUAL_IP = "tunnel_virtual_ip"
private const val KEY_NAS_IP = "tunnel_nas_ip"
private const val KEY_MTU = "tunnel_mtu"
private const val KEY_ROUTES = "tunnel_routes"
private const val KEY_POLICY_JSON = "tunnel_policy_json"
private const val KEY_REMEMBER_PASSWORD = "tunnel_remember_password"
private const val KEY_AUTO_LOGIN = "tunnel_auto_login"

// Legacy local routing defaults. They are never read as a policy; any stored
// value is discarded on load and save so an old install cannot keep routing
// through stale NAS/MTU/routes settings.
private val LEGACY_POLICY_KEYS = listOf(KEY_NAS_IP, KEY_MTU, KEY_ROUTES)

private const val KEYSTORE_PROVIDER = "AndroidKeyStore"
private const val CREDENTIAL_KEY_ALIAS = "wvtunnel_tunnel_credentials_v1"
private const val CIPHER_TRANSFORMATION = "AES/GCM/NoPadding"
private const val GCM_TAG_BITS = 128
private const val GCM_IV_SIZE_BYTES = 12
private const val LOG_TAG = "TunnelSettings"

interface SettingsStorage {
    fun getString(key: String): String?

    /**
     * 单次批量原子写入；value 为 null 表示删除，返回是否成功落盘。
     */
    fun write(changes: Map<String, String?>): Boolean
}

class SharedPreferencesSettingsStorage(private val prefs: SharedPreferences) : SettingsStorage {
    override fun getString(key: String): String? = prefs.getString(key, null)

    override fun write(changes: Map<String, String?>): Boolean {
        val editor = prefs.edit()
        for ((key, value) in changes) {
            if (value == null) {
                editor.remove(key)
            } else {
                editor.putString(key, value)
            }
        }
        return editor.commit()
    }
}

interface SecretCipher {
    fun encrypt(plainText: String): String?
    fun decrypt(cipherText: String): String?
}

class AndroidKeystoreCipher : SecretCipher {
    override fun encrypt(plainText: String): String? {
        return try {
            val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
            val cipherText = cipher.doFinal(plainText.toByteArray(Charsets.UTF_8))
            Base64.getEncoder().encodeToString(cipher.iv + cipherText)
        } catch (e: GeneralSecurityException) {
            Log.w(LOG_TAG, "credential encrypt failed", e)
            null
        } catch (e: IOException) {
            Log.w(LOG_TAG, "credential encrypt failed", e)
            null
        } catch (e: RuntimeException) {
            Log.w(LOG_TAG, "credential encrypt failed", e)
            null
        }
    }

    override fun decrypt(cipherText: String): String? {
        return try {
            val payload = Base64.getDecoder().decode(cipherText)
            if (payload.size <= GCM_IV_SIZE_BYTES) {
                Log.w(LOG_TAG, "credential decrypt failed: malformed payload")
                return null
            }
            val key = getExistingKey()
            if (key == null) {
                Log.w(LOG_TAG, "credential decrypt failed: key unavailable")
                return null
            }
            val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
            val iv = payload.copyOfRange(0, GCM_IV_SIZE_BYTES)
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(GCM_TAG_BITS, iv))
            val plainText = cipher.doFinal(payload, GCM_IV_SIZE_BYTES, payload.size - GCM_IV_SIZE_BYTES)
            String(plainText, Charsets.UTF_8)
        } catch (e: GeneralSecurityException) {
            Log.w(LOG_TAG, "credential decrypt failed", e)
            null
        } catch (e: IOException) {
            Log.w(LOG_TAG, "credential decrypt failed", e)
            null
        } catch (e: RuntimeException) {
            Log.w(LOG_TAG, "credential decrypt failed", e)
            null
        }
    }

    private fun getOrCreateKey(): SecretKey {
        val keyStore = KeyStore.getInstance(KEYSTORE_PROVIDER)
        keyStore.load(null)
        val existing = getEntryKey(keyStore)
        if (existing != null) {
            return existing
        }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE_PROVIDER)
        generator.init(
            KeyGenParameterSpec.Builder(
                CREDENTIAL_KEY_ALIAS,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return generator.generateKey()
    }

    private fun getExistingKey(): SecretKey? {
        val keyStore = KeyStore.getInstance(KEYSTORE_PROVIDER)
        keyStore.load(null)
        return getEntryKey(keyStore)
    }

    private fun getEntryKey(keyStore: KeyStore): SecretKey? {
        val entry = keyStore.getEntry(CREDENTIAL_KEY_ALIAS, null) as? KeyStore.SecretKeyEntry
        return entry?.secretKey
    }
}

data class StoredTunnelSettings(
    val config: TunnelConfig,
    val rememberPassword: Boolean,
    val autoLogin: Boolean,
    /** True when a legacy device ID was replaced and credentials were cleared. */
    val identityUpgraded: Boolean = false,
)

class TunnelSettingsStore(
    private val storage: SettingsStorage,
    private val cipher: SecretCipher,
) : TunnelPolicyCache {
    fun load(defaults: TunnelConfig): StoredTunnelSettings {
        val rememberPassword = readBoolean(KEY_REMEMBER_PASSWORD, defaultValue = true)
        val removals = linkedMapOf<String, String?>()
        val password = if (rememberPassword) {
            readSecret(KEY_PASSWORD_ENCRYPTED, defaults.password, removals)
        } else {
            removals[KEY_PASSWORD_ENCRYPTED] = null
            ""
        }

        // Device identity: `android-` + 32 lowercase hex characters. Installs
        // from older builds may still carry a short/legacy ID; replacing it
        // invalidates the old token, virtual IP and pending pairing code.
        val storedClientId = storage.getString(KEY_CLIENT_ID)?.trim()
        val legacyIdentity = !storedClientId.isNullOrEmpty() && !isValidDeviceId(storedClientId)
        val defaultCandidate = defaults.clientID.trim()
        val generateIdentity = storedClientId.isNullOrBlank() && !isValidDeviceId(defaultCandidate)
        val clientID = when {
            storedClientId.isNullOrBlank() -> {
                if (isValidDeviceId(defaultCandidate)) defaultCandidate else newDeviceId()
            }
            legacyIdentity -> newDeviceId()
            else -> storedClientId
        }
        if (generateIdentity || legacyIdentity) {
            removals[KEY_CLIENT_ID] = clientID
        }

        val virtualIP: String
        val token: String
        if (legacyIdentity) {
            virtualIP = ""
            token = ""
            removals[KEY_TOKEN_ENCRYPTED] = null
            removals[KEY_VIRTUAL_IP] = null
            removals[KEY_PENDING_PAIR_CODE_ENCRYPTED] = null
        } else {
            val storedVirtualIp = storage.getString(KEY_VIRTUAL_IP)
            virtualIP = storedVirtualIp?.let { normalizeVirtualIp(it) } ?: ""
            if (!storedVirtualIp.isNullOrBlank() && virtualIP.isEmpty()) {
                // Drop an unusable value (including the old build's hard-coded
                // 10.200.0.0/32 default from installs that were never approved).
                removals[KEY_VIRTUAL_IP] = null
            }
            token = readSecret(KEY_TOKEN_ENCRYPTED, defaults.token, removals)
        }
        val config = TunnelConfig(
            webvpnBaseUrl = readString(KEY_WEBVPN_BASE_URL, defaults.webvpnBaseUrl),
            username = readString(KEY_USERNAME, defaults.username),
            password = password,
            captcha = "",
            gatewayHost = readString(KEY_GATEWAY_HOST, defaults.gatewayHost),
            gatewayPort = readPositiveInt(KEY_GATEWAY_PORT, defaults.gatewayPort),
            clientID = clientID,
            token = token,
            virtualIP = virtualIP,
        )
        for (legacyKey in LEGACY_POLICY_KEYS) {
            if (storage.getString(legacyKey) != null) {
                removals[legacyKey] = null
            }
        }
        if (removals.isNotEmpty()) {
            // 损坏密文清理、设备 ID 生成/升级合并为一次原子写入。
            storage.write(removals)
        }
        val storedAutoLogin = readBoolean(KEY_AUTO_LOGIN, defaultValue = true)
        return StoredTunnelSettings(
            config = config,
            rememberPassword = rememberPassword,
            autoLogin = storedAutoLogin && rememberPassword,
            identityUpgraded = legacyIdentity,
        )
    }

    /** Pending pairing code, encrypted at rest, stable across retries/restarts. */
    fun loadPendingPairCode(): String? {
        val encrypted = storage.getString(KEY_PENDING_PAIR_CODE_ENCRYPTED) ?: return null
        val plain = cipher.decrypt(encrypted)
        if (plain == null || !isValidPairCode(plain)) {
            storage.write(mapOf(KEY_PENDING_PAIR_CODE_ENCRYPTED to null))
            return null
        }
        return plain
    }

    /** Saves or clears (null) the pending pairing code. */
    fun savePendingPairCode(pairCode: String?): Boolean {
        if (pairCode == null) {
            return storage.write(mapOf(KEY_PENDING_PAIR_CODE_ENCRYPTED to null))
        }
        if (!isValidPairCode(pairCode)) return false
        val encrypted = cipher.encrypt(pairCode) ?: return false
        return storage.write(mapOf(KEY_PENDING_PAIR_CODE_ENCRYPTED to encrypted))
    }

    fun save(settings: StoredTunnelSettings): Boolean {
        val config = settings.config
        val changes = linkedMapOf<String, String?>()
        changes[KEY_WEBVPN_BASE_URL] = config.webvpnBaseUrl
        changes[KEY_USERNAME] = config.username
        changes[KEY_GATEWAY_HOST] = config.gatewayHost
        changes[KEY_GATEWAY_PORT] = config.gatewayPort.toString()
        changes[KEY_CLIENT_ID] = config.clientID.takeIf(::isValidDeviceId) ?: newDeviceId()
        changes[KEY_VIRTUAL_IP] = config.virtualIP
        for (legacyKey in LEGACY_POLICY_KEYS) {
            changes[legacyKey] = null
        }
        var encryptFailed = false
        if (settings.rememberPassword && config.password.isNotEmpty()) {
            val encrypted = cipher.encrypt(config.password)
            if (encrypted != null) {
                changes[KEY_PASSWORD_ENCRYPTED] = encrypted
            } else {
                // Keep existing ciphertext instead of silently wiping saved credentials
                // on a transient Keystore failure.
                encryptFailed = true
            }
        } else {
            changes[KEY_PASSWORD_ENCRYPTED] = null
        }
        if (config.token.isNotEmpty()) {
            val encrypted = cipher.encrypt(config.token)
            if (encrypted != null) {
                changes[KEY_TOKEN_ENCRYPTED] = encrypted
            } else {
                encryptFailed = true
            }
        } else {
            changes[KEY_TOKEN_ENCRYPTED] = null
        }
        changes[KEY_REMEMBER_PASSWORD] = settings.rememberPassword.toString()
        changes[KEY_AUTO_LOGIN] = (settings.autoLogin && settings.rememberPassword).toString()
        val persisted = storage.write(changes)
        return persisted && !encryptFailed
    }

    override fun loadPolicy(): TunnelPolicy? {
        val stored = storage.getString(KEY_POLICY_JSON) ?: return null
        return try {
            TunnelPolicy.parseJson(stored)
        } catch (_: TunnelPolicyException) {
            // Corrupt or outdated cache: drop it instead of inventing defaults.
            storage.write(mapOf(KEY_POLICY_JSON to null))
            null
        }
    }

    override fun savePolicy(policy: TunnelPolicy): Boolean =
        storage.write(mapOf(KEY_POLICY_JSON to policy.toJson()))

    override fun saveVirtualIp(virtualIp: String): Boolean {
        val normalized = normalizeVirtualIp(virtualIp) ?: return false
        return storage.write(mapOf(KEY_VIRTUAL_IP to normalized))
    }

    private fun readString(key: String, defaultValue: String): String =
        storage.getString(key) ?: defaultValue

    private fun readBoolean(key: String, defaultValue: Boolean): Boolean =
        storage.getString(key)?.toBooleanStrictOrNull() ?: defaultValue

    private fun readPositiveInt(key: String, defaultValue: Int): Int =
        storage.getString(key)?.toIntOrNull()?.takeIf { it > 0 } ?: defaultValue

    private fun readSecret(
        key: String,
        defaultValue: String,
        removals: MutableMap<String, String?>,
    ): String {
        val encrypted = storage.getString(key) ?: return defaultValue
        val plainText = cipher.decrypt(encrypted)
        if (plainText == null) {
            // 密文损坏或密钥不可用时丢弃，避免反复解密失败阻塞启动。
            removals[key] = null
            return ""
        }
        return plainText
    }
}

fun shouldAutoLogin(settings: StoredTunnelSettings, freshLaunch: Boolean): Boolean =
    freshLaunch &&
        settings.autoLogin &&
        settings.rememberPassword &&
        settings.config.username.isNotBlank() &&
        settings.config.password.isNotBlank()
