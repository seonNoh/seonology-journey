package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId

/** 저장된 JSON을 읽는다. 형식이 어긋난 항목 하나 때문에 화면 전체가 멈추지 않도록 null로 돌려준다. */
internal inline fun <reified T> decode(payload: String): T? = runCatching { ApiJson.decodeFromString<T>(payload) }.getOrNull()

internal fun json(payload: String): JsonObject = runCatching { ApiJson.parseToJsonElement(payload).jsonObject }.getOrDefault(JsonObject(emptyMap()))

internal fun text(value: String?): JsonElement = value?.trim()?.takeIf { it.isNotEmpty() }?.let { JsonPrimitive(it) } ?: JsonNull

/** 서버가 아직 모르는 여행. 서버의 번호가 필요한 조회(지출, 현장 안내, 예약표)를 보내지 않는다. */
internal val Trip.onServer: Boolean get() = version > 0

object TripList {
    /** 진행 중인 여행이 먼저이고 나머지는 출발이 가까운 순서 */
    fun current(trips: List<Trip>): List<Trip> = trips.filter { it.status != TripStatus.COMPLETED }
        .sortedWith(compareBy({ it.status != TripStatus.ONGOING }, { it.startDate }, { it.id }))

    /** 지난 여행을 연도별로 묶는다. 최근 연도와 최근 여행부터 */
    fun archive(trips: List<Trip>): List<Pair<String, List<Trip>>> = trips.filter { it.status == TripStatus.COMPLETED }
        .sortedByDescending { it.startDate }
        .groupBy { it.startDate.take(4) }
        .toList()
}

enum class TripFormError { TITLE, DATE, RANGE, COUNTRY, ZONE }

/** 여행 만들기와 수정. 날짜는 `2026-12-01` 형식의 글자이다. */
@Serializable
data class TripForm(
    val title: String = "",
    val start: String = "",
    val end: String = "",
    val countries: List<String> = listOf(CountryCode.JP.value),
    /** 기타 국가만 골랐을 때 직접 입력하는 시간대 */
    val timezone: String = "",
    val status: String = TripStatus.PLANNING.value,
) {
    /** 한국이나 일본이 들어가면 시간대가 정해진다. */
    val needsZone: Boolean get() = countries.isNotEmpty() && fixedZone(countries) == null

    fun error(): TripFormError? {
        val from = date(start)
        val to = date(end)
        return when {
            title.isBlank() -> TripFormError.TITLE
            from == null || to == null -> TripFormError.DATE
            to.isBefore(from) -> TripFormError.RANGE
            countries.isEmpty() -> TripFormError.COUNTRY
            needsZone && !validZone(timezone.trim()) -> TripFormError.ZONE
            else -> null
        }
    }

    /** 서버의 칸 이름으로 바꾼 값. [error]가 null일 때만 부른다. */
    fun fields(): JsonObject = JsonObject(
        mapOf(
            "title" to JsonPrimitive(title.trim()),
            "start_date" to JsonPrimitive(start.trim()),
            "end_date" to JsonPrimitive(end.trim()),
            "countries" to JsonArray(CountryCode.entries.filter { it.value in countries }.map { JsonPrimitive(it.value) }),
            "timezone" to JsonPrimitive(fixedZone(countries) ?: timezone.trim()),
            "status" to JsonPrimitive(status),
        ),
    )

    /** 고친 칸만. 상대가 고친 다른 칸을 덮어쓰지 않는다. */
    fun changes(before: TripForm): JsonObject {
        val old = before.fields()
        return JsonObject(fields().filter { (key, value) -> old[key] != value })
    }

    companion object {
        fun new(zone: ZoneId = ZoneId.systemDefault()) = TripForm(timezone = zone.id)

        /** 표에 없는 국가 코드가 있는 여행도 고칠 수 있도록 기타로 바꿔 보여 준다. */
        fun of(trip: Trip) = TripForm(
            title = trip.title,
            start = trip.startDate,
            end = trip.endDate,
            countries = trip.countries.map { code -> CountryCode.entries.find { it.value == code }?.value ?: CountryCode.OTHER.value }.distinct(),
            timezone = trip.timezone,
            status = trip.status.value,
        )

        /** 일본이 들어가면 도쿄, 한국만이면 서울. 웹과 1.15.1의 규칙과 같다. */
        fun fixedZone(countries: List<String>): String? = when {
            CountryCode.JP.value in countries -> "Asia/Tokyo"
            CountryCode.KR.value in countries -> "Asia/Seoul"
            else -> null
        }

        fun validZone(id: String): Boolean = id in ZoneId.getAvailableZoneIds()

        fun date(text: String): LocalDate? = runCatching { LocalDate.parse(text.trim()) }.getOrNull()
    }
}

/** 일정 카드 하나. [raw]에는 앱이 모르는 칸까지 들어 있어 고칠 때 그대로 남긴다. */
data class PlanItem(val card: PlanCard, val raw: JsonObject)

data class DayGroup(val day: TripDay?, val items: List<PlanItem>)

object PlanList {
    /** 날짜 띠에서 고른 값. 그 밖의 값은 일차의 번호이다. */
    const val ALL = "all"
    const val UNASSIGNED = "unassigned"

    /** 시각이 있는 일정부터 이른 순서, 시각이 없으면 정한 순서 */
    val order: Comparator<PlanItem> = compareBy<PlanItem> { item -> item.card.startAt?.let(::instantMs) ?: Long.MAX_VALUE }
        .thenBy { it.card.sortOrder }
        .thenBy { it.card.id }

    fun visible(items: List<PlanItem>, days: List<TripDay>, day: String, category: CardCategory?): List<PlanItem> {
        val known = days.map { it.id }.toSet()
        return items.filter { item ->
            val matchesDay = when (day) {
                ALL -> true
                UNASSIGNED -> item.card.dayId == null || item.card.dayId !in known
                else -> item.card.dayId == day
            }
            matchesDay && (category == null || item.card.category == category)
        }
    }

    /** 일차 순서로 묶고 일차가 없는 것은 마지막에 둔다. 카드가 없는 날도 [emptyDays]이면 제목을 남긴다. */
    fun byDay(items: List<PlanItem>, days: List<TripDay>, emptyDays: Boolean = false): List<DayGroup> {
        val known = days.map { it.id }.toSet()
        val byDay = items.groupBy { item -> item.card.dayId?.takeIf { it in known } }
        val groups = days.sortedBy { it.dayNumber }.map { DayGroup(it, byDay[it.id].orEmpty().sortedWith(order)) }
        return groups.filter { emptyDays || it.items.isNotEmpty() } +
            listOfNotNull(byDay[null]?.let { DayGroup(null, it.sortedWith(order)) })
    }

    fun board(items: List<PlanItem>): List<Pair<CardCategory, List<PlanItem>>> =
        CardCategory.entries.map { category -> category to items.filter { it.card.category == category }.sortedWith(order) }
            .filter { it.second.isNotEmpty() }

    /** 일차가 있어야 저장되는 카드. 서버의 검사와 같다. */
    fun requiresDay(category: CardCategory, status: CardStatus): Boolean = category == CardCategory.TRANSIT || category == CardCategory.LODGING ||
        category == CardCategory.SCHEDULE && status == CardStatus.CONFIRMED
}

internal fun instantMs(iso: String): Long? = runCatching { OffsetDateTime.parse(iso).toInstant().toEpochMilli() }.getOrNull()
