package cn.edu.gzist.webvpntunnel.ui

import cn.edu.gzist.webvpntunnel.tunnel.TunnelConfig
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

class PairingRecoveryTest {
    @Test
    fun invalidWebVpnUrlBecomesRecoverableErrorAndResetsLoading() = runBlocking {
        val state = PairingState()
        state.isPairingLoading = true
        var settled = 0

        state.runPairingCheck(
            snapshot = TunnelConfig(
                webvpnBaseUrl = "not-a-valid-url",
                username = "20260001",
                password = "secret",
                gatewayHost = "10.0.0.10",
                clientID = "android-12345678",
            ),
            onConfigChange = {},
            onSettled = { settled += 1 },
        )

        assertEquals("配对失败：WebVPN 地址格式不正确", state.pairingMessage)
        assertFalse(state.isPairingLoading)
        assertEquals(1, settled)
    }

    @Test
    fun validationFailureSettlesPendingWithoutEnteringLoading() {
        val state = PairingState()
        var settled = 0

        state.startCheckPairing(
            config = TunnelConfig(username = "", password = ""),
            connected = false,
            connecting = false,
            scope = CoroutineScope(Dispatchers.Unconfined),
            onConfigChange = {},
            onSettled = { settled += 1 },
        )

        assertEquals("请先填写 WebVPN 地址、账号和密码", state.pairingMessage)
        assertFalse(state.isPairingLoading)
        assertEquals(1, settled)
    }

    @Test
    fun loadingGuardDoesNotConsumePendingTwice() {
        val state = PairingState()
        state.isPairingLoading = true
        var settled = 0

        state.startCheckPairing(
            config = TunnelConfig(username = "20260001", password = "secret"),
            connected = false,
            connecting = false,
            scope = CoroutineScope(Dispatchers.Unconfined),
            onConfigChange = {},
            onSettled = { settled += 1 },
        )

        assertNull(state.pairingMessage)
        assertEquals(0, settled)
    }
}
