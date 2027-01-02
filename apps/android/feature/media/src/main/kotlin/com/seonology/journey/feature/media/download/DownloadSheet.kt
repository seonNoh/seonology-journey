package com.seonology.journey.feature.media.download

import android.text.format.Formatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ProgressBar
import com.seonology.journey.feature.media.R
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.stateIn
import com.seonology.journey.core.designsystem.R as Design

/** [plan]이 null이면 목록을 세는 중이다. [status]는 이 화면에서 시작했거나 지금 실행 중인 작업의 상태이다. */
internal data class DownloadState(val plan: DownloadPlan? = null, val status: DownloadStatus? = null)

@HiltViewModel(assistedFactory = DownloadViewModel.Factory::class)
internal class DownloadViewModel @AssistedInject constructor(
    @Assisted private val target: DownloadTarget,
    private val handle: SavedStateHandle,
    planner: DownloadPlanner,
    private val downloads: OriginalDownloads,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(target: DownloadTarget): DownloadViewModel
    }

    val state: StateFlow<DownloadState> = combine(
        flow { emit(planner.plan(target)) }, downloads.observe(target), handle.getStateFlow(STARTED, false),
    ) { plan, status, started ->
        val running = status is DownloadStatus.Running || status is DownloadStatus.Waiting
        DownloadState(plan, status.takeIf { started || running }) // 예전에 끝난 결과는 보여 주지 않는다
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), DownloadState())

    fun start() {
        downloads.start(target)
        handle[STARTED] = true
    }

    fun stop() = downloads.cancel(target)

    /** 시트를 닫았다가 다시 열면 처음부터 묻는다. 실행 중인 작업은 계속된다. */
    fun close() {
        handle[STARTED] = false
    }

    private companion object {
        const val STARTED = "started"
    }
}

/** 원본 내려받기 시트. 여행, 앨범, 여러 장 선택에서 함께 쓴다. */
@Composable
fun DownloadSheet(target: DownloadTarget, onDismiss: () -> Unit) {
    val viewModel = hiltViewModel<DownloadViewModel, DownloadViewModel.Factory>(key = "download-${target.key}", creationCallback = { it.create(target) })
    val state by viewModel.state.collectAsStateWithLifecycle()
    val close = {
        viewModel.close()
        onDismiss()
    }
    JourneySheet(close, title = stringResource(R.string.download_title)) { DownloadBody(state, viewModel::start, viewModel::stop, close) }
}

@Composable
internal fun DownloadBody(state: DownloadState, onStart: () -> Unit, onStop: () -> Unit, onClose: () -> Unit) {
    val plan = state.plan
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).testTag("download"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        when (val status = state.status) {
            null, DownloadStatus.Canceled -> {
                if (status == DownloadStatus.Canceled) Line(stringResource(R.string.download_canceled), live = true)
                if (plan == null) {
                    Line(stringResource(R.string.download_counting))
                } else {
                    Ready(plan, onStart)
                }
            }

            is DownloadStatus.Waiting -> {
                Line(stringResource(if (status.retrying) R.string.download_waiting_retry else R.string.download_waiting), live = true)
                StopButton(onStop)
            }

            is DownloadStatus.Running -> {
                ProgressBar(
                    if (status.totalBytes == 0L) 0f else status.bytes.toFloat() / status.totalBytes, stringResource(R.string.download_running),
                    stringResource(R.string.download_progress, status.files, status.totalFiles),
                )
                Line(stringResource(R.string.download_background))
                StopButton(onStop)
            }

            is DownloadStatus.Finished -> Finished(status.result, onStart, onClose)
        }
    }
}

@Composable
private fun Ready(plan: DownloadPlan, onStart: () -> Unit) {
    if (plan.files.isEmpty()) {
        Line(stringResource(R.string.download_nothing))
    } else {
        val size = Formatter.formatShortFileSize(LocalContext.current, plan.bytes)
        Text(stringResource(R.string.download_size, plan.files.size, size), color = JourneyTheme.colors.text, style = JourneyType.bodyStrong)
        Line(stringResource(R.string.download_folder))
        Line(stringResource(R.string.download_location))
    }
    if (plan.pending > 0) Line(stringResource(R.string.download_pending, plan.pending))
    if (plan.skipped > 0) Line(stringResource(R.string.download_skipped, plan.skipped))
    if (plan.files.isNotEmpty()) {
        JourneyButton(stringResource(R.string.download_start), onStart, Modifier.fillMaxWidth().testTag("download-start"), icon = JourneyIcons.Download)
    }
}

@Composable
private fun Finished(result: DownloadResult, onStart: () -> Unit, onClose: () -> Unit) {
    when (result.stop) {
        DownloadStop.CONNECTION -> Line(stringResource(R.string.download_stop_connection), live = true)
        DownloadStop.NO_SPACE -> Line(stringResource(R.string.download_stop_space), live = true)
        null -> Unit
    }
    Line(stringResource(R.string.download_saved, result.saved), live = result.stop == null)
    if (result.existing > 0) Line(stringResource(R.string.download_existing, result.existing))
    if (result.missing > 0) Line(stringResource(R.string.download_missing, result.missing))
    if (result.failed > 0) Line(stringResource(R.string.download_failed, result.failed))
    if (result.stop != null || result.failed > 0) {
        JourneyButton(stringResource(R.string.album_retry), onStart, Modifier.fillMaxWidth().testTag("download-retry"), icon = JourneyIcons.Refresh)
    } else {
        JourneyButton(stringResource(Design.string.action_close), onClose, Modifier.fillMaxWidth(), JourneyButtonStyle.Secondary)
    }
}

@Composable
private fun StopButton(onStop: () -> Unit) =
    JourneyButton(stringResource(R.string.download_stop), onStop, Modifier.fillMaxWidth().testTag("download-stop"), JourneyButtonStyle.Secondary)

@Composable
private fun Line(text: String, live: Boolean = false) = Text(
    text, if (live) Modifier.semantics { liveRegion = LiveRegionMode.Polite } else Modifier, color = JourneyTheme.colors.textSub, style = JourneyType.sub,
)
