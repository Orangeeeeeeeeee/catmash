package cn.edu.gzist.webvpntunnel

import android.app.Activity
import android.content.Intent
import android.net.VpnService
import android.os.Bundle
import android.provider.Settings
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.lifecycleScope
import androidx.core.content.ContextCompat
import cn.edu.gzist.webvpntunnel.data.AndroidKeystoreCipher
import cn.edu.gzist.webvpntunnel.data.SharedPreferencesSettingsStorage
import cn.edu.gzist.webvpntunnel.data.StoredTunnelSettings
import cn.edu.gzist.webvpntunnel.data.TUNNEL_PREFS_NAME
import cn.edu.gzist.webvpntunnel.data.TunnelSettingsStore
import cn.edu.gzist.webvpntunnel.data.shouldAutoLogin
import cn.edu.gzist.webvpntunnel.tunnel.TunnelConfig
import cn.edu.gzist.webvpntunnel.tunnel.TunnelPolicy
import cn.edu.gzist.webvpntunnel.tunnel.TunnelVpnService
import cn.edu.gzist.webvpntunnel.tunnel.normalizeVirtualIp
import cn.edu.gzist.webvpntunnel.ui.TunnelScreen
import cn.edu.gzist.webvpntunnel.ui.TunnelViewModel
import cn.edu.gzist.webvpntunnel.ui.theme.TunnelTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {
    private var pendingConfig: TunnelConfig? = null
    private lateinit var settingsStore: TunnelSettingsStore
    private var persistJob: Job? = null
    private val persistLock = Any()

    @Volatile
    private var persistGeneration = 0L

    private var configState by mutableStateOf(TunnelConfig())
    private var cachedPolicyState by mutableStateOf<TunnelPolicy?>(null)
    private var rememberPasswordState by mutableStateOf(true)
    private var autoLoginState by mutableStateOf(true)

    private val vpnPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK) {
            pendingConfig?.let { cfg ->
                TunnelVpnService.setPendingConfig(cfg)
                ContextCompat.startForegroundService(
                    this,
                    Intent(this, TunnelVpnService::class.java).apply {
                        action = TunnelVpnService.ACTION_START
                    },
                )
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.light(
                android.graphics.Color.TRANSPARENT,
                android.graphics.Color.TRANSPARENT,
            ),
            navigationBarStyle = SystemBarStyle.light(
                android.graphics.Color.TRANSPARENT,
                android.graphics.Color.TRANSPARENT,
            ),
        )
        val defaults = TunnelConfig(
            username = "",
            password = "",
            gatewayHost = "10.0.0.10",
            clientID = currentDeviceId(),
            token = "",
        )
        settingsStore = TunnelSettingsStore(
            SharedPreferencesSettingsStorage(
                getSharedPreferences(TUNNEL_PREFS_NAME, MODE_PRIVATE),
            ),
            AndroidKeystoreCipher(),
        )
        val saved = settingsStore.load(defaults)
        val tunnelViewModel = ViewModelProvider(this)[TunnelViewModel::class.java]
        // ref: reviewer.done.md L2-1 —— 新 ViewModel 实例按冷启动初始化；旋转复用实例不会重复触发
        tunnelViewModel.initializeAutoLoginPending(shouldAutoLogin(saved, freshLaunch = true))
        configState = saved.config
        cachedPolicyState = settingsStore.loadPolicy()
        rememberPasswordState = saved.rememberPassword
        autoLoginState = saved.autoLogin
        setContent {
            val autoLoginPending by tunnelViewModel.autoLoginPending.collectAsState()
            val servicePolicy by TunnelVpnService.policy.collectAsState()
            val serviceVirtualIp by TunnelVpnService.virtualIp.collectAsState()
            // The router-issued address is read-only for the user; whenever
            // the service resolves a new one, mirror it into the form and
            // persist it as the "last issued" fallback.
            LaunchedEffect(serviceVirtualIp) {
                val normalized = serviceVirtualIp?.let { normalizeVirtualIp(it) } ?: return@LaunchedEffect
                if (configState.virtualIP != normalized) {
                    configState = configState.copy(virtualIP = normalized)
                    schedulePersist()
                }
            }
            TunnelTheme {
                TunnelScreen(
                    config = configState,
                    onConfigChange = {
                        configState = it
                        schedulePersist()
                    },
                    onStart = { cfg ->
                        persistNow()
                        pendingConfig = cfg
                        val intent = VpnService.prepare(this)
                        if (intent != null) {
                            vpnPermissionLauncher.launch(intent)
                        } else {
                            TunnelVpnService.setPendingConfig(cfg)
                            ContextCompat.startForegroundService(
                                this,
                                Intent(this, TunnelVpnService::class.java).apply {
                                    action = TunnelVpnService.ACTION_START
                                },
                            )
                        }
                    },
                    onStop = {
                        startService(Intent(this, TunnelVpnService::class.java).apply {
                            action = TunnelVpnService.ACTION_STOP
                        })
                    },
                    rememberPassword = rememberPasswordState,
                    autoLogin = autoLoginState,
                    onRememberPasswordChange = { enabled ->
                        rememberPasswordState = enabled
                        if (!enabled) {
                            autoLoginState = false
                        }
                        persistNow()
                    },
                    onAutoLoginChange = { enabled ->
                        autoLoginState = enabled
                        if (enabled) {
                            rememberPasswordState = true
                        }
                        persistNow()
                    },
                    autoLoginPending = autoLoginPending,
                    onAutoLoginConsumed = { tunnelViewModel.settleAutoLogin() },
                    cachedPolicy = servicePolicy ?: cachedPolicyState,
                )
            }
        }
    }

    override fun onResume() {
        super.onResume()
        // Refresh the read-only display of the last router-pushed policy
        // (the tunnel service updates it when a connection is prepared).
        cachedPolicyState = settingsStore.loadPolicy()
    }

    override fun onStop() {
        persistNow()
        super.onStop()
    }

    override fun onDestroy() {
        persistJob?.cancel()
        persistJob = null
        super.onDestroy()
    }

    private fun currentDeviceId(): String =
        "android-" + Settings.Secure.getString(
            contentResolver,
            Settings.Secure.ANDROID_ID,
        ).orEmpty().take(8).ifBlank { "device" }

    private fun currentSettings(): StoredTunnelSettings = StoredTunnelSettings(
        config = configState,
        rememberPassword = rememberPasswordState,
        autoLogin = autoLoginState,
    )

    private fun persistNow() {
        persistJob?.cancel()
        persistJob = null
        val snapshot = currentSettings()
        val generation = ++persistGeneration
        val saved = synchronized(persistLock) {
            if (generation == persistGeneration) {
                settingsStore.save(snapshot)
            } else {
                true
            }
        }
        if (!saved) {
            showSaveFailure()
        }
    }

    private fun schedulePersist() {
        persistJob?.cancel()
        val generation = ++persistGeneration
        persistJob = lifecycleScope.launch {
            delay(PERSIST_DEBOUNCE_MS)
            val snapshot = currentSettings()
            val saved = withContext(Dispatchers.IO) {
                synchronized(persistLock) {
                    if (generation == persistGeneration) {
                        settingsStore.save(snapshot)
                    } else {
                        true
                    }
                }
            }
            // withContext 已回到主线程，确保 Toast 不在 IO 线程调用。
            if (!saved) {
                showSaveFailure()
            }
        }
    }

    // ref: reviewer.done.md L2-2 —— 保存失败给用户非敏感提示，不记录或展示任何凭据
    private fun showSaveFailure() {
        runOnUiThread {
            Toast.makeText(applicationContext, "保存设置失败，请检查存储空间", Toast.LENGTH_SHORT).show()
        }
    }

    private companion object {
        const val PERSIST_DEBOUNCE_MS = 300L
    }
}
