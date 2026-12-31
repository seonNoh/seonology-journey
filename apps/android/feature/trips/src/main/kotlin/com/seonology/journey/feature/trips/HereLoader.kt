package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.HereContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * 현장 안내(`GET trips/{id}/context/here`)를 지금 보는 여행에 맞춰 둔다.
 *
 * - 여행이 바뀌면 이전 여행의 안내를 바로 지우고, 알고 있는 위치가 있으면 새 여행으로 다시 조회한다.
 * - 늦게 도착한 이전 여행이나 이전 위치의 응답은 버린다.
 */
class HereLoader(
    private val scope: CoroutineScope,
    private val fetch: suspend (tripId: String, lat: Double, lng: Double) -> HereContext?,
) {
    private val _here = MutableStateFlow<HereContext?>(null)

    /** null이면 서버의 안내가 없다. 화면은 휴대폰에 저장된 일정으로 대신 계산한다. */
    val here: StateFlow<HereContext?> = _here.asStateFlow()

    private var tripId: String? = null
    private var location: Pair<Double, Double>? = null
    private var generation = 0L
    private var inFlight: Job? = null

    fun onTrip(id: String?) {
        if (id == tripId) return
        tripId = id
        _here.value = null
        request()
    }

    fun onLocated(lat: Double, lng: Double) {
        location = lat to lng
        request()
    }

    /** 로그아웃할 때 안내와 마지막 위치를 버린다. */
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
