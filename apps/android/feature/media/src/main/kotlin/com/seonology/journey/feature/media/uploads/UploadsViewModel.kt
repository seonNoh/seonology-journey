package com.seonology.journey.feature.media.uploads

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.UploadDao
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import javax.inject.Inject

internal data class UploadsState(val rows: List<UploadRow> = emptyList(), val device: DeviceConditions = DeviceConditions(), val loading: Boolean = true) {
    /** 모바일 데이터로 보낼 수 있는 파일. 와이파이에 연결되어 있으면 묻지 않는다. */
    val metered: List<UploadRow> get() = if (device.unmetered) emptyList() else rows.filter { it.canAllowMetered }
    /** 「지금 올리기」로 보낼 수 있는 파일. 모바일 데이터에서는 동영상 원본을 뺀다. */
    val sendable: List<UploadRow>
        get() = if (!device.online) emptyList() else rows.filter { it.status == UploadStatus.WAITING && (device.unmetered || !it.item.needsCharging) }

    /** [sendable] 가운데 모바일 데이터를 쓸지 먼저 물어야 하는 파일 */
    val asking: List<UploadRow> get() = metered.filter { it.status == UploadStatus.WAITING }
    val running: List<UploadRow> get() = rows.filter { it.status == UploadStatus.SENDING || it.status == UploadStatus.WAITING }
    val paused: List<UploadRow> get() = rows.filter { it.status == UploadStatus.PAUSED }
    val retryable: List<UploadRow> get() = rows.filter { it.canRetry }
}

@HiltViewModel
internal class UploadsViewModel @Inject constructor(uploads: UploadDao, device: UploadDevice, private val control: UploadControl) : ViewModel() {
    private val speed = UploadSpeed()

    /** 멈춘 전송을 「기다리는 중」으로 바꾸고 다시 보낼 시각이 지난 것을 반영한다. */
    private val tick: Flow<Unit> = flow {
        while (true) {
            emit(Unit)
            delay(TICK_MILLIS)
        }
    }

    val state: StateFlow<UploadsState> = combine(uploads.observeActive(), device.conditions, tick) { items, conditions, _ ->
        val now = System.currentTimeMillis()
        speed.observe(items, now)
        UploadsState(UploadRows.build(items, conditions, speed, now), conditions, loading = false)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), UploadsState())

    fun retry(rows: List<UploadRow>) = act(rows) { control.retry(it) }
    fun pause(rows: List<UploadRow>, paused: Boolean) = act(rows) { control.setPaused(it, paused) }
    fun allowMetered(rows: List<UploadRow>, allow: Boolean) = act(rows) { control.allowMetered(it, allow) }

    /** [allowed]는 사람이 모바일 데이터를 허용한 파일이다. 와이파이에 연결되어 있으면 비어 있다. */
    fun sendNow(allowed: List<UploadRow>) {
        val metered = !state.value.device.unmetered
        viewModelScope.launch {
            if (allowed.isNotEmpty()) control.allowMetered(allowed.map { it.item.id }, true)
            control.sendNow(metered)
        }
    }

    fun cancel(row: UploadRow) {
        viewModelScope.launch { control.cancel(row.item.mediaId) }
    }

    private fun act(rows: List<UploadRow>, change: suspend (List<String>) -> Unit) {
        val ids = rows.map { it.item.id }
        if (ids.isNotEmpty()) viewModelScope.launch { change(ids) }
    }

    private companion object {
        const val TICK_MILLIS = 5_000L
    }
}
