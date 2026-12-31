package cn.edu.gzist.webvpn.ui

import android.app.Application
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import cn.edu.gzist.webvpn.data.LoginPage
import cn.edu.gzist.webvpn.data.LoginResponse
import cn.edu.gzist.webvpn.data.WebVpnClient
import cn.edu.gzist.webvpn.data.WebVpnHttpException
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONException

class LoginViewModel(application: Application) : AndroidViewModel(application) {
    private val prefs = application.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val client = WebVpnClient()
    private val pageMutex = Mutex()
    private var page: LoginPage? = null
    private var captchaJob: Job? = null
    private var cooldownJob: Job? = null
    private var captchaRequestId = 0

    private val _uiState = MutableStateFlow(LoginUiState())
    val uiState: StateFlow<LoginUiState> = _uiState.asStateFlow()

    init {
        val savedUsername = prefs.getString(KEY_USERNAME, "").orEmpty()
        _uiState.value = LoginUiState(
            username = savedUsername,
            rememberAccount = savedUsername.isNotEmpty(),
        )
        viewModelScope.launch {
            runCatching { ensurePage() }
        }
    }

    fun onUsernameChange(value: String) {
        _uiState.update { it.copy(username = value, usernameError = null, errorMessage = null) }
    }

    fun onPasswordChange(value: String) {
        _uiState.update { it.copy(password = value, passwordError = null, errorMessage = null) }
    }

    fun onCaptchaChange(value: String) {
        _uiState.update { it.copy(captcha = value, captchaFieldError = null, errorMessage = null) }
    }

    fun onRememberAccountChange(checked: Boolean) {
        _uiState.update { it.copy(rememberAccount = checked) }
    }

    fun login() {
        val snapshot = _uiState.value
        if (snapshot.isLoading || snapshot.cooldownSeconds > 0) return

        val username = snapshot.username.trim()
        val captcha = snapshot.captcha.trim()
        val usernameError = if (username.isEmpty()) "请输入学号或工号" else null
        val passwordError = if (snapshot.password.isEmpty()) "请输入密码" else null
        val captchaFieldError = if (snapshot.showCaptcha && captcha.isEmpty()) "请输入验证码" else null
        if (usernameError != null || passwordError != null || captchaFieldError != null) {
            _uiState.update { current ->
                current.copy(
                    usernameError = usernameError,
                    passwordError = passwordError,
                    captchaFieldError = captchaFieldError,
                    errorMessage = null,
                    captchaFocusTick = if (captchaFieldError != null) {
                        current.captchaFocusTick + 1
                    } else {
                        current.captchaFocusTick
                    },
                )
            }
            return
        }

        _uiState.update {
            it.copy(
                isLoading = true,
                usernameError = null,
                passwordError = null,
                captchaFieldError = null,
                errorMessage = null,
            )
        }
        viewModelScope.launch {
            try {
                val currentPage = ensurePage()
                val response = client.login(
                    page = currentPage,
                    username = username,
                    password = snapshot.password,
                    captcha = if (snapshot.showCaptcha) captcha else "",
                )
                if (response.success) {
                    onLoginSuccess(response.url)
                } else {
                    handleFailure(response)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Exception) {
                handleException(error)
            } finally {
                _uiState.update { it.copy(isLoading = false) }
            }
        }
    }

    fun refreshCaptcha() {
        val state = _uiState.value
        if (!state.showCaptcha || state.captchaLoading) return
        _uiState.update { it.copy(captcha = "", captchaFieldError = null) }
        loadCaptcha()
    }

    fun confirmContinueLogin() {
        if (_uiState.value.confirmInProgress) return
        _uiState.update { it.copy(confirmInProgress = true) }
        viewModelScope.launch {
            try {
                val response = client.confirmLogin()
                if (response.success) {
                    onLoginSuccess(response.url)
                } else {
                    _uiState.update { it.copy(showConfirmDialog = false, confirmInProgress = false) }
                    handleFailure(response)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Exception) {
                _uiState.update { it.copy(showConfirmDialog = false, confirmInProgress = false) }
                handleException(error)
            }
        }
    }

    fun cancelConfirmDialog() {
        if (!_uiState.value.confirmInProgress) {
            _uiState.update { it.copy(showConfirmDialog = false) }
        }
    }

    fun logout() {
        cooldownJob?.cancel()
        cooldownJob = null
        cancelCaptchaLoad()
        page = null
        client.cookieJar.clear()
        _uiState.update {
            it.copy(
                authenticatedUrl = null,
                sessionCookies = emptyList(),
                password = "",
                captcha = "",
                showCaptcha = false,
                captchaImage = null,
                captchaLoading = false,
                captchaError = null,
                captchaFieldError = null,
                usernameError = null,
                passwordError = null,
                errorMessage = null,
                showConfirmDialog = false,
                confirmInProgress = false,
                cooldownSeconds = 0,
                isLoading = false,
            )
        }
        viewModelScope.launch {
            runCatching { ensurePage() }
        }
    }

    private suspend fun ensurePage(): LoginPage {
        page?.let { return it }
        return pageMutex.withLock {
            page ?: client.fetchLoginPage().also { page = it }
        }
    }

    private fun handleFailure(response: LoginResponse) {
        when (response.error) {
            "NEED_CONFIRM" -> _uiState.update {
                it.copy(showConfirmDialog = true, errorMessage = null)
            }

            "NEED_TWO_STEP" -> _uiState.update {
                it.copy(errorMessage = "该账号需要短信验证码二次验证，当前版本暂不支持。")
            }

            "NEED_TWO_STEP_TOTP" -> _uiState.update {
                it.copy(errorMessage = "该账号需要动态口令二次验证，当前版本暂不支持。")
            }

            "WECHAT_BINDING" -> _uiState.update {
                it.copy(errorMessage = "该账号需要绑定企业微信后才能登录，请先在网页端完成绑定。")
            }

            "WEEK_PASSWORD_FORBID" -> _uiState.update {
                it.copy(errorMessage = response.message ?: "弱密码禁止登录，请先修改密码后再试。")
            }

            "WEEK_PASSWORD_CHECK" -> _uiState.update {
                it.copy(errorMessage = response.message ?: "账号密码安全检查未通过，请先在网页端完成校验。")
            }

            "INVALID_FAILURETIME" -> _uiState.update {
                it.copy(errorMessage = response.message ?: "账号有效期已过期，请先在网页端申请延长有效期。")
            }

            "INVALID_ACCOUNT", "CAPTCHA_FAILED", "TOO_MANY_ATTEMPTS", "IP_FORBIDDEN" -> {
                val captchaError = if (response.error == "CAPTCHA_FAILED") {
                    response.message ?: "验证码错误，请重新输入"
                } else {
                    null
                }
                val banner = when (response.error) {
                    "CAPTCHA_FAILED" -> null
                    "INVALID_ACCOUNT" -> response.message ?: "账号或密码错误，请重新输入。"
                    "TOO_MANY_ATTEMPTS" -> response.message ?: "尝试次数过多，请稍后再试。"
                    "IP_FORBIDDEN" -> response.message ?: "当前网络访问被暂时限制，请稍后再试。"
                    else -> response.message
                }
                _uiState.update {
                    it.copy(
                        showCaptcha = true,
                        captcha = "",
                        captchaFieldError = captchaError,
                        errorMessage = banner,
                        captchaFocusTick = it.captchaFocusTick + 1,
                    )
                }
                if (response.error == "TOO_MANY_ATTEMPTS" || response.error == "IP_FORBIDDEN") {
                    startCooldown()
                }
                loadCaptcha()
            }

            else -> _uiState.update {
                it.copy(errorMessage = response.message ?: response.url ?: "登录失败，请稍后重试。")
            }
        }
    }

    private fun handleException(error: Exception) {
        val message = when (error) {
            is WebVpnHttpException -> "服务器返回异常（HTTP ${error.code}），请稍后重试。"
            is SocketTimeoutException -> "连接超时，请检查网络后重试。"
            is UnknownHostException, is ConnectException -> "网络连接失败，请检查网络后重试。"
            is IOException -> "网络请求失败，请检查网络后重试。"
            is JSONException -> "服务器返回数据异常，请稍后重试。"
            is IllegalArgumentException -> "登录页解析失败，请稍后重试。"
            else -> "登录失败，请稍后重试。"
        }
        _uiState.update { it.copy(errorMessage = message) }
    }

    private fun startCooldown() {
        cooldownJob?.cancel()
        cooldownJob = viewModelScope.launch {
            var remaining = COOLDOWN_SECONDS
            _uiState.update { it.copy(cooldownSeconds = remaining) }
            while (remaining > 0) {
                delay(1_000)
                remaining -= 1
                _uiState.update { it.copy(cooldownSeconds = remaining) }
            }
        }
    }

    private fun loadCaptcha() {
        cancelCaptchaLoad()
        val requestId = captchaRequestId
        _uiState.update { it.copy(captchaLoading = true, captchaError = null, captchaImage = null) }
        captchaJob = viewModelScope.launch {
            try {
                val currentPage = ensurePage()
                val bytes = client.fetchCaptcha(currentPage.captchaId)
                val bitmap = withContext(Dispatchers.Default) {
                    BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
                }
                if (bitmap == null) throw IOException("验证码图片解码失败")
                if (requestId != captchaRequestId) return@launch
                _uiState.update {
                    it.copy(captchaImage = bitmap, captchaLoading = false, captchaError = null)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                if (requestId != captchaRequestId) return@launch
                _uiState.update {
                    it.copy(captchaLoading = false, captchaImage = null, captchaError = "验证码加载失败，点击重试")
                }
            }
        }
    }

    private fun cancelCaptchaLoad() {
        captchaRequestId += 1
        captchaJob?.cancel()
        captchaJob = null
    }

    private fun onLoginSuccess(rawUrl: String?) {
        cooldownJob?.cancel()
        cooldownJob = null
        cancelCaptchaLoad()
        val state = _uiState.value
        if (state.rememberAccount) {
            prefs.edit().putString(KEY_USERNAME, state.username.trim()).apply()
        } else {
            prefs.edit().remove(KEY_USERNAME).apply()
        }
        val portalUrl = resolvePortalUrl(rawUrl)
        _uiState.update {
            it.copy(
                authenticatedUrl = portalUrl,
                sessionCookies = client.cookieJar.snapshot(),
                password = "",
                captcha = "",
                showCaptcha = false,
                captchaImage = null,
                captchaLoading = false,
                captchaError = null,
                captchaFieldError = null,
                usernameError = null,
                passwordError = null,
                errorMessage = null,
                showConfirmDialog = false,
                confirmInProgress = false,
                cooldownSeconds = 0,
                isLoading = false,
            )
        }
    }

    private fun resolvePortalUrl(rawUrl: String?): String {
        val candidate = rawUrl?.trim().orEmpty()
        if (candidate.isEmpty() || candidate.equals("null", ignoreCase = true)) {
            return WebVpnClient.DEFAULT_BASE_URL.toString()
        }
        val resolved = WebVpnClient.DEFAULT_BASE_URL.resolve(candidate)
            ?: return WebVpnClient.DEFAULT_BASE_URL.toString()
        if (!resolved.host.equals(ALLOWED_PORTAL_HOST, ignoreCase = true)) {
            return WebVpnClient.DEFAULT_BASE_URL.toString()
        }
        val secured = if (resolved.scheme == "https") {
            resolved
        } else {
            resolved.newBuilder().scheme("https").build()
        }
        return secured.toString()
    }

    companion object {
        private const val PREFS_NAME = "webvpn_prefs"
        private const val KEY_USERNAME = "remembered_username"
        private const val COOLDOWN_SECONDS = 60
        private const val ALLOWED_PORTAL_HOST = "webvpn.gzist.edu.cn"
    }
}
