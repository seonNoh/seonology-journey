package com.seonology.journey.feature.media.map

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.sync.SyncEngine
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** 고른 묶음과 그 안의 사진 */
internal data class PickedCluster(val cluster: MapCluster, val items: List<MediaItem> = emptyList(), val loading: Boolean = true)

/** [start]는 처음에 보여 줄 범위이다. [ready]인데 null이면 위치가 있는 사진이 없다. */
internal data class MediaMapState(
    val ready: Boolean = false,
    val start: MapBounds? = null,
    val clusters: MapClusters = MapClusters(),
    val picked: PickedCluster? = null,
)

@HiltViewModel(assistedFactory = MediaMapViewModel.Factory::class)
internal class MediaMapViewModel @AssistedInject constructor(
    @Assisted private val tripId: String?,
    private val source: MediaMapSource,
    private val engine: SyncEngine,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): MediaMapViewModel
    }

    private val _state = MutableStateFlow(MediaMapState())
    val state: StateFlow<MediaMapState> = _state.asStateFlow()
    private val viewport = MutableStateFlow<MapViewport?>(null)

    init {
        viewModelScope.launch {
            val start = source.around(trip())
            _state.update { it.copy(ready = true, start = start) }
        }
        viewModelScope.launch {
            viewport.filterNotNull().collectLatest { view ->
                delay(SETTLE_MILLIS) // 지도를 움직이는 동안에는 요청하지 않는다
                val clusters = source.clusters(view, trip())
                _state.update { it.copy(clusters = clusters) }
            }
        }
    }

    fun show(view: MapViewport) {
        viewport.value = view
    }

    fun pick(cluster: MapCluster) {
        val zoom = viewport.value?.zoom ?: return
        _state.update { it.copy(picked = PickedCluster(cluster)) }
        viewModelScope.launch {
            val items = source.photos(cluster, zoom, trip())
            _state.update { if (it.picked?.cluster == cluster) it.copy(picked = PickedCluster(cluster, items, loading = false)) else it }
        }
    }

    fun unpick() = _state.update { it.copy(picked = null) }

    /** 인터넷 없이 만든 여행은 전송한 뒤 번호가 바뀐다. */
    private suspend fun trip(): String? = tripId?.let { engine.idAliases.first()[it] ?: it }

    private companion object {
        const val SETTLE_MILLIS = 250L
    }
}
