package com.seonology.journey.feature.places.weekend

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.AreaRecommendation
import com.seonology.journey.api.model.ExcludedArea
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.model.WeekendPlan
import com.seonology.journey.api.poly.RecommendReason
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.nearby.DiscoverDevice
import com.seonology.journey.feature.places.nearby.Dismissals
import com.seonology.journey.feature.places.nearby.shown
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import javax.inject.Inject

data class WeekendState(
    /** 당일 0, 1박 1 */
    val nights: Int = 0,
    /** 마지막으로 받은 계획. 받은 적이 없거나 지난 주말의 것이면 null이다. */
    val snapshot: Snapshot<WeekendPlan>? = null,
    val online: Boolean = true,
    val loading: Boolean = false,
    /** 인터넷은 되지만 새 계획을 받지 못했음 */
    val failed: Boolean = false,
    val hidden: Set<String> = emptySet(),
    /** 여행으로 만든 지역과 그 여행의 번호 */
    val made: Map<String, String> = emptyMap(),
) {
    val areas: List<AreaRecommendation> get() = snapshot?.value?.areas.orEmpty()

    /** 눈이 많이 와서 뺀 지역 */
    val excluded: List<ExcludedArea> get() = snapshot?.value?.excluded.orEmpty()

    /** 새로 받은 계획은 서버가 계산한 시각을, 저장된 계획은 휴대폰이 받은 시각을 쓴다. */
    val basis: Instant? get() = snapshot?.let { saved ->
        val computed = runCatching { OffsetDateTime.parse(saved.value.computedAt).toInstant() }.getOrNull()
        if (online && !failed && computed != null) computed else Instant.ofEpochMilli(saved.fetchedAt)
    }

    /** 들르는 순서대로 이은 반나절 코스. 추천에서 뺀 곳은 나오지 않는다. */
    fun course(area: AreaRecommendation): List<SavedPlace> = area.places.filter { it.id !in hidden }
}

object WeekendRules {
    /** 일요일까지 보여 준다. 지난 주말의 계획을 이번 주말로 잘못 알리지 않는다. */
    fun current(plan: WeekendPlan, today: LocalDate): Boolean =
        runCatching { LocalDate.parse(plan.saturday).plusDays(1) >= today }.getOrDefault(false)

    /** 강설로 뺀 이유를 추천 이유와 같은 형식으로 바꾼다. */
    fun reason(area: ExcludedArea) = RecommendReason(area.reason.value, area.snowCm?.let { mapOf("cm" to "${it.toInt()}") }.orEmpty())

    /** 하루만 날씨가 좋으면 서버가 그날의 날씨만 보낸다. 당일 여행은 그날로 만든다. */
    fun start(plan: WeekendPlan, area: AreaRecommendation, nights: Int): LocalDate {
        val saturday = LocalDate.parse(plan.saturday)
        val only = area.weather.singleOrNull()?.takeIf { nights == 0 }?.let { runCatching { LocalDate.parse(it.date) }.getOrNull() }
        return only?.takeIf { it == saturday || it == saturday.plusDays(1) } ?: saturday
    }

    /**
     * 여행 하나와 코스의 카드. 카드의 순서는 들르는 순서이다.
     * 일차의 번호는 서버가 여행을 만든 뒤에 정하고 출발 시각도 모르므로, 카드는 일차와 시각을 정하지 않은 계획으로 넣는다.
     */
    fun trip(tripId: String, title: String, plan: WeekendPlan, area: AreaRecommendation, nights: Int, course: List<SavedPlace>, japanese: Boolean): List<LocalChange> {
        val korea = area.areaCode.startsWith("KR")
        val zone = if (korea) "Asia/Seoul" else "Asia/Tokyo"
        val country = if (korea) "KR" else "JP"
        val start = start(plan, area, nights)
        val trip = Edits.createTrip(
            buildJsonObject {
                put("title", title)
                put("start_date", "$start")
                put("end_date", "${start.plusDays(nights.toLong())}")
                put("countries", buildJsonArray { add(JsonPrimitive(country)) })
                put("regions", buildJsonArray { add(JsonPrimitive(area.areaName.original)) })
                put("timezone", zone)
            },
            tripId,
        )
        return listOf(trip) + course.mapIndexed { index, place -> Edits.createCard(tripId, card(place, index, zone, japanese)) }
    }

    private fun card(place: SavedPlace, index: Int, zone: String, japanese: Boolean) = buildJsonObject {
        val category = when (place.category) {
            PlaceCategory.RESTAURANT, PlaceCategory.CAFE, PlaceCategory.BAKERY, PlaceCategory.BAR -> CardCategory.DINING
            else -> CardCategory.SCHEDULE
        }
        put("category", category.value)
        put("title", place.shown(japanese))
        put("timezone", zone)
        put("sort_order", (index + 1) * 1_000)
        put("country_code", place.countryCode.value)
        put("place_name", place.name.shown(japanese))
        put("place_name_local", place.name.original)
        place.address?.let { put("address", it) }
        place.phone?.let { put("phone", it) }
        putJsonObject("geom") {
            put("lat", place.geom.lat)
            put("lng", place.geom.lng)
        }
        // 서버가 좌표의 출처로 저장한다. 직접 등록한 장소는 비워 둔다.
        if (place.source != SavedPlace.Source.USER) put("external_provider", place.source.value)
        putJsonObject("details") { put("category", category.value) }
    }

    /** 지도에는 모든 지역의 코스를 표시한다. */
    fun pins(state: WeekendState, japanese: Boolean): List<PlacePin> = state.areas.flatMap(state::course).distinctBy { it.id }.map { place ->
        val kind = when {
            place.visitCount > 0 -> PlacePin.Kind.VISITED
            place.wished -> PlacePin.Kind.WISHED
            else -> PlacePin.Kind.NEW
        }
        PlacePin(place.id, place.shown(japanese), place.geom.lat, place.geom.lng, kind)
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class WeekendViewModel @Inject constructor(
    private val repository: PlacesRepository,
    device: DiscoverDevice,
    val dismissals: Dismissals,
) : ViewModel() {
    private data class Request(val loading: Boolean = false, val failed: Boolean = false)

    private val nights = MutableStateFlow(0)
    private val retry = MutableStateFlow(0)
    private val request = MutableStateFlow(Request())
    private val made = MutableStateFlow<Map<String, String>>(emptyMap())
    private val online = device.online.stateIn(viewModelScope, SharingStarted.Eagerly, null)

    /** 시험에서 오늘을 바꾼다. */
    internal var today: () -> LocalDate = LocalDate::now

    private val saved = nights.flatMapLatest { count ->
        repository.savedWeekend(count).map { snapshot -> count to snapshot?.takeIf { WeekendRules.current(it.value, today()) } }
    }

    val state: StateFlow<WeekendState> = combine(saved, online, request, dismissals.hidden, made) { (nights, snapshot), online, request, hidden, made ->
        WeekendState(nights, snapshot, online ?: true, request.loading, request.failed, hidden, made)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), WeekendState(loading = true))

    init {
        viewModelScope.launch {
            combine(nights, online, retry) { nights, online, _ -> nights to online }.collectLatest { (nights, online) ->
                request.value = Request(loading = online != false)
                if (online != true) return@collectLatest
                request.value = Request(failed = repository.refreshWeekend(nights).isFailure)
            }
        }
    }

    fun select(nights: Int) {
        this.nights.value = nights
    }

    fun retry() = retry.update { it + 1 }

    fun dismiss(placeId: String, name: String) = dismissals.dismiss(placeId, name)

    /** 지역을 여행으로 만들고 연다. 인터넷이 없어도 된다. 이미 만들었으면 그 여행을 연다. */
    fun makeTrip(area: AreaRecommendation, title: String, japanese: Boolean, onMade: (tripId: String) -> Unit) {
        made.value[area.id]?.let { return onMade(it) }
        val current = state.value
        val plan = current.snapshot?.value ?: return
        val tripId = Uuid7.next()
        made.update { it + (area.id to tripId) }
        viewModelScope.launch {
            // 저장하는 중에 화면을 떠나도 카드가 일부만 남지 않게 한다.
            withContext(NonCancellable) {
                repository.save(*WeekendRules.trip(tripId, title, plan, area, current.nights, current.course(area), japanese).toTypedArray())
            }
            onMade(tripId)
        }
    }

    /** 처음 보는 장소는 휴대폰에 없으므로 저장한 뒤에 연다. */
    fun open(place: SavedPlace, then: () -> Unit) = viewModelScope.launch {
        if (place.visitCount == 0 && !place.wished) repository.remember(place)
        then()
    }
}
