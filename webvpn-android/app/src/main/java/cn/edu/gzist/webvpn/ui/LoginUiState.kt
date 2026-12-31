package cn.edu.gzist.webvpn.ui

import android.graphics.Bitmap
import okhttp3.Cookie

data class LoginUiState(
    val username: String = "",
    val password: String = "",
    val captcha: String = "",
    val rememberAccount: Boolean = false,
    val showCaptcha: Boolean = false,
    val captchaImage: Bitmap? = null,
    val captchaLoading: Boolean = false,
    val captchaError: String? = null,
    val isLoading: Boolean = false,
    val errorMessage: String? = null,
    val usernameError: String? = null,
    val passwordError: String? = null,
    val captchaFieldError: String? = null,
    val cooldownSeconds: Int = 0,
    val showConfirmDialog: Boolean = false,
    val confirmInProgress: Boolean = false,
    val authenticatedUrl: String? = null,
    val sessionCookies: List<Cookie> = emptyList(),
    val captchaFocusTick: Int = 0,
)
