package cn.edu.gzist.webvpntunnel.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TunnelViewModelTest {
    @Test
    fun initializeAppliesOnlyOncePerInstance() {
        val viewModel = TunnelViewModel()

        viewModel.initializeAutoLoginPending(true)
        // 模拟旋转后 onCreate 再次初始化：同一实例不得覆盖已有 pending。
        viewModel.initializeAutoLoginPending(false)

        assertTrue(viewModel.autoLoginPending.value)
    }

    @Test
    fun settleClearsPendingAndDoesNotRearmOnSameInstance() {
        val viewModel = TunnelViewModel()
        viewModel.initializeAutoLoginPending(true)
        viewModel.settleAutoLogin()

        // 旋转后同一 ViewModel 再次初始化，也不得重新触发自动登录。
        viewModel.initializeAutoLoginPending(true)

        assertFalse(viewModel.autoLoginPending.value)
    }

    @Test
    fun newInstanceInitializesAgainAfterProcessRecreation() {
        val first = TunnelViewModel()
        first.initializeAutoLoginPending(true)
        first.settleAutoLogin()
        assertFalse(first.autoLoginPending.value)

        val recreated = TunnelViewModel()
        recreated.initializeAutoLoginPending(true)

        assertTrue(recreated.autoLoginPending.value)
    }
}
