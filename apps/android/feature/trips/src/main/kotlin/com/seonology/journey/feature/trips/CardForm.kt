package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.model.VoucherDraft
import com.seonology.journey.api.poly.CardDetailsSerializer
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.TransitMode
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit

enum class DetailKind { TEXT, NUMBER, COUNT, URL, TIME, SELECT }

data class DetailField(val key: String, val kind: DetailKind = DetailKind.TEXT, val options: List<String> = emptyList())

/** 분류마다 다른 상세 칸. 웹의 `cardForm.ts`와 순서와 이름이 같다. */
val DETAIL_FIELDS: Map<CardCategory, List<DetailField>> = mapOf(
    CardCategory.SCHEDULE to listOf(
        DetailField("activity_type"), DetailField("opening_hours"), DetailField("admission_fee", DetailKind.NUMBER), DetailField("dress_or_prep_note"),
    ),
    CardCategory.TRANSIT to listOf(
        DetailField("mode", DetailKind.SELECT, TransitMode.entries.map { it.value }),
        DetailField("operator"), DetailField("line_name"), DetailField("train_or_flight_no"),
        DetailField("dep_station"), DetailField("arr_station"), DetailField("dep_platform"), DetailField("arr_platform"),
        DetailField("seat_info"), DetailField("ic_card_fare", DetailKind.NUMBER), DetailField("transfer_count", DetailKind.COUNT),
    ),
    CardCategory.LODGING to listOf(
        DetailField("hotel_type", DetailKind.SELECT, listOf("hotel", "ryokan", "pension", "airbnb")),
        DetailField("check_in_time", DetailKind.TIME), DetailField("check_out_time", DetailKind.TIME), DetailField("room_type"),
        DetailField("meal_plan", DetailKind.SELECT, listOf("breakfast", "half_board", "none")),
        DetailField("onsen_hours"), DetailField("phone"), DetailField("pin_or_access_code"), DetailField("nights", DetailKind.COUNT),
    ),
    CardCategory.DINING to listOf(
        DetailField("meal_slot", DetailKind.SELECT, listOf("breakfast", "lunch", "dinner", "cafe")),
        DetailField("cuisine"), DetailField("signature_menu"), DetailField("reservation_url", DetailKind.URL),
        DetailField("tablelog_or_naver_rating", DetailKind.NUMBER), DetailField("business_hours"),
    ),
    CardCategory.VISIT_CANDIDATE to listOf(
        DetailField("priority", DetailKind.SELECT, listOf("must", "want", "optional")),
        DetailField("recommended_time_of_day"), DetailField("estimated_stay_min", DetailKind.COUNT),
        DetailField("source_url", DetailKind.URL), DetailField("reason_memo"),
    ),
    CardCategory.ETC to listOf(
        DetailField("sub_type", DetailKind.SELECT, listOf("luggage", "sim_wifi", "insurance", "exchange", "memo")),
        DetailField("reference_url", DetailKind.URL),
    ),
)

enum class CardFormError { TITLE, DAY, TIME, RANGE, NUMBER, ALARM }

/** 검색에서 고른 장소, 숙소, 역 */
data class FoundPlace(
    val id: String,
    val provider: String,
    val name: String,
    val nameLocal: String? = null,
    val address: String? = null,
    val lat: Double? = null,
    val lng: Double? = null,
    val phone: String? = null,
    val country: String? = null,
    /** 숙소 검색이 함께 주는 상세 */
    val details: JsonObject = JsonObject(emptyMap()),
)

/**
 * 카드 입력. 화면을 접거나 펼쳐도 남도록 JSON으로 보관한다.
 * 날짜는 `2026-12-01`, 시각은 `09:30` 형식이고 비어 있으면 정하지 않은 것이다.
 */
@Serializable
data class CardForm(
    val category: CardCategory = CardCategory.SCHEDULE,
    val status: CardStatus = CardStatus.PLANNED,
    val title: String = "",
    val subtitle: String = "",
    val dayId: String? = null,
    val startDate: String = "",
    val startTime: String = "",
    val endDate: String = "",
    val endTime: String = "",
    val allDay: Boolean = false,
    val placeName: String = "",
    val placeNameLocal: String = "",
    val address: String = "",
    val phone: String = "",
    val country: String = "",
    val lat: Double? = null,
    val lng: Double? = null,
    val provider: String = "",
    val placeId: String = "",
    val cost: String = "",
    val currency: String = "JPY",
    val bookingRef: String = "",
    val notes: String = "",
    val calendarSync: Boolean = false,
    /** 쉼표로 나눈 분. 새 카드에서 비워 두면 서버가 분류별 기본값을 넣는다. */
    val alarms: String = "",
    val details: Map<String, String> = emptyMap(),
    /** 이 화면이 다루지 않는 상세(경로, 구간, 추가 항목). 고치지 않고 그대로 돌려보낸다. */
    val extra: JsonObject = JsonObject(emptyMap()),
) {
    fun withCategory(next: CardCategory): CardForm = when {
        next == category -> this
        else -> copy(
            category = next,
            status = when {
                next == CardCategory.VISIT_CANDIDATE && status == CardStatus.PLANNED -> CardStatus.CANDIDATE
                category == CardCategory.VISIT_CANDIDATE && status == CardStatus.CANDIDATE -> CardStatus.PLANNED
                else -> status
            },
            details = emptyMap(),
            extra = JsonObject(emptyMap()),
        )
    }

    /** 일차를 바꾸면 시작과 종료의 날짜가 같은 간격으로 따라간다. */
    fun withDay(day: TripDay?): CardForm {
        if (day == null) return copy(dayId = null)
        val target = TripForm.date(day.travelDate) ?: return copy(dayId = day.id)
        val start = TripForm.date(startDate) ?: return copy(dayId = day.id, startDate = day.travelDate, endDate = endDate.ifEmpty { day.travelDate })
        val shift = ChronoUnit.DAYS.between(start, target)
        val end = TripForm.date(endDate)?.plusDays(shift) ?: target
        return copy(dayId = day.id, startDate = day.travelDate, endDate = end.toString())
    }

    fun error(): CardFormError? {
        val start = time(startTime)
        val end = time(endTime)
        return when {
            title.isBlank() -> CardFormError.TITLE
            PlanList.requiresDay(category, status) && dayId == null -> CardFormError.DAY
            startTime.isNotBlank() && start == null || endTime.isNotBlank() && end == null -> CardFormError.TIME
            // 시각만 있고 날짜가 없으면 저장할 수 없다.
            (start != null || end != null) && TripForm.date(startDate) == null -> CardFormError.DAY
            endDate.isNotBlank() && TripForm.date(endDate) == null -> CardFormError.TIME
            start != null && end != null && endMoment()!! < startMoment()!! -> CardFormError.RANGE
            !numbersValid() -> CardFormError.NUMBER
            alarmMinutes() == null -> CardFormError.ALARM
            else -> null
        }
    }

    private fun startMoment() = time(startTime)?.let { TripForm.date(startDate)?.atTime(it) }
    private fun endMoment() = time(endTime)?.let { (TripForm.date(endDate) ?: TripForm.date(startDate))?.atTime(it) }

    private fun numbersValid(): Boolean = (cost.isBlank() || number(cost) != null) && DETAIL_FIELDS.getValue(category).all { field ->
        val value = details[field.key].orEmpty()
        value.isBlank() || when (field.kind) {
            DetailKind.NUMBER -> number(value) != null
            DetailKind.COUNT -> value.trim().toIntOrNull()?.let { it >= if (field.key == "nights") 1 else 0 } == true
            else -> true
        }
    }

    private fun alarmMinutes(): List<Int>? {
        val parts = alarms.split(',', ' ', '、').filter { it.isNotBlank() }
        val minutes = parts.map { part -> part.trim().toIntOrNull()?.takeIf { it >= 0 } }
        return if (null in minutes) null else minutes.filterNotNull()
    }

    /** 서버의 칸 이름으로 바꾼 모든 값. [error]가 null일 때만 부른다. [zone]은 카드의 시간대이다. */
    fun fields(zone: String): JsonObject {
        val hasCost = cost.isNotBlank()
        return JsonObject(
            linkedMapOf(
                "category" to JsonPrimitive(category.value),
                "status" to JsonPrimitive(status.value),
                "title" to JsonPrimitive(title.trim()),
                "subtitle" to text(subtitle),
                "day_id" to text(dayId),
                "start_at" to moment(startMoment(), zone),
                "end_at" to moment(endMoment(), zone),
                "all_day" to JsonPrimitive(allDay),
                "country_code" to text(country),
                "place_name" to text(placeName),
                "place_name_local" to text(placeNameLocal),
                "address" to text(address),
                "phone" to text(phone),
                "geom" to geom(),
                "external_provider" to text(provider),
                "external_place_id" to text(placeId),
                "cost_amount" to (number(cost)?.takeIf { hasCost } ?: JsonNull),
                "cost_currency" to if (hasCost) JsonPrimitive(currency) else JsonNull,
                "booking_ref" to text(bookingRef),
                "notes" to text(notes),
                "calendar_sync_on" to JsonPrimitive(calendarSync),
                "alarm_minutes" to JsonArray(alarmMinutes().orEmpty().map { JsonPrimitive(it) }),
                "details" to detailFields(),
            ),
        )
    }

    /** 만들기 요청. 비운 칸은 보내지 않는다. */
    fun created(zone: String): JsonObject = JsonObject(
        fields(zone).filter { (key, value) -> value !is JsonNull && !(key == "alarm_minutes" && alarms.isBlank()) } + ("timezone" to JsonPrimitive(zone)),
    )

    /** 고친 칸만. 두 사람이 같은 카드의 다른 칸을 고치면 둘 다 남는다. */
    fun changes(before: CardForm, zone: String): JsonObject {
        val old = before.fields(zone)
        return JsonObject(fields(zone).filter { (key, value) -> old[key] != value })
    }

    private fun geom(): JsonElement =
        if (lat != null && lng != null) JsonObject(mapOf("lat" to JsonPrimitive(lat), "lng" to JsonPrimitive(lng))) else JsonNull

    private fun detailFields(): JsonObject {
        val out = LinkedHashMap<String, JsonElement>(extra)
        out["category"] = JsonPrimitive(category.value)
        for (field in DETAIL_FIELDS.getValue(category)) {
            val value = details[field.key]?.trim().orEmpty()
            if (value.isEmpty()) continue
            out[field.key] = when (field.kind) {
                DetailKind.NUMBER -> number(value) ?: continue
                DetailKind.COUNT -> JsonPrimitive(value.toIntOrNull() ?: continue)
                else -> JsonPrimitive(value)
            }
        }
        return JsonObject(out)
    }

    /** 검색 결과로 장소 칸을 채운다. 입력한 제목은 바꾸지 않는다. */
    fun withPlace(place: FoundPlace): CardForm {
        val lodging = if (category == CardCategory.LODGING) {
            val (known, rest) = split(category, place.details)
            copy(
                details = details + known + listOfNotNull(place.phone?.takeIf { "phone" !in known }?.let { "phone" to it }),
                extra = JsonObject(extra + rest),
            )
        } else {
            this
        }
        return lodging.copy(
            title = title.ifBlank { place.name },
            placeName = place.name,
            placeNameLocal = place.nameLocal.orEmpty(),
            address = place.address.orEmpty(),
            phone = place.phone.orEmpty(),
            country = place.country.orEmpty(),
            lat = place.lat,
            lng = place.lng,
            provider = place.provider,
            placeId = place.id,
        )
    }

    /** 출발역이나 도착역을 고른다. 지도에는 출발역을 표시한다. */
    fun withStation(place: FoundPlace, departure: Boolean): CardForm {
        val next = copy(details = details + ((if (departure) "dep_station" else "arr_station") to place.name))
        val titled = if (title.isBlank() || title == routeTitle()) next.copy(title = next.routeTitle() ?: title) else next
        return if (!departure) titled else titled.copy(
            placeName = place.name, placeNameLocal = place.nameLocal.orEmpty(), country = place.country.orEmpty(),
            lat = place.lat, lng = place.lng, provider = place.provider, placeId = place.id,
        )
    }

    private fun routeTitle(): String? {
        val from = details["dep_station"].orEmpty()
        val to = details["arr_station"].orEmpty()
        return if (from.isEmpty() || to.isEmpty()) null else "$from → $to"
    }

    /** 예약표에서 읽은 값으로 채운다. 읽지 못한 칸은 입력한 값을 남긴다. */
    fun withDraft(draft: VoucherDraft, days: List<TripDay>, zone: String): CardForm {
        val next = withCategory(CardCategory.of(draft.category.value) ?: category)
        val start = local(draft.startAt, zone)
        val end = local(draft.endAt, zone)
        val (known, rest) = draft.details?.let { split(next.category, ApiJson.encodeToJsonElement(CardDetailsSerializer, it).jsonObject) }
            ?: (emptyMap<String, String>() to JsonObject(emptyMap()))
        val filled = next.copy(
            title = draft.title.ifBlank { title },
            bookingRef = draft.bookingRef ?: bookingRef,
            placeName = draft.placeName ?: placeName,
            placeNameLocal = draft.placeNameLocal ?: placeNameLocal,
            cost = draft.costAmount?.let(::plain) ?: cost,
            currency = draft.costCurrency ?: currency,
            details = next.details + known,
            extra = JsonObject(next.extra + rest),
        )
        val dated = start?.let { (date, _) -> days.find { it.travelDate == date } }?.let { filled.withDay(it) } ?: filled
        return dated.copy(
            startDate = start?.first ?: dated.startDate, startTime = start?.second ?: dated.startTime,
            endDate = end?.first ?: start?.first ?: dated.endDate, endTime = end?.second ?: dated.endTime,
        )
    }

    companion object {
        private val hourMinute = DateTimeFormatter.ofPattern("HH:mm")

        fun new(category: CardCategory, day: TripDay?): CardForm = CardForm(
            category = category,
            status = if (category == CardCategory.VISIT_CANDIDATE) CardStatus.CANDIDATE else CardStatus.PLANNED,
        ).withDay(day)

        fun of(item: PlanItem): CardForm {
            val card = item.card
            val (known, rest) = split(card.category, item.raw["details"] as? JsonObject ?: JsonObject(emptyMap()))
            val start = local(card.startAt, card.timezone)
            val end = local(card.endAt, card.timezone)
            return CardForm(
                category = card.category, status = card.status, title = card.title, subtitle = card.subtitle.orEmpty(), dayId = card.dayId,
                startDate = start?.first.orEmpty(), startTime = start?.second.orEmpty(), endDate = end?.first.orEmpty(), endTime = end?.second.orEmpty(),
                allDay = card.allDay, placeName = card.placeName.orEmpty(), placeNameLocal = card.placeNameLocal.orEmpty(),
                address = card.address.orEmpty(), phone = card.phone.orEmpty(), country = card.countryCode?.value.orEmpty(),
                lat = card.geom?.lat, lng = card.geom?.lng, provider = card.externalProvider.orEmpty(), placeId = card.externalPlaceId.orEmpty(),
                cost = card.costAmount?.let(::plain).orEmpty(), currency = card.costCurrency ?: "JPY", bookingRef = card.bookingRef.orEmpty(),
                notes = card.notes.orEmpty(), calendarSync = card.calendarSyncOn, alarms = card.alarmMinutes.joinToString(", "),
                details = known, extra = rest,
            )
        }

        /** 이 화면의 칸과 나머지로 나눈다. */
        private fun split(category: CardCategory, details: JsonObject): Pair<Map<String, String>, JsonObject> {
            val keys = DETAIL_FIELDS.getValue(category).map { it.key }.toSet()
            val known = details.filterKeys { it in keys }
                .mapNotNull { (key, value) -> (value as? JsonPrimitive)?.contentOrNull?.let { key to tidy(it) } }.toMap()
            return known to JsonObject(details.filterKeys { it !in keys && it != "category" })
        }

        /** 서버가 정수를 `1200.0`으로 보내도 화면에는 `1200`으로 쓴다. */
        private fun tidy(value: String): String = if (Regex("-?\\d+\\.0+").matches(value)) value.substringBefore('.') else value

        private fun plain(value: Double): String = value.toBigDecimal().stripTrailingZeros().toPlainString()

        private fun number(text: String): JsonPrimitive? {
            val value = text.trim().replace(",", "").toBigDecimalOrNull()?.takeIf { it.signum() >= 0 } ?: return null
            return if (value.stripTrailingZeros().scale() <= 0) JsonPrimitive(value.toLong()) else JsonPrimitive(value.toDouble())
        }

        /** `9:30`도 받는다. */
        fun time(text: String): LocalTime? {
            val match = Regex("(\\d{1,2}):(\\d{2})").matchEntire(text.trim()) ?: return null
            val (hour, minute) = match.destructured
            return runCatching { LocalTime.of(hour.toInt(), minute.toInt()) }.getOrNull()
        }

        private fun zone(id: String): ZoneId = runCatching { ZoneId.of(id) }.getOrDefault(ZoneId.of("UTC"))

        /** 카드의 시간대로 바꾼 날짜와 시각 */
        internal fun local(iso: String?, zone: String): Pair<String, String>? = iso?.let {
            runCatching { OffsetDateTime.parse(it).atZoneSameInstant(zone(zone)) }.getOrNull()
        }?.let { it.toLocalDate().toString() to it.format(hourMinute) }

        /** 서버는 초가 없는 시각을 거절한다. `OffsetDateTime.toString()`은 0초를 생략하므로 형식을 지정한다. */
        private fun moment(value: LocalDateTime?, zone: String): JsonElement =
            value?.let { JsonPrimitive(it.atZone(zone(zone)).toOffsetDateTime().format(DateTimeFormatter.ISO_OFFSET_DATE_TIME)) } ?: JsonNull
    }
}
