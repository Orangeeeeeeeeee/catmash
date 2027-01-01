package cn.edu.gzist.webvpntunnel

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.ContextCompat
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.lifecycleScope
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
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    private var pendingConfig: TunnelConfig? = null
    private lateinit var settingsStore: TunnelSettingsStore
    private var persistJob: Job? = null

    // Single-threaded, process-wide persistence queue: every save (settings,
    // pending pairing code) runs on Dispatchers.IO in submission order, so the
    // main thread never blocks on commit()/Keystore.
    private val persistScope = CoroutineScope(SupervisorJob() + persistDispatcher)

    private var configState by mutableStateOf(TunnelConfig())
    private var cachedPolicyState by mutableStateOf<TunnelPolicy?>(null)
    private var rememberPasswordState by mutableStateOf(true)
    private var autoLoginState by mutableStateOf(true)
    private var pendingPairCodeState by mutableStateOf<String?>(null)
    private var identityNoticeState by mutableStateOf<String?>(null)

    private val vpnPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { result ->
        val cfg = pendingConfig
        if (result.resultCode == Activity.RESULT_OK && cfg != null) {
            startTunnelService(cfg)
        } else if (cfg != null) {
            pendingConfig = null
            Toast.makeText(applicationContext, "未授予 VPN 权限，无法建立隧道", Toast.LENGTH_SHORT).show()
        }
    }

    private val notificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { granted ->
        // The tunnel still works without notifications; explain and continue.
        if (!granted && pendingConfig != null) {
            Toast.makeText(
                applicationContext,
                "未授予通知权限：隧道仍可连接，但无法在通知栏查看状态或快速断开",
                Toast.LENGTH_LONG,
            ).show()
        }
        continueConnectOncePermissionsReady()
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
            gatewayHost = BuildConfig.DEFAULT_GATEWAY_HOST,
            clientID = "",
            token = "",
        )
        settingsStore = TunnelSettingsStore(
            SharedPreferencesSettingsStorage(
                getSharedPreferences(TUNNEL_PREFS_NAME, MODE_PRIVATE),
            ),
            AndroidKeystoreCipher(),
        )
        val saved = settingsStore.load(defaults)
        pendingPairCodeState = settingsStore.loadPendingPairCode()
        identityNoticeState = if (saved.identityUpgraded) {
            "设备 ID 已升级为 128 位随机标识，旧的配对令牌、虚拟 IP 和待审批配对码已清除，请重新在路由器上配对。"
        } else {
            null
        }
        val tunnelViewModel = ViewModelProvider(this)[TunnelViewModel::class.java]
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
                        if (it.token.isNotBlank() && identityNoticeState != null) {
                            identityNoticeState = null
                        }
                        schedulePersist()
                    },
                    onStart = { cfg ->
                        persistNow()
                        requestNotificationPermissionOrContinue(cfg)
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
                    identityNotice = identityNoticeState,
                    pendingPairCode = pendingPairCodeState,
                    onPendingPairCodeChange = { code ->
                        if (pendingPairCodeState != code) {
                            pendingPairCodeState = code
                            savePendingPairCode(code)
                        }
                    },
                    onPendingPairCodeConsumed = {
                        if (pendingPairCodeState != null) {
                            pendingPairCodeState = null
                            savePendingPairCode(null)
                        }
                    },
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
        // Final write is queued on the IO persistence thread; onStop returns
        // without waiting for commit().
        persistNow()
        super.onStop()
    }

    override fun onDestroy() {
        persistJob?.cancel()
        persistJob = null
        super.onDestroy()
    }

    private fun requestNotificationPermissionOrContinue(cfg: TunnelConfig) {
        pendingConfig = cfg
        val needsNotificationPermission = Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) !=
            PackageManager.PERMISSION_GRANTED
        if (needsNotificationPermission) {
            notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            continueConnectOncePermissionsReady()
        }
    }

    private fun continueConnectOncePermissionsReady() {
        val cfg = pendingConfig ?: return
        val intent = VpnService.prepare(this)
        if (intent != null) {
            vpnPermissionLauncher.launch(intent)
        } else {
            startTunnelService(cfg)
        }
    }

    private fun startTunnelService(cfg: TunnelConfig) {
        pendingConfig = null
        TunnelVpnService.setPendingConfig(cfg)
        ContextCompat.startForegroundService(
            this,
            Intent(this, TunnelVpnService::class.java).apply {
                action = TunnelVpnService.ACTION_START
            },
        )
    }

    private fun currentSettings(): StoredTunnelSettings = StoredTunnelSettings(
        config = configState,
        rememberPassword = rememberPasswordState,
        autoLogin = autoLoginState,
    )

    private fun persistNow() {
        persistJob?.cancel()
        persistJob = null
        val snapshot = currentSettings()
        val generation = persistGeneration.incrementAndGet()
        persistScope.launch {
            val saved = synchronized(persistLock) {
                if (generation == persistGeneration.get()) {
                    settingsStore.save(snapshot)
                } else {
                    true
                }
            }
            if (!saved) showSaveFailure()
        }
    }

    private fun schedulePersist() {
        persistJob?.cancel()
        val generation = persistGeneration.incrementAndGet()
        persistJob = lifecycleScope.launch {
            delay(PERSIST_DEBOUNCE_MS)
            val snapshot = currentSettings()
            persistScope.launch {
                val saved = synchronized(persistLock) {
                    if (generation == persistGeneration.get()) {
                        settingsStore.save(snapshot)
                    } else {
                        true
                    }
                }
                if (!saved) showSaveFailure()
            }
        }
    }

    private fun savePendingPairCode(pairCode: String?) {
        persistScope.launch {
            settingsStore.savePendingPairCode(pairCode)
        }
    }

    private fun showSaveFailure() {
        runOnUiThread {
            Toast.makeText(applicationContext, "保存设置失败，请检查存储空间", Toast.LENGTH_SHORT).show()
        }
    }

    private companion object {
        const val PERSIST_DEBOUNCE_MS = 300L
        val persistDispatcher = Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "tunnel-persist").apply { isDaemon = true }
        }.asCoroutineDispatcher()
        val persistLock = Any()
        val persistGeneration = AtomicLong(0L)
    }
}
