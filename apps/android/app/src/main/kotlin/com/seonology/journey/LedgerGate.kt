package com.seonology.journey

import android.view.Window
import android.view.WindowManager
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.withResumed
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.LocalFloatingSpace

/**
 * 창의 `FLAG_SECURE`. 화면이 바뀌는 동안에는 잠그는 화면이 둘 보일 수 있으므로 수를 세고, 마지막 화면이 사라지면 해제한다.
 * 시트와 대화 상자는 창이 따로 있으며, 열릴 때 이 창의 값을 따른다(`SecureFlagPolicy.Inherit`).
 */
class SecureWindow(private val window: Window) {
    private var screens = 0

    fun hold() {
        if (screens++ == 0) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
    }

    fun release() {
        if (--screens == 0) window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
    }
}

/** 화면이 가계부 잠금을 따르는 데 필요한 값 */
data class LedgerGate(
    val enabled: Boolean,
    val unlocked: Boolean,
    val window: SecureWindow,
    val problem: UnlockProblem? = null,
    val onUnlock: () -> Unit = {},
    val onOpenSettings: () -> Unit = {},
    /** 잠겨 있으면 본인 확인을 마친 뒤에 넘겨받은 함수를 실행한다. */
    val confirm: (() -> Unit) -> Unit = { it() },
)

/** [key]가 잠그는 화면이면 본인을 확인할 때까지 내용 대신 [LockedScreen]을 보여 준다. 잠금을 껐으면 [content]만 그린다. */
@Composable
fun LedgerGuard(key: NavKey, gate: LedgerGate, content: @Composable () -> Unit) {
    val lockable = key.lockable
    if (gate.enabled && lockable) {
        DisposableEffect(gate.window) {
            gate.window.hold()
            onDispose { gate.window.release() }
        }
    }
    val locked = gate.enabled && !gate.unlocked
    // 5분이 지나 잠기면 내용을 화면에서 빼되, 보던 목록과 입력하던 값은 남겨 두었다가 풀면 이어서 보여 준다.
    val kept = rememberSaveableStateHolder()
    if (locked && lockable) {
        LockedScreen(gate.problem, onUnlock = gate.onUnlock, onOpenSettings = gate.onOpenSettings)
    } else {
        kept.SaveableStateProvider("content") {
            val hidden = LocalAmountsHidden.current || locked && key.hidesAmountsWhileLocked
            CompositionLocalProvider(LocalAmountsHidden provides hidden, content = content)
        }
    }
}

/** 처음 나올 때 한 번은 누르지 않아도 본인 확인 창을 띄운다. 취소하면 버튼을 눌러야 다시 나온다. */
@Composable
fun LockedScreen(problem: UnlockProblem?, onUnlock: () -> Unit, modifier: Modifier = Modifier, onOpenSettings: () -> Unit = {}) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var asked by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(lifecycle) {
        if (asked) return@LaunchedEffect
        lifecycle.withResumed {
            asked = true
            onUnlock()
        }
    }
    val noScreenLock = problem == UnlockProblem.NoScreenLock
    Box(modifier.fillMaxSize().testTag("ledger-locked"), contentAlignment = Alignment.Center) {
        EmptyState(
            title = stringResource(R.string.lock_locked_title),
            modifier = Modifier.verticalScroll(rememberScrollState()).padding(bottom = LocalFloatingSpace.current),
            description = when (problem) {
                null -> stringResource(R.string.lock_locked_hint)
                UnlockProblem.NoScreenLock -> stringResource(R.string.lock_no_screen_lock)
                is UnlockProblem.Failed -> problem.message
            },
            icon = JourneyIcons.Lock,
            actionLabel = stringResource(if (noScreenLock) R.string.lock_open_settings else R.string.lock_unlock),
            onAction = if (noScreenLock) onOpenSettings else onUnlock,
        )
    }
}
