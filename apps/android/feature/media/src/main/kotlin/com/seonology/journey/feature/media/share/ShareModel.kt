package com.seonology.journey.feature.media.share

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.ShareLink
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.Instant

/**
 * [links]가 null이면 불러오는 중이거나 불러오지 못한 것이다.
 * [made]는 방금 만든 링크의 주소이며 이 화면이 닫히면 버린다. `SavedStateHandle`은 디스크에 저장되므로 쓰지 않는다.
 */
internal data class ShareState(
    val links: List<ShareLink>? = null,
    val loadFailure: ShareFailure? = null,
    val busy: Boolean = false,
    val failure: ShareFailure? = null,
    val made: ShareUrl? = null,
    val madeWithoutUrl: Boolean = false,
    val stopped: Boolean = false,
)

/** [target]이 null이면 모든 링크를, 아니면 그 여행이나 앨범의 사용 중인 링크만 보여 준다. */
@HiltViewModel(assistedFactory = ShareViewModel.Factory::class)
internal class ShareViewModel @AssistedInject constructor(@Assisted private val target: ShareTarget?, private val shares: ShareLinks) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(target: ShareTarget?): ShareViewModel
    }

    private val _state = MutableStateFlow(ShareState())
    val state: StateFlow<ShareState> = _state.asStateFlow()
    private var madeId: String? = null
    private var loading: Job? = null

    /** 링크를 만들거나 중지하기 전에 시작한 조회의 결과가 나중에 와서 화면을 되돌리지 않도록 앞의 조회를 취소한다. */
    fun load() {
        loading?.cancel()
        loading = viewModelScope.launch {
            try {
                val all = shares.list()
                val id = target?.let { shares.current(it.id) }
                val shown = if (target == null || id == null) all else all.filter { it.belongsTo(target, id) && it.status(Instant.now()) == LinkStatus.ACTIVE }
                _state.update { it.copy(links = shown, loadFailure = null) }
            } catch (e: ShareException) {
                _state.update { it.copy(loadFailure = e.reason) }
            }
        }
    }

    fun create(options: ShareOptions) {
        val target = target ?: return
        act {
            val made = shares.create(target, options)
            madeId = made.link.id
            _state.update { it.copy(made = made.url, madeWithoutUrl = made.url == null, links = listOf(made.link) + it.links.orEmpty()) }
            load()
        }
    }

    fun revoke(id: String) = act {
        shares.revoke(id)
        if (madeId == id) forget()
        _state.update { it.copy(stopped = true, links = it.links?.mapNotNull { link -> if (link.id == id) link.revoked() else link }) }
        load()
    }

    /** 시트를 닫으면 주소를 버린다. */
    fun forget() {
        madeId = null
        _state.update { it.copy(made = null, madeWithoutUrl = false) }
    }

    /** 앨범과 여행의 시트에는 사용 중인 링크만 남긴다. */
    private fun ShareLink.revoked() = if (target == null) copy(revokedAt = Instant.now().toString()) else null

    private fun act(block: suspend () -> Unit) {
        if (_state.value.busy) return
        _state.update { it.copy(busy = true, failure = null, stopped = false) }
        viewModelScope.launch {
            try {
                block()
            } catch (e: ShareException) {
                _state.update { it.copy(failure = e.reason) }
                // 답을 받지 못했어도 서버가 처리했을 수 있다.
                load()
            } finally {
                _state.update { it.copy(busy = false) }
            }
        }
    }
}
