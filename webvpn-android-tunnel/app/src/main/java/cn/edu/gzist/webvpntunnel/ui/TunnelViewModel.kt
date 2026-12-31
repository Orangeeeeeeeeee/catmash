package cn.edu.gzist.webvpntunnel.ui

import androidx.lifecycle.ViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

// ref: reviewer.done.md L2-1 —— 自动登录 pending 放入 Activity 级 ViewModel：
// 旋转复用同一实例（仅初始化一次，不重复触发），进程死亡/新 Activity 会重建并重新自动登录。
class TunnelViewModel : ViewModel() {
    private var initialized = false
    private val _autoLoginPending = MutableStateFlow(false)
    val autoLoginPending: StateFlow<Boolean> = _autoLoginPending.asStateFlow()

    /**
     * 每个 ViewModel 实例只在首次创建时按冷启动语义初始化一次；
     * 旋转后再次调用不会覆盖运行中/已完成的 pending 状态。
     */
    fun initializeAutoLoginPending(pending: Boolean) {
        if (initialized) return
        initialized = true
        _autoLoginPending.value = pending
    }

    /**
     * 配对流程正常结束（或输入校验提前返回）后清除自动登录 pending；
     * 协程被旋转取消时不得调用，以便新的 Composition 继续触发一次自动登录。
     */
    fun settleAutoLogin() {
        _autoLoginPending.value = false
    }
}
