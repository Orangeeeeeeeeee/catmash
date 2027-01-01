package cn.edu.gzist.webvpntunnel.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Image
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import cn.edu.gzist.webvpntunnel.R
import cn.edu.gzist.webvpntunnel.data.LoginResponse
import cn.edu.gzist.webvpntunnel.tunnel.PairPollBackoff
import cn.edu.gzist.webvpntunnel.tunnel.TokenVerifyResult
import cn.edu.gzist.webvpntunnel.tunnel.TunnelConfig
import cn.edu.gzist.webvpntunnel.tunnel.TunnelPolicy
import cn.edu.gzist.webvpntunnel.tunnel.TunnelServiceState
import cn.edu.gzist.webvpntunnel.tunnel.TunnelVpnService
import cn.edu.gzist.webvpntunnel.tunnel.WebVpnGatewaySession
import cn.edu.gzist.webvpntunnel.tunnel.newPairCode
import cn.edu.gzist.webvpntunnel.tunnel.displayVirtualIp
import cn.edu.gzist.webvpntunnel.tunnel.normalizeVirtualIp
import cn.edu.gzist.webvpntunnel.tunnel.pairHint as derivePairHint
import cn.edu.gzist.webvpntunnel.tunnel.resolvePendingPairCode
import cn.edu.gzist.webvpntunnel.ui.theme.TunnelPalette
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val ContentMaxWidth = 760

private const val PageHome = "home"
private const val PageSettings = "settings"
private const val PageLogin = "login"
private const val PageGateway = "gateway"
private const val PagePolicy = "policy"
private const val PageHelp = "help"
private const val PageAbout = "about"

private fun parentPage(page: String): String = when (page) {
    PageHome, PageSettings -> PageHome
    else -> PageSettings
}

private val CAPTCHA_ERROR_CODES = setOf(
    "INVALID_ACCOUNT",
    "CAPTCHA_FAILED",
    "TOO_MANY_ATTEMPTS",
    "IP_FORBIDDEN",
)

private fun loginErrorMessage(response: LoginResponse): String {
    val base = response.message.orEmpty()
    return when (response.error) {
        "NEED_CONFIRM" -> base.ifBlank { "该账号已在其他设备登录，自动确认失败" }
        "NEED_TWO_STEP", "NEED_TWO_STEP_TOTP" -> "该账号启用了两步验证，请先在浏览器完成验证后重试"
        "WECHAT_BINDING" -> "该账号需要微信绑定，请先在浏览器完成绑定后重试"
        "WEEK_PASSWORD_FORBID" -> base.ifBlank { "弱密码禁止登录，请修改密码后重试" }
        "WEEK_PASSWORD_CHECK" -> base.ifBlank { "请先修改弱密码后再登录" }
        "TOO_MANY_ATTEMPTS", "IP_FORBIDDEN" -> listOf(base, "请稍后再试")
            .filter { it.isNotBlank() }
            .joinToString("；")
        "INVALID_ACCOUNT", "CAPTCHA_FAILED" -> listOf(base, "请刷新验证码后重试")
            .filter { it.isNotBlank() }
            .joinToString("；")
        else -> base.ifBlank { response.error?.takeIf { it.isNotBlank() } ?: "WebVPN 登录失败" }
    }
}

private data class TunnelStatusVisual(
    val color: Color,
    val softColor: Color,
    val title: String,
    val detail: String,
    val pill: String,
)

internal enum class PairingStepStatus { Idle, Loading, Ok, Failed }

private fun tunnelStatusVisual(
    status: String,
    connected: Boolean,
    failed: Boolean,
    connecting: Boolean,
): TunnelStatusVisual {
    val color = when {
        connected -> TunnelPalette.Success
        failed -> TunnelPalette.Danger
        connecting -> TunnelPalette.Accent
        else -> TunnelPalette.TextSecondary
    }
    val softColor = when {
        connected -> TunnelPalette.SuccessSoft
        failed -> TunnelPalette.DangerSoft
        connecting -> TunnelPalette.AccentSoft
        else -> TunnelPalette.SurfaceMuted
    }
    val title = if (connected) "已连接" else "未连接"
    val detail = when {
        connected -> {
            val note = status.substringAfter("·", "").trim()
            note.ifEmpty { "加密通道运行中，仅将路由器策略指定的路由转发到内网。" }
        }
        failed -> status.removePrefix("错误:").trim()
            .ifBlank { "连接失败，请检查账号、网络或网关审批状态。" }
        connecting -> status
        status == "已停止" -> "重新启动后会再次登录 WebVPN 并建立安全隧道。"
        else -> "在设置中完成 WebVPN 登录与路由器审批后，即可建立安全隧道。"
    }
    val pill = when {
        connected -> "在线"
        failed -> "失败"
        connecting -> "连接中"
        status == "已停止" -> "已停止"
        else -> "未启动"
    }
    return TunnelStatusVisual(color, softColor, title, detail, pill)
}

@Composable
fun TunnelScreen(
    config: TunnelConfig,
    onConfigChange: (TunnelConfig) -> Unit,
    onStart: (TunnelConfig) -> Unit,
    onStop: () -> Unit,
    rememberPassword: Boolean = true,
    autoLogin: Boolean = true,
    onRememberPasswordChange: (Boolean) -> Unit = {},
    onAutoLoginChange: (Boolean) -> Unit = {},
    autoLoginPending: Boolean = false,
    // Consumed only when the automatic login flow actually finishes or fails;
    // a cancelled flow keeps the pending flag so the next Composition retries.
    onAutoLoginConsumed: () -> Unit = {},
    cachedPolicy: TunnelPolicy? = null,
    identityNotice: String? = null,
    pendingPairCode: String? = null,
    onPendingPairCodeChange: (String) -> Unit = {},
    onPendingPairCodeConsumed: () -> Unit = {},
) {
    val status by TunnelVpnService.status.collectAsState()
    val serviceState by TunnelVpnService.state.collectAsState()
    val scope = rememberCoroutineScope()
    val clipboard = LocalClipboardManager.current
    val pairing = remember { PairingState() }

    var page by rememberSaveable { mutableStateOf(PageHome) }
    var passwordVisible by remember { mutableStateOf(false) }
    var deviceIdCopied by remember { mutableStateOf(false) }

    val connected = serviceState == TunnelServiceState.CONNECTED
    val failed = serviceState == TunnelServiceState.ERROR
    val connecting = serviceState == TunnelServiceState.CONNECTING
    val statusVisual = tunnelStatusVisual(status, connected, failed, connecting)
    val tokenReady = config.token.isNotBlank()

    fun checkPairing(override: TunnelConfig? = null) {
        pairing.startCheckPairing(
            config = override ?: config,
            connected = connected,
            connecting = connecting,
            scope = scope,
            onConfigChange = onConfigChange,
            onSettled = onAutoLoginConsumed,
            pendingPairCode = pendingPairCode,
            onPairCodeChange = onPendingPairCodeChange,
            onPairCodeConsumed = onPendingPairCodeConsumed,
        )
    }

    // Trigger a single automatic login on first composition; never auto-start the VPN.
    // A rotation cancels the flow while the pending flag stays set, so the new
    // Composition compensates by triggering it once more.
    LaunchedEffect(Unit) {
        if (autoLoginPending) {
            checkPairing()
        }
    }

    // A captcha challenge is always answered in the settings area, even when
    // it was triggered by the automatic login on the home screen.
    LaunchedEffect(pairing.captchaDialogVisible) {
        if (pairing.captchaDialogVisible) {
            page = PageLogin
        }
    }

    BackHandler(enabled = page != PageHome) {
        page = parentPage(page)
    }

    when (page) {
        PageHome -> HomePage(
            visual = statusVisual,
            config = config,
            policy = cachedPolicy,
            tokenReady = tokenReady,
            connected = connected,
            failed = failed,
            connecting = connecting,
            pairingLoading = pairing.isPairingLoading,
            pairingHint = pairing.pairHint,
            pairingMessage = pairing.pairingMessage,
            identityNotice = identityNotice,
            onConnect = { onStart(config) },
            onDisconnect = onStop,
            onLogin = { page = PageLogin },
            onSettings = { page = PageSettings },
        )

        PageSettings -> SettingsPage(
            config = config,
            policy = cachedPolicy,
            tokenReady = tokenReady,
            autoLogin = autoLogin,
            onAutoLoginChange = onAutoLoginChange,
            onNavigate = { page = it },
            onBack = { page = PageHome },
        )

        PageLogin -> LoginPage(
            config = config,
            onConfigChange = onConfigChange,
            passwordVisible = passwordVisible,
            onTogglePassword = { passwordVisible = !passwordVisible },
            pairingMessage = pairing.pairingMessage,
            pairingLoading = pairing.isPairingLoading,
            loginStatus = pairing.loginStatus,
            gatewayStatus = pairing.gatewayStatus,
            approvalStatus = pairing.approvalStatus,
            pairingHint = pairing.pairHint,
            identityNotice = identityNotice,
            rememberPassword = rememberPassword,
            autoLogin = autoLogin,
            onRememberPasswordChange = onRememberPasswordChange,
            onAutoLoginChange = onAutoLoginChange,
            onLogin = { checkPairing() },
            onCancelPairing = { pairing.cancelPairing() },
            onBack = { page = PageSettings },
        )

        PageGateway -> GatewayDevicePage(
            config = config,
            onConfigChange = onConfigChange,
            deviceIdCopied = deviceIdCopied,
            onCopyDeviceId = {
                clipboard.setText(AnnotatedString(config.clientID))
                deviceIdCopied = true
                scope.launch {
                    delay(1600)
                    deviceIdCopied = false
                }
            },
            onBack = { page = PageSettings },
        )

        PagePolicy -> PolicyPage(
            config = config,
            policy = cachedPolicy,
            onBack = { page = PageSettings },
        )

        PageHelp -> HelpPage(onBack = { page = PageSettings })

        PageAbout -> AboutPage(onBack = { page = PageSettings })
    }

    if (pairing.captchaDialogVisible) {
        CaptchaDialog(
            bitmap = pairing.captchaBitmap,
            isLoading = pairing.isCaptchaLoading,
            imageError = pairing.captchaError,
            message = pairing.captchaErrorMessage ?: pairing.pairingMessage ?: "登录失败，请输入验证码后重试",
            input = pairing.captchaInput,
            onInputChange = { pairing.captchaInput = it },
            onRefresh = { pairing.startLoadCaptcha(config, scope) },
            onCancel = { pairing.cancelCaptcha() },
            onConfirm = {
                val captcha = pairing.captchaInput.trim()
                if (captcha.isNotEmpty()) {
                    pairing.captchaDialogVisible = false
                    pairing.captchaInput = ""
                    val updated = config.copy(captcha = captcha)
                    onConfigChange(updated)
                    checkPairing(updated)
                }
            },
        )
    }
}

// ---------------------------------------------------------------------------
// Pages
// ---------------------------------------------------------------------------

@Composable
private fun HomePage(
    visual: TunnelStatusVisual,
    config: TunnelConfig,
    policy: TunnelPolicy?,
    tokenReady: Boolean,
    connected: Boolean,
    failed: Boolean,
    connecting: Boolean,
    pairingLoading: Boolean,
    pairingHint: String? = null,
    pairingMessage: String? = null,
    identityNotice: String? = null,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onLogin: () -> Unit,
    onSettings: () -> Unit,
) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(TunnelPalette.Background),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding(),
        ) {
            TunnelTopBar(
                title = "CatMash",
                subtitle = "校园安全隧道",
                onSettings = onSettings,
            )
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 20.dp)
                    .padding(top = 4.dp, bottom = 28.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Column(
                    modifier = Modifier
                        .widthIn(max = ContentMaxWidth.dp)
                        .fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    identityNotice?.let { IdentityNoticeCard(it) }
                    if (pairingLoading) {
                        PairingWaitingCard(
                            pairHint = pairingHint,
                            message = pairingMessage,
                        )
                    }
                    StatusCard(
                        visual = visual,
                        policy = policy,
                        gatewaySummary = if (config.gatewayHost.isBlank()) {
                            ""
                        } else {
                            "${config.gatewayHost}:${config.gatewayPort}"
                        },
                        tokenReady = tokenReady,
                        connected = connected,
                        failed = failed,
                        connecting = connecting,
                        pairingLoading = pairingLoading,
                        onConnect = onConnect,
                        onDisconnect = onDisconnect,
                        onLogin = onLogin,
                    )
                    if (connected) {
                        ConnectionInfoCard(
                            config = config,
                            policy = policy,
                            tokenReady = tokenReady,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun IdentityNoticeCard(message: String) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(TunnelPalette.WarningSoft)
            .border(1.dp, TunnelPalette.Warning.copy(alpha = 0.45f), RoundedCornerShape(20.dp))
            .padding(horizontal = 20.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Text(
            text = "设备身份已升级",
            style = MaterialTheme.typography.titleMedium,
            color = TunnelPalette.Warning,
        )
        Text(
            text = message,
            style = MaterialTheme.typography.bodySmall,
            color = TunnelPalette.TextSecondary,
        )
    }
}

@Composable
private fun PairingWaitingCard(pairHint: String?, message: String?) {
    TunnelCard {
        Row(verticalAlignment = Alignment.CenterVertically) {
            CircularProgressIndicator(
                modifier = Modifier.size(16.dp),
                strokeWidth = 2.dp,
                color = TunnelPalette.Accent,
            )
            Spacer(Modifier.width(10.dp))
            Text(
                text = "等待路由器审批",
                style = MaterialTheme.typography.titleMedium,
                color = TunnelPalette.TextPrimary,
            )
        }
        if (pairHint != null) {
            Spacer(Modifier.height(10.dp))
            Text(
                text = "核对码",
                style = MaterialTheme.typography.labelSmall,
                color = TunnelPalette.TextSecondary,
            )
            Text(
                text = "PAIR-$pairHint",
                style = MaterialTheme.typography.titleLarge,
                color = TunnelPalette.Accent,
            )
            Spacer(Modifier.height(4.dp))
            Text(
                text = "请在路由器管理页确认相同的 8 位核对码后再批准；保持本页打开会自动继续。",
                style = MaterialTheme.typography.bodySmall,
                color = TunnelPalette.TextSecondary,
            )
        }
        if (!message.isNullOrBlank()) {
            Spacer(Modifier.height(8.dp))
            Text(
                text = message,
                style = MaterialTheme.typography.bodySmall,
                color = TunnelPalette.TextSecondary,
            )
        }
    }
}

@Composable
private fun StatusCard(
    visual: TunnelStatusVisual,
    policy: TunnelPolicy?,
    gatewaySummary: String,
    tokenReady: Boolean,
    connected: Boolean,
    failed: Boolean,
    connecting: Boolean,
    pairingLoading: Boolean,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onLogin: () -> Unit,
) {
    val detail = when {
        connected && gatewaySummary.isNotBlank() -> "当前出口 ${gatewaySummary}"
        connected -> visual.detail
        !connected && !failed && !connecting && !tokenReady ->
            "先在设置中登录 WebVPN 并申请审批"
        !connected && !failed && !connecting && tokenReady ->
            "已完成 WebVPN 登录与路由器审批，可建立安全隧道。"
        else -> visual.detail
    }
    TunnelCard {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .background(visual.color, CircleShape),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                text = "连接状态",
                style = MaterialTheme.typography.bodySmall,
                color = TunnelPalette.TextSecondary,
            )
            Spacer(Modifier.weight(1f))
            TunnelBadge(visual.pill, visual.color, visual.softColor)
        }
        Spacer(Modifier.height(8.dp))
        Text(
            text = visual.title,
            style = MaterialTheme.typography.headlineLarge,
            color = if (connected) TunnelPalette.Success else TunnelPalette.TextPrimary,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = detail,
            style = MaterialTheme.typography.bodyMedium,
            color = TunnelPalette.TextSecondary,
        )
        Spacer(Modifier.height(14.dp))
        HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
        Spacer(Modifier.height(12.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = "策略版本",
                style = MaterialTheme.typography.bodySmall,
                color = TunnelPalette.TextSecondary,
            )
            Spacer(Modifier.weight(1f))
            Text(
                text = policy?.let { "v${it.version}" } ?: "未下发",
                style = MaterialTheme.typography.titleMedium,
                color = TunnelPalette.TextPrimary,
            )
        }
        Spacer(Modifier.height(16.dp))
        HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
        Spacer(Modifier.height(16.dp))

        when {
            connected -> TunnelButton(
                text = "断开连接",
                onClick = onDisconnect,
                style = TunnelButtonStyle.DangerSoft,
                modifier = Modifier.fillMaxWidth(),
            )

            !tokenReady -> TunnelButton(
                text = "去登录",
                onClick = onLogin,
                modifier = Modifier.fillMaxWidth(),
            )

            else -> Column {
                TunnelButton(
                    text = if (connecting) "正在连接…" else "连接",
                    onClick = onConnect,
                    enabled = !connecting && !pairingLoading,
                    loading = connecting,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (tokenReady && !connecting) {
                    Spacer(Modifier.height(8.dp))
                    TunnelButton(
                        text = "管理 WebVPN",
                        onClick = onLogin,
                        style = TunnelButtonStyle.Secondary,
                        enabled = !pairingLoading,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }
    }
}

@Composable
private fun ConnectionInfoCard(
    config: TunnelConfig,
    policy: TunnelPolicy?,
    tokenReady: Boolean,
) {
    TunnelCard {
        Text(
            text = "连接信息",
            style = MaterialTheme.typography.titleLarge,
            color = TunnelPalette.TextPrimary,
        )
        Spacer(Modifier.height(12.dp))
        val tiles = listOf(
            "虚拟 IP" to displayVirtualIp(config.virtualIP),
            "网关" to if (config.gatewayHost.isBlank()) {
                "—"
            } else {
                "${config.gatewayHost}:${config.gatewayPort}"
            },
            "DNS" to (policy?.dns?.takeIf { it.isNotEmpty() }?.joinToString("，") ?: "—"),
            "MTU" to (policy?.mtu?.toString() ?: "—"),
            "路由数量" to (policy?.routes?.size?.toString() ?: "—"),
            "策略版本" to (policy?.let { "v${it.version}" } ?: "未下发"),
        )
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            tiles.chunked(2).forEach { rowItems ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.Top,
                ) {
                    rowItems.forEach { tile ->
                        InfoTile(
                            label = tile.first,
                            value = tile.second,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    if (rowItems.size == 1) {
                        Spacer(Modifier.weight(1f))
                    }
                }
            }
        }
        Spacer(Modifier.height(12.dp))
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(16.dp))
                .background(TunnelPalette.SurfaceMuted)
                .padding(12.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(
                        text = "账户审批摘要",
                        style = MaterialTheme.typography.bodySmall,
                        color = TunnelPalette.TextSecondary,
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = config.username.ifBlank { "未填写账号" },
                        style = MaterialTheme.typography.titleLarge,
                        color = TunnelPalette.TextPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = "设备 ${config.clientID.ifBlank { "—" }}",
                        style = MaterialTheme.typography.bodySmall,
                        color = TunnelPalette.TextSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Spacer(Modifier.width(8.dp))
                if (tokenReady) {
                    TunnelBadge("已审批", TunnelPalette.Success, TunnelPalette.SuccessSoft)
                } else {
                    TunnelBadge("待审批", TunnelPalette.Warning, TunnelPalette.WarningSoft)
                }
            }
        }
    }
}

@Composable
private fun PairingStatusCard(
    loginStatus: PairingStepStatus,
    gatewayStatus: PairingStepStatus,
    approvalStatus: PairingStepStatus,
    pairHint: String? = null,
) {
    TunnelCard {
        Text(
            text = "当前状态",
            style = MaterialTheme.typography.bodySmall,
            color = TunnelPalette.TextSecondary,
        )
        Spacer(Modifier.height(8.dp))
        PairingStatusRow(
            label = "WebVPN 登录",
            statusText = when (loginStatus) {
                PairingStepStatus.Idle -> "未登录"
                PairingStepStatus.Loading -> "登录中"
                PairingStepStatus.Ok -> "已登录"
                PairingStepStatus.Failed -> "失败"
            },
            status = loginStatus,
        )
        HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
        PairingStatusRow(
            label = "路由器",
            statusText = when (gatewayStatus) {
                PairingStepStatus.Idle -> "未检查"
                PairingStepStatus.Loading -> "检查中"
                PairingStepStatus.Ok -> "正常"
                PairingStepStatus.Failed -> "异常"
            },
            status = gatewayStatus,
        )
        HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
        PairingStatusRow(
            label = "审批",
            statusText = when (approvalStatus) {
                PairingStepStatus.Idle -> "未申请"
                PairingStepStatus.Loading -> "等待审批"
                PairingStepStatus.Ok -> "已通过"
                PairingStepStatus.Failed -> "失败"
            },
            status = approvalStatus,
        )
        if (pairHint != null) {
            HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 10.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = "核对码",
                    style = MaterialTheme.typography.bodySmall,
                    color = TunnelPalette.TextSecondary,
                )
                Text(
                    text = "PAIR-$pairHint",
                    style = MaterialTheme.typography.titleLarge,
                    color = TunnelPalette.Accent,
                )
                Text(
                    text = "请在路由器管理页确认相同的 8 位核对码后再批准；批准后会自动继续。",
                    style = MaterialTheme.typography.bodySmall,
                    color = TunnelPalette.TextSecondary,
                )
            }
        }
    }
}

@Composable
private fun PairingStatusRow(
    label: String,
    statusText: String,
    status: PairingStepStatus,
) {
    val color = when (status) {
        PairingStepStatus.Idle -> TunnelPalette.TextMuted
        PairingStepStatus.Loading -> TunnelPalette.Warning
        PairingStepStatus.Ok -> TunnelPalette.Success
        PairingStepStatus.Failed -> TunnelPalette.Danger
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 44.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(8.dp)
                .background(color, CircleShape),
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = label,
            style = MaterialTheme.typography.bodyMedium,
            color = TunnelPalette.TextSecondary,
            modifier = Modifier.weight(1f),
        )
        Text(
            text = statusText,
            style = MaterialTheme.typography.titleMedium,
            color = if (status == PairingStepStatus.Idle) {
                TunnelPalette.TextSecondary
            } else {
                color
            },
        )
    }
}

@Composable
private fun SettingsPage(
    config: TunnelConfig,
    policy: TunnelPolicy?,
    tokenReady: Boolean,
    autoLogin: Boolean,
    onAutoLoginChange: (Boolean) -> Unit,
    onNavigate: (String) -> Unit,
    onBack: () -> Unit,
) {
    PageScaffold(title = "设置", onBack = onBack) {
        Column(verticalArrangement = Arrangement.spacedBy(24.dp)) {
            SettingsGroup(title = "账户") {
                TunnelCard(contentPadding = PaddingValues(0.dp)) {
                    SettingsNavRow(
                        iconRes = R.drawable.ic_person,
                        title = "WebVPN 登录",
                        subtitle = config.username.ifBlank { "未填写账号" },
                        badge = if (tokenReady) "已审批" else "待审批",
                        badgeReady = tokenReady,
                        onClick = { onNavigate(PageLogin) },
                    )
                    ListDivider()
                    SwitchSettingRow(
                        title = "自动登录",
                        subtitle = "启动时自动登录并检查审批（需先保存密码）",
                        checked = autoLogin,
                        onCheckedChange = onAutoLoginChange,
                    )
                }
            }

            SettingsGroup(title = "网络") {
                TunnelCard(contentPadding = PaddingValues(0.dp)) {
                    SettingsNavRow(
                        iconRes = R.drawable.ic_devices,
                        title = "网关与设备",
                        subtitle = if (config.gatewayHost.isBlank()) {
                            "未填写网关"
                        } else {
                            "${config.gatewayHost}:${config.gatewayPort}"
                        },
                        onClick = { onNavigate(PageGateway) },
                    )
                    ListDivider()
                    SettingsNavRow(
                        iconRes = R.drawable.ic_link,
                        title = "隧道策略",
                        subtitle = policy?.let { "版本 v${it.version} · ${it.routes.size} 条路由" }
                            ?: "尚未缓存策略",
                        onClick = { onNavigate(PagePolicy) },
                    )
                }
            }

            SettingsGroup(title = "其他") {
                TunnelCard(contentPadding = PaddingValues(0.dp)) {
                    SettingsNavRow(
                        iconRes = R.drawable.ic_info,
                        title = "使用帮助",
                        subtitle = "使用步骤与常见问题",
                        onClick = { onNavigate(PageHelp) },
                    )
                    ListDivider()
                    SettingsNavRow(
                        iconRes = R.drawable.ic_verified_user,
                        title = "关于 CatMash",
                        subtitle = "CatMash · 版本 1.9.1",
                        onClick = { onNavigate(PageAbout) },
                    )
                }
            }
        }
    }
}

@Composable
private fun LoginPage(
    config: TunnelConfig,
    onConfigChange: (TunnelConfig) -> Unit,
    passwordVisible: Boolean,
    onTogglePassword: () -> Unit,
    pairingMessage: String?,
    pairingLoading: Boolean,
    loginStatus: PairingStepStatus,
    gatewayStatus: PairingStepStatus,
    approvalStatus: PairingStepStatus,
    pairingHint: String? = null,
    identityNotice: String? = null,
    rememberPassword: Boolean,
    autoLogin: Boolean,
    onRememberPasswordChange: (Boolean) -> Unit,
    onAutoLoginChange: (Boolean) -> Unit,
    onLogin: () -> Unit,
    onCancelPairing: () -> Unit = {},
    onBack: () -> Unit,
) {
    PageScaffold(
        title = "WebVPN 登录",
        subtitle = "登录后获取路由器审批与访问令牌",
        onBack = onBack,
    ) {
        identityNotice?.let { IdentityNoticeCard(it) }
        PairingStatusCard(
            loginStatus = loginStatus,
            gatewayStatus = gatewayStatus,
            approvalStatus = approvalStatus,
            pairHint = pairingHint,
        )

        TunnelCard {
            Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                TunnelField(
                    value = config.webvpnBaseUrl,
                    onValueChange = { onConfigChange(config.copy(webvpnBaseUrl = it)) },
                    label = "WebVPN 地址",
                    placeholder = "https://webvpn.gzist.edu.cn/",
                    enabled = !pairingLoading,
                    keyboardType = KeyboardType.Uri,
                    imeAction = ImeAction.Next,
                )
                TunnelField(
                    value = config.username,
                    onValueChange = { onConfigChange(config.copy(username = it)) },
                    label = "账号",
                    placeholder = "请输入 WebVPN 账号",
                    enabled = !pairingLoading,
                    imeAction = ImeAction.Next,
                )
                TunnelField(
                    value = config.password,
                    onValueChange = { onConfigChange(config.copy(password = it)) },
                    label = "密码",
                    placeholder = "请输入 WebVPN 密码",
                    enabled = !pairingLoading,
                    isPassword = true,
                    passwordVisible = passwordVisible,
                    imeAction = ImeAction.Done,
                    trailingIcon = {
                        IconButton(
                            onClick = onTogglePassword,
                            modifier = Modifier.size(44.dp),
                        ) {
                            Icon(
                                painter = painterResource(
                                    if (passwordVisible) R.drawable.ic_eye_off else R.drawable.ic_eye,
                                ),
                                contentDescription = if (passwordVisible) "隐藏密码" else "显示密码",
                                tint = TunnelPalette.TextSecondary,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    },
                    onImeAction = { if (!pairingLoading) onLogin() },
                )
            }
        }

        TunnelCard(contentPadding = PaddingValues(0.dp)) {
            SwitchSettingRow(
                title = "保存密码",
                subtitle = "将账号密码加密保存在本机",
                checked = rememberPassword,
                onCheckedChange = onRememberPasswordChange,
            )
            HorizontalDivider(
                modifier = Modifier.padding(horizontal = 16.dp),
                color = TunnelPalette.Border,
                thickness = 1.dp,
            )
            SwitchSettingRow(
                title = "自动登录",
                subtitle = "启动时自动登录并检查审批（需先保存密码）",
                checked = autoLogin,
                onCheckedChange = onAutoLoginChange,
            )
        }

        pairingMessage?.let { PairingNote(it) }

        TunnelButton(
            text = if (gatewayStatus == PairingStepStatus.Ok) "检查并申请审批" else "登录并申请审批",
            onClick = onLogin,
            enabled = !pairingLoading,
            loading = pairingLoading,
            modifier = Modifier.fillMaxWidth(),
        )

        if (pairingLoading) {
            TunnelButton(
                text = "取消等待审批",
                onClick = onCancelPairing,
                enabled = true,
                style = TunnelButtonStyle.Secondary,
                modifier = Modifier.fillMaxWidth(),
            )
        }

        Text(
            text = "登录成功后需在路由器管理页同意本机审批请求；审批通过后自动保存访问令牌。验证码只在服务端要求时弹窗输入。",
            style = MaterialTheme.typography.bodySmall,
            color = TunnelPalette.TextSecondary,
            modifier = Modifier.padding(horizontal = 4.dp),
        )
    }
}

@Composable
private fun GatewayDevicePage(
    config: TunnelConfig,
    onConfigChange: (TunnelConfig) -> Unit,
    deviceIdCopied: Boolean,
    onCopyDeviceId: () -> Unit,
    onBack: () -> Unit,
) {
    var portText by rememberSaveable(config.gatewayPort) { mutableStateOf(config.gatewayPort.toString()) }
    val portValid = portText.toIntOrNull()?.let { it in 1..65535 } == true
    val initialHost = remember { config.gatewayHost }
    val initialPort = remember { config.gatewayPort }
    val gatewayChanged = config.gatewayHost != initialHost || config.gatewayPort != initialPort

    PageScaffold(
        title = "网关与设备",
        subtitle = "路由器网关地址与本机设备标识",
        onBack = onBack,
    ) {
        TunnelCard {
            Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                TunnelField(
                    value = config.gatewayHost,
                    onValueChange = { onConfigChange(config.copy(gatewayHost = it)) },
                    label = "网关主机",
                    placeholder = "10.0.0.10",
                    keyboardType = KeyboardType.Text,
                    imeAction = ImeAction.Next,
                )
                TunnelField(
                    value = portText,
                    onValueChange = { input ->
                        val digits = input.filter { it.isDigit() }.take(5)
                        portText = digits
                        digits.toIntOrNull()?.takeIf { it in 1..65535 }?.let {
                            onConfigChange(config.copy(gatewayPort = it))
                        }
                    },
                    label = "网关端口",
                    placeholder = "18443",
                    keyboardType = KeyboardType.Number,
                    imeAction = ImeAction.Next,
                    supportingText = if (portValid) null else "端口范围 1–65535",
                )
                TunnelField(
                    value = config.clientID,
                    onValueChange = {},
                    label = "设备 ID",
                    placeholder = "android-<32 位十六进制>",
                    readOnly = true,
                    imeAction = ImeAction.Done,
                    supportingText = if (deviceIdCopied) {
                        "已复制设备 ID"
                    } else {
                        "设备 ID 为 128 位随机标识（android- 加 32 位小写十六进制），用于在路由器上识别本机审批请求（只读，可复制）"
                    },
                    trailingIcon = {
                        IconButton(
                            onClick = onCopyDeviceId,
                            modifier = Modifier.size(44.dp),
                        ) {
                            Icon(
                                painter = painterResource(
                                    if (deviceIdCopied) R.drawable.ic_shield_check else R.drawable.ic_copy,
                                ),
                                contentDescription = if (deviceIdCopied) "已复制" else "复制设备 ID",
                                tint = if (deviceIdCopied) {
                                    TunnelPalette.Success
                                } else {
                                    TunnelPalette.AccentStrong
                                },
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    },
                )
                TunnelField(
                    value = displayVirtualIp(config.virtualIP),
                    onValueChange = {},
                    label = "虚拟 IP",
                    readOnly = true,
                    imeAction = ImeAction.Done,
                    supportingText = "由路由器分配，不可修改",
                )
            }
        }

        if (gatewayChanged) {
            NoteCard(
                "网关地址已修改，请重新登录 WebVPN 并检查审批与网关状态。",
                warning = true,
            )
        }
        NoteCard("网关通信通过 WebVPN 加密转发；端口需与路由器网关一致（默认 18443）。修改会自动保存。")
    }
}

@Composable
private fun PolicyPage(
    config: TunnelConfig,
    policy: TunnelPolicy?,
    onBack: () -> Unit,
) {
    PageScaffold(
        title = "隧道策略",
        subtitle = "由路由器下发，只读展示",
        onBack = onBack,
    ) {
        TunnelCard {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                PolicyRow("策略版本", policy?.let { "v${it.version}" } ?: "未下发")
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("虚拟 IP", displayVirtualIp(config.virtualIP))
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("MTU", policy?.mtu?.toString() ?: "—")
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("DNS", policy?.dns?.takeIf { it.isNotEmpty() }?.joinToString("，") ?: "—")
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("路由数量", policy?.routes?.size?.toString() ?: "—")
            }
        }

        if (policy != null) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                SectionLabel("路由列表")
                TunnelCard {
                    SelectionContainer {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            policy.routes.forEach { route ->
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(TunnelPalette.SurfaceMuted)
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                ) {
                                    Text(
                                        text = route,
                                        style = MaterialTheme.typography.bodyMedium,
                                        color = TunnelPalette.TextPrimary,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        } else {
            NoteCard("尚未缓存隧道策略。首次连接前会从路由器拉取并保存。")
        }

        NoteCard("策略由路由器在每次连接前下发并缓存；拉取失败时会沿用上次策略。虚拟 IP 仅由路由器分配，无法手动修改。")
    }
}

@Composable
private fun HelpPage(onBack: () -> Unit) {
    PageScaffold(
        title = "帮助",
        subtitle = "使用步骤与常见问题",
        onBack = onBack,
    ) {
        TunnelCard {
            Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                HelpStep(
                    index = "1",
                    title = "登录 WebVPN",
                    body = "在「设置 → WebVPN 登录」填写 WebVPN 地址、账号和密码，点击「登录并获取审批」。若服务端要求验证码，会弹窗要求输入。",
                )
                HelpStep(
                    index = "2",
                    title = "确认网关与设备",
                    body = "在「网关与设备」核对网关主机和端口；设备 ID 用于路由器识别本机审批请求。",
                )
                HelpStep(
                    index = "3",
                    title = "等待路由器审批",
                    body = "登录后会自动检查登录状态与网关健康状态，并提交配对请求。请在路由器管理页同意该设备。",
                )
                HelpStep(
                    index = "4",
                    title = "获取策略与虚拟 IP",
                    body = "审批通过后保存访问令牌。连接前会拉取路由器下发的隧道策略和虚拟 IP；从未分配虚拟 IP 时无法连接。",
                )
                HelpStep(
                    index = "5",
                    title = "连接隧道",
                    body = "回到首页点击「连接」，首次连接需授权系统 VPN。连接成功后首页显示虚拟 IP、网关、DNS、MTU、路由数量与审批摘要。",
                )
            }
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            SectionLabel("常见问题")
            TunnelCard {
                Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    FaqItem(
                        question = "为什么会出现验证码弹窗？",
                        answer = "WebVPN 在登录失败、多次尝试或风控校验时会要求验证码。弹窗中会同时显示本次登录错误；输入后点击「确定」重试，成功后弹窗自动关闭。",
                    )
                    FaqItem(
                        question = "虚拟 IP 为什么不能修改？",
                        answer = "虚拟 IP 由路由器在审批或下发策略时分配。客户端只读展示并保存上次下发值，不会硬编码默认地址。",
                    )
                    FaqItem(
                        question = "连接失败怎么办？",
                        answer = "查看首页状态详情。确认已通过路由器审批、网关可达，并可在设置中重新登录获取审批。",
                    )
                    FaqItem(
                        question = "策略拉取失败还能连接吗？",
                        answer = "会沿用上次缓存的路由器策略并在首页提示；如果从未获取到策略，则会拒绝连接。",
                    )
                }
            }
        }
    }
}

@Composable
private fun AboutPage(onBack: () -> Unit) {
    val context = LocalContext.current
    val versionName = remember {
        runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName
        }.getOrNull()?.takeIf { it.isNotBlank() } ?: "1.9.1"
    }

    PageScaffold(title = "关于", subtitle = "CatMash", onBack = onBack) {
        TunnelCard {
            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Image(
                    painter = painterResource(R.drawable.ic_brand),
                    contentDescription = "CatMash 图标",
                    modifier = Modifier
                        .size(88.dp)
                        .clip(RoundedCornerShape(24.dp)),
                )
                Spacer(Modifier.height(14.dp))
                Text(
                    text = "CatMash",
                    style = MaterialTheme.typography.headlineLarge,
                    color = TunnelPalette.TextPrimary,
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    text = "版本 $versionName",
                    style = MaterialTheme.typography.bodyMedium,
                    color = TunnelPalette.TextSecondary,
                )
            }
        }

        TunnelCard {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                PolicyRow("应用", "CatMash")
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("版本", versionName)
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("平台", "Android（最低 8.0）")
                HorizontalDivider(color = TunnelPalette.Border, thickness = 1.dp)
                PolicyRow("协议", "WebVPN + 路由器隧道")
            }
        }

        Text(
            text = "CatMash 是面向校园 WebVPN 的 Android 安全隧道客户端。登录 WebVPN 后从路由器获取审批、访问令牌与隧道策略，在设备上建立系统 VPN，仅将路由器指定的内网路由转发到网关。",
            style = MaterialTheme.typography.bodyMedium,
            color = TunnelPalette.TextSecondary,
            modifier = Modifier.padding(horizontal = 4.dp),
        )
    }
}

// ---------------------------------------------------------------------------
// Shared chrome and controls
// ---------------------------------------------------------------------------

@Composable
private fun PageScaffold(
    title: String,
    subtitle: String? = null,
    onBack: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(TunnelPalette.Background),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding(),
        ) {
            TunnelTopBar(title = title, subtitle = subtitle, onBack = onBack)
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 20.dp)
                    .padding(top = 4.dp, bottom = 28.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Column(
                    modifier = Modifier
                        .widthIn(max = ContentMaxWidth.dp)
                        .fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                    content = content,
                )
            }
        }
    }
}

@Composable
private fun TunnelTopBar(
    title: String,
    subtitle: String? = null,
    onBack: (() -> Unit)? = null,
    onSettings: (() -> Unit)? = null,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp)
            .heightIn(min = 56.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) {
            IconButton(onClick = onBack, modifier = Modifier.size(48.dp)) {
                Icon(
                    painter = painterResource(R.drawable.ic_arrow_back),
                    contentDescription = "返回",
                    tint = TunnelPalette.TextPrimary,
                    modifier = Modifier.size(24.dp),
                )
            }
        } else {
            Spacer(Modifier.width(8.dp))
            Image(
                painter = painterResource(R.drawable.ic_brand),
                contentDescription = "CatMash 图标",
                modifier = Modifier
                    .size(32.dp)
                    .clip(RoundedCornerShape(12.dp)),
            )
        }
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(
                text = title,
                style = MaterialTheme.typography.headlineMedium,
                color = TunnelPalette.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subtitle != null) {
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall,
                    color = TunnelPalette.TextSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (onSettings != null) {
            IconButton(onClick = onSettings, modifier = Modifier.size(48.dp)) {
                Icon(
                    painter = painterResource(R.drawable.ic_settings),
                    contentDescription = "设置",
                    tint = TunnelPalette.TextPrimary,
                    modifier = Modifier.size(24.dp),
                )
            }
        } else {
            Spacer(Modifier.width(12.dp))
        }
    }
}

@Composable
private fun TunnelCard(
    modifier: Modifier = Modifier,
    contentPadding: PaddingValues = PaddingValues(20.dp),
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(20.dp))
            .background(TunnelPalette.Surface)
            .border(1.dp, TunnelPalette.Border, RoundedCornerShape(20.dp))
            .padding(contentPadding),
        content = content,
    )
}

@Composable
private fun SectionLabel(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.labelMedium,
        color = TunnelPalette.TextSecondary,
        modifier = Modifier.padding(start = 4.dp),
    )
}

@Composable
private fun SettingsGroup(
    title: String,
    content: @Composable () -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionLabel(title)
        content()
    }
}

@Composable
private fun ListDivider() {
    HorizontalDivider(
        modifier = Modifier.padding(start = 64.dp, end = 16.dp),
        color = TunnelPalette.Border,
        thickness = 1.dp,
    )
}

@Composable
private fun SettingsNavRow(
    iconRes: Int,
    title: String,
    subtitle: String,
    badge: String? = null,
    badgeReady: Boolean = true,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 60.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(36.dp)
                .background(TunnelPalette.AccentSoft, RoundedCornerShape(10.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                painter = painterResource(iconRes),
                contentDescription = null,
                tint = TunnelPalette.AccentStrong,
                modifier = Modifier.size(20.dp),
            )
        }
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleLarge,
                color = TunnelPalette.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(2.dp))
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = TunnelPalette.TextSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Spacer(Modifier.width(8.dp))
        if (badge != null) {
            TunnelBadge(
                text = badge,
                foreground = if (badgeReady) TunnelPalette.Success else TunnelPalette.Warning,
                background = if (badgeReady) TunnelPalette.SuccessSoft else TunnelPalette.WarningSoft,
            )
            Spacer(Modifier.width(6.dp))
        }
        Icon(
            painter = painterResource(R.drawable.ic_chevron_right),
            contentDescription = null,
            tint = TunnelPalette.TextMuted,
            modifier = Modifier.size(20.dp),
        )
    }
}

@Composable
private fun SwitchSettingRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 60.dp)
            .toggleable(value = checked, role = Role.Switch, onValueChange = onCheckedChange)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleLarge,
                color = TunnelPalette.TextPrimary,
            )
            Spacer(Modifier.height(2.dp))
            Text(
                text = subtitle,
                style = MaterialTheme.typography.bodySmall,
                color = TunnelPalette.TextSecondary,
            )
        }
        Spacer(Modifier.width(12.dp))
        Switch(
            checked = checked,
            onCheckedChange = null,
            colors = SwitchDefaults.colors(
                checkedThumbColor = Color.White,
                checkedTrackColor = TunnelPalette.Accent,
                checkedBorderColor = TunnelPalette.Accent,
                uncheckedThumbColor = Color.White,
                uncheckedTrackColor = TunnelPalette.BorderStrong,
                uncheckedBorderColor = TunnelPalette.BorderStrong,
            ),
        )
    }
}

private enum class TunnelButtonStyle { Primary, Secondary, DangerSoft }

@Composable
private fun TunnelButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
    style: TunnelButtonStyle = TunnelButtonStyle.Primary,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val shape = RoundedCornerShape(14.dp)
    val container = when {
        !enabled -> TunnelPalette.SurfaceMuted
        style == TunnelButtonStyle.Primary -> {
            if (pressed) TunnelPalette.PrimaryPressed else TunnelPalette.Primary
        }
        style == TunnelButtonStyle.Secondary -> {
            if (pressed) TunnelPalette.SurfaceMuted else TunnelPalette.Surface
        }
        else -> {
            if (pressed) TunnelPalette.DangerSoft else TunnelPalette.Surface
        }
    }
    val contentColor = when {
        !enabled -> TunnelPalette.TextMuted
        style == TunnelButtonStyle.Primary -> TunnelPalette.OnPrimary
        style == TunnelButtonStyle.Secondary -> TunnelPalette.TextPrimary
        else -> TunnelPalette.Danger
    }
    val height = if (style == TunnelButtonStyle.Primary) 50.dp else 44.dp
    val borderModifier = when {
        !enabled -> Modifier
        style == TunnelButtonStyle.Secondary -> Modifier.border(1.dp, TunnelPalette.Border, shape)
        style == TunnelButtonStyle.DangerSoft -> Modifier.border(1.dp, TunnelPalette.Danger, shape)
        else -> Modifier
    }
    Box(
        modifier = modifier
            .height(height)
            .clip(shape)
            .background(container)
            .then(borderModifier)
            .clickable(
                interactionSource = interactionSource,
                indication = LocalIndication.current,
                enabled = enabled && !loading,
                role = Role.Button,
                onClick = onClick,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (loading) {
                CircularProgressIndicator(
                    modifier = Modifier.size(18.dp),
                    color = contentColor,
                    strokeWidth = 2.dp,
                )
            }
            Text(
                text = text,
                style = MaterialTheme.typography.labelLarge,
                color = contentColor,
            )
        }
    }
}

@Composable
private fun TunnelField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    modifier: Modifier = Modifier,
    placeholder: String = "",
    enabled: Boolean = true,
    readOnly: Boolean = false,
    isPassword: Boolean = false,
    passwordVisible: Boolean = false,
    keyboardType: KeyboardType = KeyboardType.Text,
    imeAction: ImeAction = ImeAction.Next,
    supportingText: String? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
    onImeAction: (() -> Unit)? = null,
) {
    Column(modifier) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodySmall,
            color = TunnelPalette.TextSecondary,
        )
        Spacer(Modifier.height(6.dp))
        OutlinedTextField(
            value = value,
            onValueChange = onValueChange,
            modifier = Modifier.fillMaxWidth(),
            enabled = enabled,
            readOnly = readOnly,
            singleLine = true,
            textStyle = MaterialTheme.typography.bodyLarge.copy(color = TunnelPalette.TextPrimary),
            placeholder = {
                Text(
                    text = placeholder,
                    style = MaterialTheme.typography.bodyLarge,
                    color = TunnelPalette.TextMuted,
                )
            },
            visualTransformation = if (isPassword && !passwordVisible) {
                PasswordVisualTransformation()
            } else {
                VisualTransformation.None
            },
            keyboardOptions = KeyboardOptions(keyboardType = keyboardType, imeAction = imeAction),
            keyboardActions = KeyboardActions(onDone = { onImeAction?.invoke() }),
            trailingIcon = trailingIcon,
            supportingText = supportingText?.let {
                { Text(it, style = MaterialTheme.typography.bodySmall, color = TunnelPalette.TextSecondary) }
            },
            shape = RoundedCornerShape(14.dp),
            colors = OutlinedTextFieldDefaults.colors(
                focusedTextColor = TunnelPalette.TextPrimary,
                unfocusedTextColor = TunnelPalette.TextPrimary,
                disabledTextColor = TunnelPalette.TextMuted,
                cursorColor = TunnelPalette.AccentStrong,
                focusedBorderColor = TunnelPalette.Primary,
                unfocusedBorderColor = TunnelPalette.Border,
                disabledBorderColor = TunnelPalette.Border,
                errorBorderColor = TunnelPalette.Danger,
                focusedContainerColor = TunnelPalette.Surface,
                unfocusedContainerColor = TunnelPalette.Surface,
                disabledContainerColor = TunnelPalette.SurfaceMuted,
                focusedPlaceholderColor = TunnelPalette.TextMuted,
                unfocusedPlaceholderColor = TunnelPalette.TextMuted,
            ),
        )
    }
}

@Composable
private fun TunnelTextButton(
    text: String,
    onClick: () -> Unit,
    enabled: Boolean = true,
) {
    Box(
        modifier = Modifier
            .heightIn(min = 44.dp)
            .clip(RoundedCornerShape(12.dp))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = MaterialTheme.typography.labelLarge,
            color = if (enabled) TunnelPalette.AccentStrong else TunnelPalette.TextMuted,
        )
    }
}

@Composable
private fun TunnelBadge(
    text: String,
    foreground: Color,
    background: Color,
    modifier: Modifier = Modifier,
) {
    Text(
        text = text,
        style = MaterialTheme.typography.labelMedium,
        color = foreground,
        modifier = modifier
            .clip(RoundedCornerShape(999.dp))
            .background(background)
            .padding(horizontal = 10.dp, vertical = 4.dp),
    )
}

@Composable
private fun InfoTile(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier = modifier
            .heightIn(min = 60.dp)
            .clip(RoundedCornerShape(16.dp))
            .background(TunnelPalette.SurfaceMuted)
            .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodySmall,
            color = TunnelPalette.TextSecondary,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = value,
            style = MaterialTheme.typography.titleMedium,
            color = TunnelPalette.TextPrimary,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun PolicyRow(label: String, value: String) {
    Row(verticalAlignment = Alignment.Top) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodyMedium,
            color = TunnelPalette.TextSecondary,
            modifier = Modifier.width(88.dp),
        )
        Spacer(Modifier.width(12.dp))
        Text(
            text = value,
            style = MaterialTheme.typography.bodyMedium,
            color = TunnelPalette.TextPrimary,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun NoteCard(text: String, warning: Boolean = false) {
    val background = if (warning) TunnelPalette.WarningSoft else TunnelPalette.SurfaceMuted
    val tint = if (warning) TunnelPalette.Warning else TunnelPalette.TextSecondary
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(background)
            .padding(12.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Icon(
            painter = painterResource(if (warning) R.drawable.ic_warning else R.drawable.ic_info),
            contentDescription = null,
            tint = tint,
            modifier = Modifier.size(18.dp),
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = text,
            style = MaterialTheme.typography.bodyMedium,
            color = if (warning) TunnelPalette.TextPrimary else TunnelPalette.TextSecondary,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun PairingNote(message: String) {
    val isError = message.contains("失败") ||
        message.contains("不可达") ||
        message.contains("异常") ||
        message.contains("请先") ||
        message.contains("无效")
    val isSuccess = message.startsWith("审批通过")
    val background = when {
        isError -> TunnelPalette.DangerSoft
        isSuccess -> TunnelPalette.SuccessSoft
        else -> TunnelPalette.InfoSoft
    }
    val foreground = when {
        isError -> TunnelPalette.Danger
        isSuccess -> TunnelPalette.Success
        else -> TunnelPalette.Info
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(background)
            .padding(12.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Icon(
            painter = painterResource(
                when {
                    isError -> R.drawable.ic_warning
                    isSuccess -> R.drawable.ic_shield_check
                    else -> R.drawable.ic_info
                },
            ),
            contentDescription = null,
            tint = foreground,
            modifier = Modifier.size(18.dp),
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = message,
            style = MaterialTheme.typography.bodyMedium,
            color = if (isError || isSuccess) foreground else TunnelPalette.TextPrimary,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun HelpStep(index: String, title: String, body: String) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(
            modifier = Modifier
                .size(26.dp)
                .background(TunnelPalette.AccentSoft, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = index,
                style = MaterialTheme.typography.labelMedium,
                color = TunnelPalette.AccentStrong,
            )
        }
        Column(Modifier.weight(1f)) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleLarge,
                color = TunnelPalette.TextPrimary,
            )
            Spacer(Modifier.height(2.dp))
            Text(
                text = body,
                style = MaterialTheme.typography.bodyMedium,
                color = TunnelPalette.TextSecondary,
            )
        }
    }
}

@Composable
private fun FaqItem(question: String, answer: String) {
    Column(Modifier.fillMaxWidth()) {
        Text(
            text = question,
            style = MaterialTheme.typography.titleLarge,
            color = TunnelPalette.TextPrimary,
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = answer,
            style = MaterialTheme.typography.bodyMedium,
            color = TunnelPalette.TextSecondary,
        )
    }
}

@Composable
private fun CaptchaDialog(
    bitmap: Bitmap?,
    isLoading: Boolean,
    imageError: String?,
    message: String,
    input: String,
    onInputChange: (String) -> Unit,
    onRefresh: () -> Unit,
    onCancel: () -> Unit,
    onConfirm: () -> Unit,
) {
    Dialog(
        onDismissRequest = onCancel,
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            dismissOnClickOutside = false,
            dismissOnBackPress = true,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .imePadding()
                .padding(horizontal = 20.dp),
            contentAlignment = Alignment.Center,
        ) {
            Column(
                modifier = Modifier
                    .widthIn(max = 340.dp)
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(24.dp))
                    .background(TunnelPalette.Surface)
                    .padding(20.dp)
                    .verticalScroll(rememberScrollState()),
            ) {
                Text(
                    text = "输入验证码",
                    style = MaterialTheme.typography.headlineMedium,
                    color = TunnelPalette.TextPrimary,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    text = message,
                    style = MaterialTheme.typography.bodyMedium,
                    color = TunnelPalette.Danger,
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    text = "多次登录失败后服务端会要求验证码，输入图中字符后重试。",
                    style = MaterialTheme.typography.bodySmall,
                    color = TunnelPalette.TextSecondary,
                )
                Spacer(Modifier.height(16.dp))
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(84.dp)
                        .clip(RoundedCornerShape(14.dp))
                        .background(TunnelPalette.SurfaceMuted)
                        .border(1.dp, TunnelPalette.Border, RoundedCornerShape(14.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    when {
                        isLoading -> CircularProgressIndicator(
                            modifier = Modifier.size(22.dp),
                            color = TunnelPalette.AccentStrong,
                            strokeWidth = 2.dp,
                        )
                        bitmap != null -> Image(
                            bitmap = bitmap.asImageBitmap(),
                            contentDescription = "验证码图片",
                            modifier = Modifier
                                .fillMaxSize()
                                .padding(6.dp),
                            contentScale = ContentScale.Fit,
                        )
                        else -> Text(
                            text = imageError ?: "验证码加载失败",
                            style = MaterialTheme.typography.bodySmall,
                            color = TunnelPalette.Danger,
                        )
                    }
                }
                Spacer(Modifier.height(8.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                ) {
                    TunnelTextButton(
                        text = "换一张",
                        onClick = onRefresh,
                        enabled = !isLoading,
                    )
                }
                Spacer(Modifier.height(4.dp))
                TunnelField(
                    value = input,
                    onValueChange = onInputChange,
                    label = "验证码",
                    placeholder = "请输入图中字符",
                    enabled = !isLoading,
                    keyboardType = KeyboardType.Text,
                    imeAction = ImeAction.Done,
                    onImeAction = onConfirm,
                )
                Spacer(Modifier.height(16.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    TunnelButton(
                        text = "取消",
                        onClick = onCancel,
                        style = TunnelButtonStyle.Secondary,
                        modifier = Modifier.weight(1f),
                    )
                    TunnelButton(
                        text = "确定",
                        onClick = onConfirm,
                        enabled = input.isNotBlank() && !isLoading,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

// ---------------------------------------------------------------------------
// Pairing / login logic (kept behaviour-compatible with the previous UI)
// ---------------------------------------------------------------------------

internal class PairingState {
    var captchaBitmap by mutableStateOf<Bitmap?>(null)
    var isCaptchaLoading by mutableStateOf(false)
    var captchaError by mutableStateOf<String?>(null)
    var captchaDialogVisible by mutableStateOf(false)
    var captchaInput by mutableStateOf("")
    var captchaErrorMessage by mutableStateOf<String?>(null)
    var pairingMessage by mutableStateOf<String?>(null)
    var isPairingLoading by mutableStateOf(false)
    var pairingSession by mutableStateOf<WebVpnGatewaySession?>(null)
    var loginStatus by mutableStateOf(PairingStepStatus.Idle)
    var gatewayStatus by mutableStateOf(PairingStepStatus.Idle)
    var approvalStatus by mutableStateOf(PairingStepStatus.Idle)

    /** 8-character verification code shown to the user (without the "PAIR-" prefix). */
    var pairHint by mutableStateOf<String?>(null)

    /** Pairing code currently in use; kept stable across retries until a token is claimed. */
    var pairCode by mutableStateOf<String?>(null)

    internal var pairingJob: Job? = null

    fun cancelCaptcha() {
        captchaDialogVisible = false
        captchaInput = ""
        captchaErrorMessage = null
        captchaError = null
        captchaBitmap = null
    }

    fun cancelPairing() {
        val job = pairingJob
        if (job != null) {
            // The job's own finally resets isPairingLoading and the loading steps,
            // so a new run can never overlap with the cancelled one.
            job.cancel()
        } else {
            isPairingLoading = false
            resetLoadingStepsOnCancel()
            pairingMessage = "已取消等待审批，可重新发起配对（沿用同一配对码）"
        }
    }
}

private fun PairingState.startLoadCaptcha(config: TunnelConfig, scope: CoroutineScope) {
    if (isCaptchaLoading || isPairingLoading) return
    isCaptchaLoading = true
    captchaError = null
    captchaInput = ""
    val snapshot = config
    scope.launch {
        try {
            val session = sessionFor(snapshot)
            captchaBitmap = null
            // Always reload the login page first so the captcha id belongs to a
            // fresh server-side session (the old page may already be consumed).
            val bytes = session.loadCaptcha(forcePage = true)
            val bitmap = withContext(Dispatchers.IO) {
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
            }
            if (bitmap != null) {
                captchaBitmap = bitmap
            } else {
                captchaError = "验证码解析失败，请重试"
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            captchaError = e.message ?: "验证码加载失败"
        } finally {
            isCaptchaLoading = false
        }
    }
}

internal fun PairingState.startCheckPairing(
    config: TunnelConfig,
    connected: Boolean,
    connecting: Boolean,
    scope: CoroutineScope,
    onConfigChange: (TunnelConfig) -> Unit,
    onSettled: () -> Unit = {},
    pendingPairCode: String? = null,
    onPairCodeChange: (String) -> Unit = {},
    onPairCodeConsumed: () -> Unit = {},
) {
    if (isPairingLoading) return
    if (connected || connecting) {
        pairingMessage = "请先断开安全隧道再重新配对"
        resetPairingSteps()
        onSettled()
        return
    }
    if (config.webvpnBaseUrl.isBlank() || config.username.isBlank() || config.password.isBlank()) {
        pairingMessage = "请先填写 WebVPN 地址、账号和密码"
        resetPairingSteps()
        onSettled()
        return
    }
    if (config.gatewayHost.isBlank()) {
        pairingMessage = "请先填写网关主机"
        resetPairingSteps()
        onSettled()
        return
    }
    if (config.clientID.isBlank()) {
        pairingMessage = "请先填写设备 ID"
        resetPairingSteps()
        onSettled()
        return
    }
    val snapshot = config
    isPairingLoading = true
    pairingMessage = "正在登录 WebVPN…"
    loginStatus = PairingStepStatus.Loading
    gatewayStatus = PairingStepStatus.Idle
    approvalStatus = PairingStepStatus.Idle
    pairingJob = scope.launch {
        runPairingCheck(
            snapshot = snapshot,
            onConfigChange = onConfigChange,
            onSettled = onSettled,
            pendingPairCode = pendingPairCode,
            onPairCodeChange = onPairCodeChange,
            onPairCodeConsumed = onPairCodeConsumed,
        )
    }
}

private fun PairingState.resetPairingSteps() {
    loginStatus = PairingStepStatus.Idle
    gatewayStatus = PairingStepStatus.Idle
    approvalStatus = PairingStepStatus.Idle
}

private fun PairingState.resetLoadingStepsOnCancel() {
    if (loginStatus == PairingStepStatus.Loading) loginStatus = PairingStepStatus.Idle
    if (gatewayStatus == PairingStepStatus.Loading) gatewayStatus = PairingStepStatus.Idle
    if (approvalStatus == PairingStepStatus.Loading) approvalStatus = PairingStepStatus.Idle
}

internal suspend fun PairingState.runPairingCheck(
    snapshot: TunnelConfig,
    onConfigChange: (TunnelConfig) -> Unit,
    onSettled: () -> Unit = {},
    pendingPairCode: String? = null,
    onPairCodeChange: (String) -> Unit = {},
    onPairCodeConsumed: () -> Unit = {},
) {
    var loggedIn = false
    var session: WebVpnGatewaySession? = null
    var cancelled = false
    try {
        session = sessionFor(snapshot)
        if (!loginWithCaptcha(session, snapshot, onConfigChange)) return
        loggedIn = true
        if (!verifyGateway(session, snapshot)) return
        pollPairingApproval(
            session = session,
            snapshot = snapshot,
            persistedPairCode = pendingPairCode,
            onConfigChange = onConfigChange,
            onPairCodeChange = onPairCodeChange,
            onPairCodeConsumed = onPairCodeConsumed,
        )
    } catch (e: CancellationException) {
        cancelled = true
        resetLoadingStepsOnCancel()
        pairingMessage = "已取消等待审批，可重新发起配对（沿用同一配对码）"
        throw e
    } catch (e: Exception) {
        markLoadingStepsFailed()
        pairingMessage = "配对失败：${e.message ?: e.javaClass.simpleName}"
    } finally {
        pairingJob = null
        if (loggedIn) {
            session?.let { finishPairingSession(it) }
        }
        isPairingLoading = false
        if (!cancelled) {
            onSettled()
        }
    }
}

private suspend fun PairingState.loginWithCaptcha(
    session: WebVpnGatewaySession,
    snapshot: TunnelConfig,
    onConfigChange: (TunnelConfig) -> Unit,
): Boolean {
    loginStatus = PairingStepStatus.Loading
    gatewayStatus = PairingStepStatus.Idle
    approvalStatus = PairingStepStatus.Idle
    val response = session.login(snapshot.username, snapshot.password, snapshot.captcha)
    if (response.success) {
        loginStatus = PairingStepStatus.Ok
        captchaDialogVisible = false
        captchaInput = ""
        captchaErrorMessage = null
        onConfigChange(snapshot.copy(captcha = ""))
        return true
    }
    loginStatus = PairingStepStatus.Failed
    val message = loginErrorMessage(response)
    pairingMessage = message
    if (response.error in CAPTCHA_ERROR_CODES) {
        captchaErrorMessage = message
        captchaInput = ""
        captchaBitmap = null
        captchaError = null
        captchaDialogVisible = true
        val loaded = try {
            // The login attempt consumed the previous captcha/page, so reload
            // the login page before fetching a new captcha image.
            val bytes = session.loadCaptcha(forcePage = true)
            withContext(Dispatchers.IO) {
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            captchaError = e.message ?: "验证码加载失败"
            null
        }
        if (loaded != null) {
            captchaBitmap = loaded
            captchaError = null
        } else if (captchaError == null) {
            captchaError = "验证码解析失败，请重试"
        }
        onConfigChange(snapshot.copy(captcha = ""))
    }
    return false
}

private suspend fun PairingState.verifyGateway(
    session: WebVpnGatewaySession,
    snapshot: TunnelConfig,
): Boolean {
    pairingMessage = "WebVPN 登录成功，正在检查登录状态…"
    if (!session.checkSession()) {
        loginStatus = PairingStepStatus.Failed
        pairingMessage = "WebVPN 登录状态校验失败，请重新登录"
        return false
    }
    pairingMessage = "WebVPN 登录状态正常，正在检查路由器状态…"
    gatewayStatus = PairingStepStatus.Loading
    val gateway = session.checkGateway(snapshot.gatewayHost, snapshot.gatewayPort)
    if (!gateway.ok) {
        gatewayStatus = PairingStepStatus.Failed
        pairingMessage = gateway.message
        return false
    }
    gatewayStatus = PairingStepStatus.Ok
    return true
}

private suspend fun PairingState.pollPairingApproval(
    session: WebVpnGatewaySession,
    snapshot: TunnelConfig,
    persistedPairCode: String?,
    onConfigChange: (TunnelConfig) -> Unit,
    onPairCodeChange: (String) -> Unit,
    onPairCodeConsumed: () -> Unit,
) {
    pairingMessage = "路由器在线，正在提交审批请求…"
    approvalStatus = PairingStepStatus.Loading
    // If this device already holds a token, verify it via signed /wv/config
    // instead of polling /wv/pair/status (which only releases tokens once).
    if (snapshot.token.isNotBlank()) {
        val verifyBackoff = PairPollBackoff(initialMs = 1_000L, maxMs = 10_000L)
        while (true) {
            when (val verified = session.verifyToken(
                snapshot.gatewayHost,
                snapshot.gatewayPort,
                snapshot.clientID,
                snapshot.token,
            )) {
                is TokenVerifyResult.Valid -> {
                    approvalStatus = PairingStepStatus.Ok
                    val nextVip = verified.policy.virtualIp?.let { normalizeVirtualIp(it) } ?: snapshot.virtualIP
                    if (nextVip != snapshot.virtualIP) {
                        onConfigChange(snapshot.copy(virtualIP = nextVip, captcha = ""))
                    }
                    consumePairingCode(session, onPairCodeConsumed)
                    pairingMessage = "审批通过，已取得访问令牌"
                    return
                }
                is TokenVerifyResult.Failed -> {
                    approvalStatus = PairingStepStatus.Failed
                    pairingMessage = verified.message
                    return
                }
                is TokenVerifyResult.Retryable -> {
                    pairingMessage = "网络波动，正在重试校验访问令牌：${verified.message}"
                    delay(verifyBackoff.nextDelayMs())
                }
                is TokenVerifyResult.Unauthorized -> {
                    // Token was revoked / device removed: fall through to a fresh pairing.
                    break
                }
            }
        }
    }
    val code = resolvePendingPairCode(persistedPairCode, pairCode)
    if (code != pairCode) {
        pairCode = code
    }
    if (code != persistedPairCode) {
        onPairCodeChange(code)
    }
    session.pairCode = code
    pairHint = derivePairHint(code)
    val strategy = PairPollStrategy(initialHint = pairHint)
    pairingMessage = "审批请求已提交，等待管理员在路由器上批准…"
    while (true) {
        val result = session.pairStatus(
            snapshot.gatewayHost,
            snapshot.gatewayPort,
            snapshot.clientID,
        )
        when (val decision = strategy.onResult(result)) {
            is PairPollDecision.Approved -> {
                strategy.pairHint?.let { pairHint = it }
                if (decision.token.isBlank()) {
                    approvalStatus = PairingStepStatus.Failed
                    pairingMessage = "路由器已通过，但返回的访问令牌为空"
                    return
                }
                approvalStatus = PairingStepStatus.Ok
                if (decision.virtualIp.isNotBlank()) {
                    onConfigChange(
                        snapshot.copy(
                            token = decision.token,
                            virtualIP = normalizeVirtualIp(decision.virtualIp) ?: snapshot.virtualIP,
                            captcha = "",
                        ),
                    )
                } else {
                    onConfigChange(snapshot.copy(token = decision.token, captcha = ""))
                }
                consumePairingCode(session, onPairCodeConsumed)
                pairingMessage = "审批通过，已取得访问令牌"
                return
            }
            is PairPollDecision.Retry -> {
                strategy.pairHint?.let { pairHint = it }
                pairingMessage = decision.message
                delay(decision.delayMs)
            }
            is PairPollDecision.Stop -> {
                strategy.pairHint?.let { pairHint = it }
                approvalStatus = PairingStepStatus.Failed
                pairingMessage = decision.message
                return
            }
        }
    }
}

/**
 * The token has been claimed (or verified): drop the persisted pending pairing
 * code so the next pairing round starts with a fresh code and hint.
 */
private fun PairingState.consumePairingCode(
    session: WebVpnGatewaySession,
    onPairCodeConsumed: () -> Unit,
) {
    pairCode = null
    pairHint = null
    session.pairCode = newPairCode()
    onPairCodeConsumed()
}

private fun PairingState.markLoadingStepsFailed() {
    if (loginStatus == PairingStepStatus.Loading) loginStatus = PairingStepStatus.Failed
    if (gatewayStatus == PairingStepStatus.Loading) gatewayStatus = PairingStepStatus.Failed
    if (approvalStatus == PairingStepStatus.Loading) approvalStatus = PairingStepStatus.Failed
}

private suspend fun PairingState.finishPairingSession(session: WebVpnGatewaySession) {
    try {
        withContext(NonCancellable) { session.logout() }
    } catch (_: Exception) {
        // 会话登出失败不覆盖已展示的配对结果，本地状态仍按原流程清理。
    }
    if (pairingSession === session) {
        pairingSession = null
    }
    if (pairingMessage?.startsWith("审批通过") == true) {
        captchaBitmap = null
        captchaError = null
        captchaDialogVisible = false
        captchaInput = ""
        captchaErrorMessage = null
    }
}

private fun PairingState.sessionFor(snapshot: TunnelConfig): WebVpnGatewaySession =
    pairingSession?.takeIf { it.baseUrlText == snapshot.webvpnBaseUrl }
        ?: WebVpnGatewaySession(snapshot.webvpnBaseUrl).also { pairingSession = it }
