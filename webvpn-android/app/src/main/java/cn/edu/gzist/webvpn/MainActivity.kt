package cn.edu.gzist.webvpn

import android.graphics.Color
import android.os.Bundle
import android.webkit.CookieManager
import android.webkit.WebStorage
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.getValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import cn.edu.gzist.webvpn.ui.LoginScreen
import cn.edu.gzist.webvpn.ui.LoginViewModel
import cn.edu.gzist.webvpn.ui.PortalScreen
import cn.edu.gzist.webvpn.ui.theme.WebVpnTheme

class MainActivity : ComponentActivity() {
    private val viewModel: LoginViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT),
        )
        setContent {
            WebVpnTheme {
                val state by viewModel.uiState.collectAsStateWithLifecycle()
                val portalUrl = state.authenticatedUrl
                if (portalUrl == null) {
                    LoginScreen(
                        state = state,
                        onUsernameChange = viewModel::onUsernameChange,
                        onPasswordChange = viewModel::onPasswordChange,
                        onCaptchaChange = viewModel::onCaptchaChange,
                        onRememberAccountChange = viewModel::onRememberAccountChange,
                        onLoginClick = viewModel::login,
                        onRefreshCaptcha = viewModel::refreshCaptcha,
                        onConfirmContinue = viewModel::confirmContinueLogin,
                        onCancelConfirm = viewModel::cancelConfirmDialog,
                    )
                } else {
                    PortalScreen(
                        portalUrl = portalUrl,
                        cookies = state.sessionCookies,
                        onLogout = {
                            CookieManager.getInstance().removeAllCookies(null)
                            CookieManager.getInstance().flush()
                            WebStorage.getInstance().deleteAllData()
                            viewModel.logout()
                        },
                    )
                }
            }
        }
    }
}
