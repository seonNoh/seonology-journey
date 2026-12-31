package com.seonology.journey.core.designsystem

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.withTimeoutOrNull

/** 되돌리기 알림이 떠 있는 시간(밀리초). 지연 삭제의 대기 시간도 이 값을 쓴다. */
const val UNDO_MILLIS = 5_000L

/**
 * 되돌리기 알림을 띄우고 기다린다. 버튼을 누르면 true, 시간이 지나거나 새 알림으로 바뀌면 false이다.
 * 먼저 떠 있던 알림은 바로 닫는다.
 */
suspend fun SnackbarHostState.showUndo(message: String, actionLabel: String, durationMillis: Long = UNDO_MILLIS): Boolean {
    currentSnackbarData?.dismiss()
    val result = withTimeoutOrNull(durationMillis) {
        showSnackbar(message = message, actionLabel = actionLabel, duration = SnackbarDuration.Indefinite)
    }
    return result == SnackbarResult.ActionPerformed
}

@Composable
fun JourneySnackbarHost(state: SnackbarHostState, modifier: Modifier = Modifier) {
    SnackbarHost(state, modifier) { data ->
        JourneySnackbar(data.visuals.message, Modifier.padding(JourneySpace.page), data.visuals.actionLabel, onAction = data::performAction)
    }
}

@Composable
fun JourneySnackbar(message: String, modifier: Modifier = Modifier, actionLabel: String? = null, onAction: () -> Unit = {}) {
    val c = JourneyTheme.colors
    val action: @Composable () -> Unit = {
        if (actionLabel != null) {
            Box(
                Modifier.testTag("snackbar-action").heightIn(min = JourneySpace.touch).clip(JourneyShape.input)
                    .clickable(role = Role.Button, onClick = onAction).padding(horizontal = 12.dp),
                contentAlignment = Alignment.Center,
            ) { Text(actionLabel, color = c.brandText, style = JourneyType.subStrong) }
        }
    }
    val box = modifier.widthIn(max = 560.dp).floating(JourneyShape.button, c.bgRaised, c).heightIn(min = JourneySpace.touch)
    if (isLargeText()) {
        Column(box.padding(start = 16.dp, end = 4.dp, top = 12.dp), horizontalAlignment = Alignment.End) {
            Text(message, Modifier.fillMaxWidth().padding(end = 12.dp, bottom = 12.dp), color = c.text, style = JourneyType.sub, fontWeight = FontWeight.Medium)
            action()
        }
    } else {
        Row(box.padding(start = 16.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                message,
                Modifier.weight(1f, fill = false).padding(top = 12.dp, bottom = 12.dp, end = 12.dp),
                color = c.text, style = JourneyType.sub, fontWeight = FontWeight.Medium,
            )
            action()
        }
    }
}

/** 전송 대기, 전송 중, 확인 필요 */
enum class SyncBadgeState { Pending, Sending, Attention }

/** [count]가 0이면 건수를 쓰지 않는다. */
@Composable
fun SyncBadge(state: SyncBadgeState, modifier: Modifier = Modifier, count: Int = 0) {
    val c = JourneyTheme.colors
    val label = stringResource(
        when (state) {
            SyncBadgeState.Pending -> R.string.sync_pending
            SyncBadgeState.Sending -> R.string.sync_sending
            SyncBadgeState.Attention -> R.string.sync_attention
        },
    )
    Pill(if (count > 0) "$label $count" else label, c.bgWeak, c.textSub, modifier) {
        when (state) {
            SyncBadgeState.Pending -> JourneyIcon(JourneyIcons.Clock, null, size = 16.dp, tint = c.iconSoft)
            SyncBadgeState.Sending -> SendingIcon()
            SyncBadgeState.Attention -> JourneyIcon(JourneyIcons.Warning, null, size = 16.dp, tint = c.warning)
        }
    }
}

@Composable
private fun SendingIcon() {
    val angle = rememberInfiniteTransition(label = "sending")
        .animateFloat(0f, 360f, infiniteRepeatable(tween(1_000, easing = LinearEasing)), label = "angle")
    JourneyIcon(
        JourneyIcons.Refresh,
        contentDescription = null,
        modifier = Modifier.graphicsLayer { rotationZ = angle.value },
        size = 16.dp,
        tint = JourneyTheme.colors.brandText,
    )
}

/** 인터넷이 없을 때 화면 위쪽에 둔다. [waiting]은 전송을 기다리는 변경의 수이다. */
@Composable
fun OfflineBanner(modifier: Modifier = Modifier, waiting: Int = 0) {
    val c = JourneyTheme.colors
    Row(
        modifier.fillMaxWidth().background(c.bgWeak, JourneyShape.input).heightIn(min = JourneySpace.touch)
            .padding(horizontal = 12.dp, vertical = 8.dp)
            .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        JourneyIcon(JourneyIcons.CloudOff, contentDescription = null, size = 20.dp, tint = c.textSub)
        Text(
            if (waiting > 0) stringResource(R.string.offline_waiting, waiting) else stringResource(R.string.offline),
            color = c.text,
            style = JourneyType.sub,
        )
    }
}

/** 되돌릴 수 없는 일을 하기 전에 묻는 창. [destructive]이면 확인 버튼을 오류색으로 쓴다. */
@Composable
fun ConfirmDialog(
    title: String,
    confirmLabel: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    message: String? = null,
    dismissLabel: String = stringResource(R.string.action_cancel),
    destructive: Boolean = false,
) {
    val c = JourneyTheme.colors
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = {
            JourneyButton(
                confirmLabel,
                onConfirm,
                Modifier.testTag("confirm-ok"),
                if (destructive) JourneyButtonStyle.Danger else JourneyButtonStyle.Primary,
            )
        },
        modifier = modifier,
        dismissButton = { JourneyButton(dismissLabel, onDismiss, Modifier.testTag("confirm-cancel"), JourneyButtonStyle.Secondary) },
        title = { Text(title, style = JourneyType.title) },
        text = message?.let { { Text(it, style = JourneyType.body) } },
        shape = JourneyShape.card,
        containerColor = c.bgRaised,
        titleContentColor = c.text,
        textContentColor = c.textSub,
        tonalElevation = 0.dp,
    )
}
