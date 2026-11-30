package com.seonology.journey.ui

import com.seonology.journey.api.model.HereContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * 주변 지도 탭의 현장 브리핑(`GET /trips/{id}/here`)을 고른 여정에 맞춰 유지한다.
 *
 * - 여정이 바뀌면 이전 여정의 브리핑을 바로 지우고, 마지막으로 알려진 위치가 있으면 새 여정으로 다시 조회한다.
 * - 응답은 요청할 때의 여정이 지금 고른 여정이고, 그 뒤에 새 요청이 없을 때만 반영한다.
 *   늦게 도착한 이전 여정·이전 위치의 응답은 버린다.
 */
class HereLoader(
    private val scope: CoroutineScope,
    private val fetch: suspend (tripId: String, lat: Double, lng: Double) -> HereContext?,
) {
    private val _here = MutableStateFlow<HereContext?>(null)
    val here: StateFlow<HereContext?> = _here.asStateFlow()

    private var tripId: String? = null
    private var location: Pair<Double, Double>? = null
    private var generation = 0L
    private var inFlight: Job? = null

    /** 고른 여정이 정해지거나 바뀔 때 부른다. 같은 여정이면 아무것도 하지 않는다. */
    fun onTrip(id: String?) {
        if (id == tripId) return
        tripId = id
        _here.value = null
        request()
    }

    /** 화면이 현재 위치를 얻을 때 부른다. */
    fun onLocated(lat: Double, lng: Double) {
        location = lat to lng
        request()
    }

    /** 로그아웃 때 브리핑과 마지막 위치를 버린다. 고른 여정은 여정 목록이 비면서 [onTrip]으로 따로 바뀐다. */
    fun clear() {
        generation++
        inFlight?.cancel()
        inFlight = null
        location = null
        _here.value = null
    }

    private fun request() {
        val ticket = ++generation
        inFlight?.cancel()
        val trip = tripId ?: return
        val (lat, lng) = location ?: return
        inFlight = scope.launch {
            val result = runCatching { fetch(trip, lat, lng) }.getOrNull()
            if (ticket == generation && trip == tripId) _here.value = result
        }
    }
}
