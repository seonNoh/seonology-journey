package com.seonology.journey.feature.media.uploads

import android.text.format.Formatter
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.ProgressBar
import com.seonology.journey.core.designsystem.ProgressTone
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.feature.media.MediaNavigation
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.UploadsKey
import com.seonology.journey.feature.media.cleanup.OrganizeBar
import kotlin.math.ceil

/** 올리는 중인 파일 */
fun EntryProviderScope<NavKey>.uploadsEntries(nav: MediaNavigation) {
    entry<UploadsKey> { UploadsRoute(nav.back) }
}

@Composable
private fun UploadsRoute(onBack: () -> Unit, viewModel: UploadsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    UploadsScreen(state, onBack, viewModel::retry, viewModel::pause, viewModel::allowMetered, viewModel::cancel, viewModel::sendNow)
}

@Composable
internal fun UploadsScreen(
    state: UploadsState,
    onBack: () -> Unit,
    onRetry: (List<UploadRow>) -> Unit,
    onPause: (List<UploadRow>, Boolean) -> Unit,
    onAllowMetered: (List<UploadRow>, Boolean) -> Unit,
    onCancel: (UploadRow) -> Unit,
    onSendNow: (List<UploadRow>) -> Unit = {},
) {
    val context = LocalContext.current
    var cancelling by rememberSaveable { mutableStateOf<String?>(null) }

    /** 모바일 데이터로 보낼 파일. 빈 목록이면 모두이고, null이면 묻지 않는다. */
    var metering by rememberSaveable { mutableStateOf<List<String>?>(null) }

    /** 모바일 데이터를 허용한 뒤 「지금 올리기」까지 실행할지 */
    var sendingNow by rememberSaveable { mutableStateOf(false) }
    fun ask(ids: List<String>, now: Boolean = false) {
        metering = ids
        sendingNow = now
    }

    Column(Modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        OrganizeBar(stringResource(R.string.organize_uploads_title), onBack)
        LazyColumn(Modifier.fillMaxSize().testTag("uploads"), contentPadding = PaddingValues(bottom = LocalFloatingSpace.current)) {
            if (state.rows.isEmpty()) {
                if (!state.loading) item("empty") { EmptyState(stringResource(R.string.organize_uploads_empty), icon = JourneyIcons.CloudUpload) }
                return@LazyColumn
            }
            item("actions") {
                Actions(state, onRetry, onPause, onMetered = { ask(emptyList()) }) { if (state.asking.isEmpty()) onSendNow(emptyList()) else ask(emptyList(), now = true) }
            }
            UploadStatus.entries.forEach { status ->
                val rows = state.rows.filter { it.status == status }
                if (rows.isEmpty()) return@forEach
                item("title-$status") {
                    SectionHeader(stringResource(R.string.organize_uploads_section, stringResource(status.label()), rows.size), Modifier.padding(horizontal = JourneySpace.page))
                }
                items(rows, key = { it.item.id }) { row ->
                    UploadRowView(
                        row = row,
                        unmetered = state.device.unmetered,
                        onRetry = { onRetry(listOf(row)) },
                        onPause = { onPause(listOf(row), it) },
                        onAllowMetered = { allow -> if (allow) ask(listOf(row.item.id)) else onAllowMetered(listOf(row), false) },
                        onCancel = { cancelling = row.item.id },
                    )
                }
            }
        }
    }

    metering?.let { ids ->
        val rows = (if (sendingNow) state.asking else state.metered).filter { ids.isEmpty() || it.item.id in ids }
        LaunchedEffect(rows.isEmpty()) { if (rows.isEmpty()) metering = null } // 그사이 와이파이에 연결됐거나 모두 보냈다
        if (rows.isEmpty()) return@let
        val bytes = rows.sumOf { (it.item.byteSize - it.item.sentBytes).coerceAtLeast(0) }
        ConfirmDialog(
            title = stringResource(R.string.organize_metered_title),
            confirmLabel = stringResource(R.string.organize_metered_allow),
            onConfirm = {
                metering = null
                if (sendingNow) onSendNow(rows) else onAllowMetered(rows, true)
            },
            onDismiss = { metering = null },
            message = stringResource(R.string.organize_metered_message, rows.size, Formatter.formatShortFileSize(context, bytes)),
        )
    }
    state.rows.find { it.item.id == cancelling }?.let { row ->
        ConfirmDialog(
            title = stringResource(R.string.organize_cancel_title),
            confirmLabel = stringResource(R.string.organize_cancel_confirm),
            onConfirm = {
                cancelling = null
                onCancel(row)
            },
            onDismiss = { cancelling = null },
            message = stringResource(R.string.organize_cancel_message),
            dismissLabel = stringResource(R.string.organize_cancel_keep),
            destructive = true,
        )
    }
}

@Composable
private fun Actions(
    state: UploadsState,
    onRetry: (List<UploadRow>) -> Unit,
    onPause: (List<UploadRow>, Boolean) -> Unit,
    onMetered: () -> Unit,
    onSendNow: () -> Unit,
) {
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (state.sendable.isNotEmpty()) {
            JourneyButton(stringResource(R.string.organize_send_now), onSendNow, Modifier.testTag("send-now"), icon = JourneyIcons.CloudUpload)
        }
        if (state.running.isNotEmpty()) {
            JourneyButton(
                stringResource(R.string.organize_pause_all), { onPause(state.running, true) }, Modifier.testTag("pause-all"),
                JourneyButtonStyle.Secondary, JourneyIcons.Pause,
            )
        }
        if (state.paused.isNotEmpty()) {
            JourneyButton(
                stringResource(R.string.organize_resume_all), { onPause(state.paused, false) }, Modifier.testTag("resume-all"),
                JourneyButtonStyle.Secondary, JourneyIcons.Play,
            )
        }
        if (state.retryable.isNotEmpty()) {
            JourneyButton(
                stringResource(R.string.organize_retry_failed), { onRetry(state.retryable) }, Modifier.testTag("retry-failed"),
                JourneyButtonStyle.Secondary, JourneyIcons.Refresh,
            )
        }
        if (state.metered.isNotEmpty()) {
            JourneyButton(stringResource(R.string.organize_metered_all), onMetered, Modifier.testTag("allow-metered"), JourneyButtonStyle.Secondary)
        }
    }
}

@Composable
private fun UploadRowView(
    row: UploadRow,
    unmetered: Boolean,
    onRetry: () -> Unit,
    onPause: (Boolean) -> Unit,
    onAllowMetered: (Boolean) -> Unit,
    onCancel: () -> Unit,
) {
    val context = LocalContext.current
    val kind = stringResource(row.kind.label())
    val name = row.name ?: kind
    val state = row.stateText()
    Column(Modifier.fillMaxWidth().testTag("upload-${row.item.id}")) {
        ListRow(
            title = kind,
            subtitle = listOfNotNull(row.name, state).joinToString("\n"),
            subtitleLines = 4,
            icon = if (row.kind == UploadKind.PHOTO || row.kind == UploadKind.POSTER) JourneyIcons.Image else JourneyIcons.Video,
            trailing = {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    when {
                        row.canRetry -> JourneyIconButton(JourneyIcons.Refresh, stringResource(R.string.organize_retry_one, name), onRetry)
                        row.status == UploadStatus.PAUSED ->
                            JourneyIconButton(JourneyIcons.Play, stringResource(R.string.organize_resume_one, name), { onPause(false) })
                        row.status != UploadStatus.FAILED ->
                            JourneyIconButton(JourneyIcons.Pause, stringResource(R.string.organize_pause_one, name), { onPause(true) })
                    }
                    JourneyIconButton(JourneyIcons.Close, stringResource(R.string.organize_cancel_one, name), onCancel)
                }
            },
        )
        if (row.status == UploadStatus.SENDING || row.item.sentBytes > 0) {
            val sent = stringResource(
                R.string.organize_sent_of, Formatter.formatShortFileSize(context, row.item.sentBytes), Formatter.formatShortFileSize(context, row.item.byteSize),
            )
            ProgressBar(
                row.progress, sent, row.remainingMs?.let { remainingText(it) } ?: stringResource(R.string.organize_percent, (row.progress * 100).toInt()),
                Modifier.padding(start = 68.dp, end = JourneySpace.page, bottom = 12.dp),
                if (row.status == UploadStatus.FAILED) ProgressTone.Error else ProgressTone.Brand,
            )
        }
        if (!unmetered && row.canAllowMetered) {
            JourneyButton(stringResource(R.string.organize_metered_allow), { onAllowMetered(true) }, Modifier.padding(start = 52.dp), JourneyButtonStyle.Ghost)
        } else if (row.item.allowMetered && row.status != UploadStatus.FAILED) {
            JourneyButton(stringResource(R.string.organize_wifi_only), { onAllowMetered(false) }, Modifier.padding(start = 52.dp), JourneyButtonStyle.Ghost)
        }
    }
}

private fun UploadStatus.label() = when (this) {
    UploadStatus.SENDING -> R.string.organize_status_sending
    UploadStatus.FAILED -> R.string.organize_status_failed
    UploadStatus.WAITING -> R.string.organize_status_waiting
    UploadStatus.PAUSED -> R.string.organize_status_paused
}

private fun UploadKind.label() = when (this) {
    UploadKind.PHOTO -> R.string.organize_kind_photo
    UploadKind.VIDEO -> R.string.organize_kind_video
    UploadKind.POSTER -> R.string.organize_kind_poster
    UploadKind.PLAYBACK -> R.string.organize_kind_playback
    UploadKind.PREVIEW -> R.string.organize_kind_preview
    UploadKind.MOTION -> R.string.organize_kind_motion
}

@Composable
private fun UploadRow.stateText(): String = when (status) {
    UploadStatus.SENDING -> stringResource(R.string.organize_status_sending)
    UploadStatus.PAUSED -> stringResource(R.string.organize_status_paused)
    UploadStatus.FAILED -> when (val error = item.lastError) {
        "file_missing" -> stringResource(R.string.organize_error_missing)
        "file_denied" -> stringResource(R.string.organize_error_denied)
        "file_changed" -> stringResource(R.string.organize_error_changed)
        "unsupported_type" -> stringResource(R.string.organize_error_type)
        null -> stringResource(R.string.organize_error_unknown)
        else -> stringResource(R.string.organize_error_code, error)
    }
    UploadStatus.WAITING -> stringResource(
        when (wait ?: UploadWait.TURN) {
            UploadWait.NETWORK -> R.string.organize_wait_network
            UploadWait.WIFI_AND_CHARGING -> R.string.organize_wait_wifi_charging
            UploadWait.WIFI -> R.string.organize_wait_wifi
            UploadWait.CHARGING -> R.string.organize_wait_charging
            UploadWait.RETRY -> R.string.organize_wait_retry
            UploadWait.TURN -> R.string.organize_wait_turn
        },
    )
}

/** 분 단위로 올림한다. */
@Composable
private fun remainingText(millis: Long): String {
    val minutes = ceil(millis / 60_000.0).toInt().coerceAtLeast(1)
    return if (minutes < 60) stringResource(R.string.organize_left_minutes, minutes)
    else stringResource(R.string.organize_left_hours, minutes / 60, minutes % 60)
}
