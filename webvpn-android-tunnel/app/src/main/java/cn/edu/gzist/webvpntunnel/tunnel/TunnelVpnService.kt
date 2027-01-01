package cn.edu.gzist.webvpntunnel.tunnel

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.util.Log
import cn.edu.gzist.webvpntunnel.MainActivity
import cn.edu.gzist.webvpntunnel.R
import cn.edu.gzist.webvpntunnel.data.AndroidKeystoreCipher
import cn.edu.gzist.webvpntunnel.data.SharedPreferencesSettingsStorage
import cn.edu.gzist.webvpntunnel.data.TUNNEL_PREFS_NAME
import cn.edu.gzist.webvpntunnel.data.TunnelSettingsStore
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

enum class TunnelServiceState { IDLE, CONNECTING, CONNECTED, STOPPED, ERROR }

class TunnelVpnService : VpnService() {
    companion object {
        private const val TAG = "TunnelVpnService"
        private const val NOTIFICATION_CHANNEL_ID = "wvtun_vpn_channel"
        private const val NOTIFICATION_ID = 1001
        private const val MAX_AUTO_RELOGIN = 2
        private const val RELOGIN_STABLE_MS = 5 * 60 * 1000L
        const val ACTION_START = "cn.edu.gzist.webvpntunnel.START"
        const val ACTION_STOP = "cn.edu.gzist.webvpntunnel.STOP"

        private val pendingConfigRef = AtomicReference<TunnelConfig?>(null)
        fun setPendingConfig(cfg: TunnelConfig?) {
            pendingConfigRef.set(cfg)
        }

        private val _status = MutableStateFlow("未运行")
        val status: StateFlow<String> = _status
        private val _state = MutableStateFlow(TunnelServiceState.IDLE)
        val state: StateFlow<TunnelServiceState> = _state
        private val _policy = MutableStateFlow<TunnelPolicy?>(null)
        val policy: StateFlow<TunnelPolicy?> = _policy
        private val _virtualIp = MutableStateFlow<String?>(null)
        val virtualIp: StateFlow<String?> = _virtualIp

        fun updateStatus(text: String, serviceState: TunnelServiceState = _state.value) {
            _state.value = serviceState
            _status.value = text
        }
        fun updatePolicy(policy: TunnelPolicy?) { _policy.value = policy }
        fun updateVirtualIp(virtualIp: String?) { _virtualIp.value = virtualIp }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    // Single owner of tunnel job replacement. Service-scoped housekeeping
    // (stopForeground/stopSelf) is only ever done on the main thread after
    // checking that no newer generation is running.
    private val coordinator = TunnelJobCoordinator()
    private val mainHandler = Handler(Looper.getMainLooper())

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START -> {
                val cfg = pendingConfigRef.getAndSet(null)
                // Always enter foreground before deciding to stop, because
                // MainActivity uses startForegroundService on Android 8+.
                promoteToForeground(if (cfg != null) "正在登录 WebVPN…" else "正在停止…")
                if (cfg != null) {
                    startTunnel(cfg)
                } else {
                    stopTunnel()
                }
            }
            ACTION_STOP -> stopTunnel()
            else -> if (!coordinator.isRunning()) {
                stopForegroundCompat()
                stopSelf()
            }
        }
        return START_NOT_STICKY
    }

    private fun promoteToForeground(text: String) {
        ensureNotificationChannel()
        val notification = buildNotification(text)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun startTunnel(cfg: TunnelConfig) {
        coordinator.start(
            scope = scope,
            onCurrentFinished = {
                // A superseded job never reaches this callback; only the
                // current generation may finish the service.
                mainHandler.post { finishIfNoTunnelRunning() }
            },
        ) { _ ->
            runTunnel(cfg)
        }
    }

    private fun finishIfNoTunnelRunning() {
        if (coordinator.isRunning()) return
        stopForegroundCompat()
        stopSelf()
    }

    private suspend fun runTunnel(cfg: TunnelConfig) {
        val policyCache = TunnelSettingsStore(
            SharedPreferencesSettingsStorage(getSharedPreferences(TUNNEL_PREFS_NAME, MODE_PRIVATE)),
            AndroidKeystoreCipher(),
        )
        var reloginAttempts = 0
        while (true) {
            var fd: ParcelFileDescriptor? = null
            var engineOwnsFd = false
            try {
                if (cfg.webvpnBaseUrl.isBlank() || cfg.gatewayHost.isBlank() || cfg.clientID.isBlank() || cfg.token.isBlank()) {
                    throw IllegalArgumentException("配置不完整，请先完成 WebVPN 登录、网关设置与路由器审批")
                }
                updateStatus("正在登录 WebVPN", TunnelServiceState.CONNECTING)
                val prepared = TunnelPreparer.prepare(cfg, policyCache) { msg ->
                    updateStatus(msg, TunnelServiceState.CONNECTING)
                    updateNotification(msg)
                }
                updatePolicy(prepared.policy)
                updateVirtualIp(prepared.virtualIP)
                updateStatus("正在建立 VPN", TunnelServiceState.CONNECTING)
                fd = establish(prepared)
                val warning = prepared.policyWarning
                val runningText = if (warning != null) {
                    Log.w(TAG, warning)
                    "隧道运行中 · $warning"
                } else {
                    "隧道运行中"
                }
                updateStatus(runningText, TunnelServiceState.CONNECTED)
                updateNotification("已连接 · ${prepared.virtualIP.substringBefore('/')}")
                engineOwnsFd = true
                val engineStartedAt = SystemClock.elapsedRealtime()
                try {
                    TunnelEngine.run(prepared, fd)
                    return
                } catch (e: WebVpnSessionExpiredException) {
                    // WebVPN sessions expire after a long idle/running period.
                    // Close and rebuild the TUN after a fresh WebVPN login;
                    // the token and virtual IP stay with the same router client.
                    if (SystemClock.elapsedRealtime() - engineStartedAt >= RELOGIN_STABLE_MS) {
                        reloginAttempts = 0
                    }
                    reloginAttempts++
                    if (reloginAttempts > MAX_AUTO_RELOGIN) {
                        throw IllegalStateException(
                            "WebVPN 会话已过期，自动重新登录多次仍未恢复，请打开应用重新登录",
                            e,
                        )
                    }
                    Log.w(TAG, "WebVPN 会话已过期，开始自动重新登录（第 $reloginAttempts 次）")
                    updateStatus("WebVPN 会话已过期，正在重新登录…", TunnelServiceState.CONNECTING)
                    updateNotification("WebVPN 会话已过期，正在重新登录…")
                }
            } catch (e: CancellationException) {
                updateStatus("已停止", TunnelServiceState.STOPPED)
                throw e
            } catch (e: Exception) {
                updateStatus("错误: ${e.message ?: e}", TunnelServiceState.ERROR)
                return
            } finally {
                if (!engineOwnsFd) {
                    try {
                        fd?.close()
                    } catch (_: Exception) {
                    }
                }
            }
        }
    }

    private fun establish(prepared: PreparedTunnel): ParcelFileDescriptor {
        val builder = Builder()
        builder.setSession("CatMash WebVPN Tunnel")
        val launchIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        builder.setConfigureIntent(launchIntent)
        val vip = normalizeVirtualIp(prepared.virtualIP)?.substringBefore('/')
            ?: throw IllegalStateException("尚未分配虚拟 IP，无法建立隧道")
        builder.addAddress(vip, 32)
        val policy = prepared.policy
        for (route in policy.routes) {
            val slash = route.indexOf('/')
            val net = if (slash > 0) route.substring(0, slash) else route
            val prefix = if (slash > 0) {
                route.substring(slash + 1).toIntOrNull()
                    ?: throw IllegalStateException("隧道策略包含非法路由：$route")
            } else {
                throw IllegalStateException("隧道策略包含非法路由：$route")
            }
            builder.addRoute(net, prefix)
        }
        builder.setMtu(policy.mtu)
        for (server in policy.dns) {
            builder.addDnsServer(server)
        }
        // Keep the WebVPN/campus app traffic off the tunnel to avoid routing loops.
        try {
            builder.addDisallowedApplication(packageName)
        } catch (_: PackageManager.NameNotFoundException) {
            // The app is always installed here; ignore defensively.
        }
        return builder.establish() ?: throw IllegalStateException("VPN 建立失败（可能被系统拒绝）")
    }

    private fun stopTunnel() {
        coordinator.cancelCurrent()
        updateVirtualIp(null)
        updateStatus("已停止", TunnelServiceState.STOPPED)
        stopForegroundCompat()
        stopSelf()
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val manager = getSystemService(NotificationManager::class.java) ?: return
        val channel = NotificationChannel(
            NOTIFICATION_CHANNEL_ID,
            "CatMash 隧道状态",
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = "显示 WebVPN 安全隧道连接状态"
            setShowBadge(false)
        }
        manager.createNotificationChannel(channel)
    }

    private fun buildNotification(text: String): Notification {
        val intent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Notification.Builder(this, NOTIFICATION_CHANNEL_ID)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(this)
        }
        return builder
            .setSmallIcon(R.drawable.ic_shield_check)
            .setContentTitle("CatMash 校园安全隧道")
            .setContentText(text)
            .setContentIntent(intent)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .build()
    }

    private fun updateNotification(text: String) {
        val manager = getSystemService(NotificationManager::class.java) ?: return
        runCatching { manager.notify(NOTIFICATION_ID, buildNotification(text)) }
    }

    private fun stopForegroundCompat() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            @Suppress("DEPRECATION")
            stopForeground(true)
        }
    }

    override fun onDestroy() {
        coordinator.cancelCurrent()
        scope.cancel()
        stopForegroundCompat()
        super.onDestroy()
        updateVirtualIp(null)
        if (_state.value != TunnelServiceState.ERROR) {
            updateStatus("已停止", TunnelServiceState.STOPPED)
        }
    }
}
