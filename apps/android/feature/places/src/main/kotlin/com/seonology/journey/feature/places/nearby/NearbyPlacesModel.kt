package com.seonology.journey.feature.places.nearby

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.GooglePlace
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.api.model.NearbyResult
import com.seonology.journey.api.model.PlaceRecommendation
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.coarse
import com.seonology.journey.feature.places.PlaceAt
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlacesRepository
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

/**
 * 이동 수단과 시간. [radiusM]은 인터넷이 없을 때 저장된 장소를 찾는 직선거리이다.
 * 서버의 어림식(`직선거리×1.35÷속도`, 걷기 분당 80m, 차는 5km까지 시속 25km, 그 뒤 50km, 최대 30km)을 거꾸로 계산한 값이다.
 */
enum class Travel(val mode: NearbyRequest.Mode, val minutes: Int, val radiusM: Int) {
    WALK_15(NearbyRequest.Mode.WALK, 15, 888),
    CAR_30(NearbyRequest.Mode.CAR, 30, 13_518),
    CAR_60(NearbyRequest.Mode.CAR, 60, 30_000),
    CAR_90(NearbyRequest.Mode.CAR, 90, 30_000),
}

/** 고를 수 있는 분류. 서버가 기분을 정하지 않았을 때 찾는 분류와 같다. */
val NEARBY_CATEGORIES = listOf(
    PlaceCategory.RESTAURANT, PlaceCategory.CAFE, PlaceCategory.BAKERY, PlaceCategory.BAR, PlaceCategory.ONSEN, PlaceCategory.PARK,
    PlaceCategory.VIEWPOINT, PlaceCategory.MUSEUM, PlaceCategory.ATTRACTION, PlaceCategory.SHRINE_TEMPLE, PlaceCategory.AQUARIUM_ZOO,
    PlaceCategory.WATERSIDE, PlaceCategory.ACTIVITY, PlaceCategory.SHOPPING, PlaceCategory.ROAD_STATION,
)

/** 기분에 맞는 분류. 비 오는 날은 분류 대신 실내인지를 본다. */
fun NearbyRequest.Mood.categories(): List<PlaceCategory> = when (this) {
    NearbyRequest.Mood.MEAL -> listOf(PlaceCategory.RESTAURANT, PlaceCategory.BAKERY, PlaceCategory.BAR)
    NearbyRequest.Mood.REST -> listOf(PlaceCategory.CAFE, PlaceCategory.ONSEN, PlaceCategory.PARK)
    NearbyRequest.Mood.PLAY -> listOf(
        PlaceCategory.ATTRACTION, PlaceCategory.MUSEUM, PlaceCategory.AQUARIUM_ZOO, PlaceCategory.ACTIVITY, PlaceCategory.SHOPPING, PlaceCategory.VIEWPOINT,
    )
    NearbyRequest.Mood.RAIN -> NEARBY_CATEGORIES
}

data class NearbyFilter(val travel: Travel = Travel.WALK_15, val mood: NearbyRequest.Mood? = null, val category: PlaceCategory? = null) {
    /** 지금 고른 기분에서 고를 수 있는 분류 */
    val choices: List<PlaceCategory> get() = mood?.categories() ?: NEARBY_CATEGORIES

    /** 같은 기분을 다시 누르면 해제한다. 새 기분에 없는 분류는 지운다. 그대로 두면 결과가 하나도 없다. */
    fun withMood(next: NearbyRequest.Mood): NearbyFilter {
        val picked = next.takeIf { it != mood }
        return copy(mood = picked, category = category?.takeIf { picked == null || it in picked.categories() })
    }

    fun withCategory(next: PlaceCategory): NearbyFilter = copy(category = next.takeIf { it != category })

    /** 좌표는 소수점 셋째 자리(약 100m)까지만 보낸다. */
    fun request(at: Pair<Double, Double>) = NearbyRequest(
        location = coarse(at.first, at.second), mode = travel.mode, maxMinutes = travel.minutes, categories = category?.let { listOf(it) }, mood = mood,
    )

    /** 휴대폰에 저장된 장소가 지금의 조건에 맞는지. 분류를 고르지 않으면 모든 분류를 보여 준다. */
    fun accepts(item: PlaceAt): Boolean {
        val category = PlaceCategory.of(item.place.place.category) ?: PlaceCategory.OTHER
        return when {
            this.category != null && category != this.category -> false
            mood == NearbyRequest.Mood.RAIN -> runCatching { ApiJson.decodeFromString<SavedPlace>(item.place.place.payload).indoor }.getOrNull() == true
            mood != null -> category in choices
            else -> true
        }
    }
}

data class NearbyPlacesState(
    val filter: NearbyFilter = NearbyFilter(),
    /** 현재 위치. 지도에만 쓰고 저장하지 않는다. */
    val me: Pair<Double, Double>? = null,
    val allowed: Boolean = true,
    /** 위치를 찾는 중 */
    val locating: Boolean = false,
    val online: Boolean = true,
    /** 추천을 받는 중 */
    val loading: Boolean = false,
    val result: NearbyResult? = null,
    /** 추천을 받을 수 없을 때 거리순으로 보여 줄 저장된 장소 */
    val saved: List<PlaceAt>? = null,
    val hidden: Set<String> = emptySet(),
) {
    /** 인터넷은 되지만 추천을 받지 못했음 */
    val failed: Boolean get() = online && saved != null
}

/** 목록의 한 줄. [key]는 지도의 핀 번호와 같다. */
internal sealed interface NearbyEntry {
    val key: String

    enum class Group { REVISIT, WISHED, NEW, SAVED }

    data class Header(val group: Group) : NearbyEntry {
        override val key = "header-$group"
    }

    data class Recommended(val item: PlaceRecommendation, val kind: PlacePin.Kind) : NearbyEntry {
        override val key = "place-${item.place.id}"
    }

    data class Stored(val item: PlaceAt) : NearbyEntry {
        override val key = "place-${item.place.place.id}"
    }

    /** 저장된 자료의 출처. Google의 구역과 섞이지 않게 그 앞에 둔다. */
    data object Sources : NearbyEntry {
        override val key = "sources"
    }

    data object GoogleHeader : NearbyEntry {
        override val key = "google-header"
    }

    data class Google(val place: GooglePlace) : NearbyEntry {
        override val key = "google-${place.placeId}"
    }
}

internal fun NearbyPlacesState.entries(): List<NearbyEntry> = buildList {
    fun group(group: NearbyEntry.Group, kind: PlacePin.Kind, items: List<PlaceRecommendation>) {
        val shown = items.filter { it.place.id !in hidden }
        if (shown.isEmpty()) return
        add(NearbyEntry.Header(group))
        shown.mapTo(this) { NearbyEntry.Recommended(it, kind) }
    }
    if (result != null) {
        group(NearbyEntry.Group.REVISIT, PlacePin.Kind.VISITED, result.revisit)
        group(NearbyEntry.Group.WISHED, PlacePin.Kind.WISHED, result.wished)
        group(NearbyEntry.Group.NEW, PlacePin.Kind.NEW, result.new)
    } else if (!saved.isNullOrEmpty()) {
        add(NearbyEntry.Header(NearbyEntry.Group.SAVED))
        saved.mapTo(this) { NearbyEntry.Stored(it) }
    }
    if (isNotEmpty() || result?.weather != null) add(NearbyEntry.Sources)
    // Google의 결과는 맨 아래에 받은 순서대로 둔다.
    val google = result?.google.orEmpty().distinctBy { it.placeId }
    if (google.isNotEmpty()) {
        add(NearbyEntry.GoogleHeader)
        google.mapTo(this) { NearbyEntry.Google(it) }
    }
}

internal fun List<NearbyEntry>.pins(japanese: Boolean): List<PlacePin> = mapNotNull { entry ->
    when (entry) {
        is NearbyEntry.Recommended -> entry.item.place.let { place ->
            val stars = place.averageStars?.let { " · ${starsText(it)}" }.orEmpty()
            PlacePin(entry.key, place.shown(japanese) + stars, place.geom.lat, place.geom.lng, entry.kind)
        }
        is NearbyEntry.Stored -> entry.item.place.let {
            val kind = if (it.visitCount > 0) PlacePin.Kind.VISITED else PlacePin.Kind.WISHED
            PlacePin(entry.key, it.shown(japanese), it.place.lat, it.place.lng, kind)
        }
        is NearbyEntry.Google -> PlacePin(entry.key, entry.place.name, entry.place.geom.lat, entry.place.geom.lng, PlacePin.Kind.GOOGLE)
        else -> null
    }
}

internal fun List<NearbyEntry>.sources(): List<String> = mapNotNull { entry ->
    when (entry) {
        is NearbyEntry.Recommended -> entry.item.place.source.value
        is NearbyEntry.Stored -> entry.item.place.place.source
        else -> null
    }
}

@HiltViewModel
class NearbyPlacesViewModel @Inject constructor(
    private val repository: PlacesRepository,
    private val device: DiscoverDevice,
    val dismissals: Dismissals,
) : ViewModel() {
    private data class Position(val at: Pair<Double, Double>? = null, val allowed: Boolean, val locating: Boolean = false)
    private data class Answer(val loading: Boolean = false, val result: NearbyResult? = null, val saved: List<PlaceAt>? = null)

    /** 추천을 다시 받아야 하는 조건. 같은 건물 안에서 조금 움직인 것은 다시 받지 않는다. Google의 하루 한도가 적다. */
    private data class Query(val filter: NearbyFilter, val request: NearbyRequest?, val online: Boolean, val retry: Int)

    private val filter = MutableStateFlow(NearbyFilter())
    private val position = MutableStateFlow(Position(allowed = device.locationAllowed()))
    private val retry = MutableStateFlow(0)
    private val answer = MutableStateFlow(Answer())
    private val online = device.online.stateIn(viewModelScope, SharingStarted.Eagerly, null)

    val state: StateFlow<NearbyPlacesState> = combine(filter, position, online, answer, dismissals.hidden) { filter, position, online, answer, hidden ->
        NearbyPlacesState(filter, position.at, position.allowed, position.locating, online ?: true, answer.loading, answer.result, answer.saved, hidden)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), NearbyPlacesState(allowed = position.value.allowed))

    init {
        viewModelScope.launch {
            combine(filter, position, online, retry) { filter, position, online, retry ->
                online?.let { Query(filter, position.at?.let(filter::request), it, retry) }
            }.distinctUntilChanged().collectLatest { query -> if (query != null) load(query) }
        }
    }

    private suspend fun load(query: Query) {
        answer.value = Answer()
        val request = query.request ?: return
        if (query.online) {
            answer.value = Answer(loading = true)
            repository.nearby(request).onSuccess {
                answer.value = Answer(result = it)
                return
            }
        }
        val (lat, lng) = position.value.at ?: return
        answer.value = Answer(saved = repository.around(lat, lng, query.filter.travel.radiusM).filter(query.filter::accepts))
    }

    /** 현재 위치를 다시 확인한다. 권한을 바꾸고 돌아왔을 때도 부른다. */
    fun locate() = viewModelScope.launch {
        val allowed = device.locationAllowed()
        position.update { it.copy(allowed = allowed, locating = allowed) }
        val found = device.locate()
        position.update { it.copy(at = found ?: it.at, locating = false) }
    }

    fun change(next: NearbyFilter) {
        filter.value = next
    }

    fun retry() = retry.update { it + 1 }

    fun dismiss(placeId: String, name: String) = dismissals.dismiss(placeId, name)

    /** 처음 보는 장소는 휴대폰에 없으므로 저장한 뒤에 연다. */
    fun open(place: SavedPlace, then: () -> Unit) = viewModelScope.launch {
        if (place.visitCount == 0 && !place.wished) repository.remember(place)
        then()
    }
}
