package com.seonology.journey.feature.places.nearby

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.feature.places.PlacesRepository
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject
import javax.inject.Singleton

data class Dismissed(val key: Long, val placeId: String, val name: String)

/**
 * 추천에서 14일 동안 빼기. 세 추천 화면이 함께 쓴다.
 *
 * 서버에 제외를 취소하는 주소가 없으므로 5초 동안 화면에서만 숨긴 뒤에 보낸다. 그사이에 화면을 떠나도 보낸다.
 * 보내지 못하면 다시 보여 주고 [failures]로 알린다.
 */
@Singleton
class Dismissals internal constructor(private val repository: PlacesRepository, private val scope: CoroutineScope) {
    @Inject
    constructor(repository: PlacesRepository) : this(repository, CoroutineScope(SupervisorJob() + Dispatchers.Default))

    private class Pending(val item: Dismissed, val timer: Job)

    private var pending: Pending? = null
    private var lastKey = 0L

    private val _current = MutableStateFlow<Dismissed?>(null)

    /** 지금 되돌릴 수 있는 것 */
    val current: StateFlow<Dismissed?> = _current.asStateFlow()

    private val _hidden = MutableStateFlow<Set<String>>(emptySet())

    /** 목록에서 뺄 장소의 번호. 저장된 추천에는 뺀 곳이 남아 있으므로 보낸 뒤에도 유지한다. */
    val hidden: StateFlow<Set<String>> = _hidden.asStateFlow()

    private val _failures = MutableSharedFlow<Dismissed>(extraBufferCapacity = 4)
    val failures: SharedFlow<Dismissed> = _failures.asSharedFlow()

    @Synchronized
    fun dismiss(placeId: String, name: String) {
        if (placeId in _hidden.value) return
        pending?.let { finish(it) } // 새로 빼면 앞의 것은 바로 보낸다
        val item = Dismissed(++lastKey, placeId, name)
        _hidden.update { it + placeId }
        pending = Pending(item, scope.launch { delay(UNDO_MILLIS); expire(item.key) })
        _current.value = item
    }

    @Synchronized
    fun undo(key: Long) {
        val target = pending?.takeIf { it.item.key == key } ?: return
        target.timer.cancel()
        pending = null
        _current.value = null
        _hidden.update { it - target.item.placeId }
    }

    @Synchronized
    private fun expire(key: Long) {
        pending?.takeIf { it.item.key == key }?.let { finish(it) }
    }

    private fun finish(target: Pending) {
        pending = null
        _current.value = null
        // 타이머가 이 함수를 부르므로 따로 시작한다. 새로 뺀 것 때문에 앞의 전송이 취소되지 않는다.
        scope.launch {
            if (repository.dismiss(target.item.placeId).isSuccess) return@launch
            _hidden.update { it - target.item.placeId }
            _failures.emit(target.item)
        }
        target.timer.cancel()
    }
}
