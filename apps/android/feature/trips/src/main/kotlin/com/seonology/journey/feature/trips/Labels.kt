package com.seonology.journey.feature.trips

import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import com.seonology.journey.api.model.ChecklistGroup
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.model.TransitMode
import com.seonology.journey.core.model.TripStatus
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import java.util.Locale

/* 코드 값에 붙이는 이름과 아이콘. 문구는 모두 문자열 자원에 있다. */

@StringRes
internal fun TripStatus.label(): Int = when (this) {
    TripStatus.PLANNING -> R.string.trip_status_planning
    TripStatus.ONGOING -> R.string.trip_status_ongoing
    TripStatus.COMPLETED -> R.string.trip_status_completed
}

@StringRes
internal fun CardCategory.label(): Int = when (this) {
    CardCategory.SCHEDULE -> R.string.category_schedule
    CardCategory.TRANSIT -> R.string.category_transit
    CardCategory.LODGING -> R.string.category_lodging
    CardCategory.DINING -> R.string.category_dining
    CardCategory.VISIT_CANDIDATE -> R.string.category_visit_candidate
    CardCategory.ETC -> R.string.category_etc
}

@DrawableRes
internal fun CardCategory.icon(): Int = when (this) {
    CardCategory.SCHEDULE -> JourneyIcons.Ticket
    CardCategory.TRANSIT -> JourneyIcons.Train
    CardCategory.LODGING -> JourneyIcons.Bed
    CardCategory.DINING -> JourneyIcons.Food
    CardCategory.VISIT_CANDIDATE -> JourneyIcons.Places
    CardCategory.ETC -> JourneyIcons.Bookmark
}

/** 교통 카드는 이동 수단에 맞는 아이콘을 쓴다. */
@DrawableRes
internal fun PlanCard.icon(): Int = when ((details as? CardDetails.Transit)?.value?.mode) {
    TransitMode.BUS -> JourneyIcons.Bus
    TransitMode.FLIGHT -> JourneyIcons.Plane
    TransitMode.CAR, TransitMode.TAXI -> JourneyIcons.Car
    TransitMode.WALK -> JourneyIcons.Walk
    else -> category.icon()
}

@StringRes
internal fun CardStatus.label(): Int = when (this) {
    CardStatus.CANDIDATE -> R.string.card_status_candidate
    CardStatus.PLANNED -> R.string.card_status_planned
    CardStatus.CONFIRMED -> R.string.card_status_confirmed
    CardStatus.COMPLETED -> R.string.card_status_completed
    CardStatus.SKIPPED -> R.string.card_status_skipped
}

internal fun CardStatus.tone(): StatusTone = when (this) {
    CardStatus.CONFIRMED, CardStatus.COMPLETED -> StatusTone.Success
    CardStatus.PLANNED -> StatusTone.Brand
    CardStatus.CANDIDATE, CardStatus.SKIPPED -> StatusTone.Neutral
}

@StringRes
internal fun ChecklistGroup.label(): Int = when (this) {
    ChecklistGroup.PACKING -> R.string.group_packing
    ChecklistGroup.BOOKING -> R.string.group_booking
    ChecklistGroup.TODO -> R.string.group_todo
    ChecklistGroup.SHOPPING -> R.string.group_shopping
}

/** 표에 없는 국가 코드는 그대로 쓴다. */
@Composable
internal fun countryName(code: String): String = when (code) {
    "KR" -> stringResource(R.string.country_kr)
    "JP" -> stringResource(R.string.country_jp)
    "OTHER" -> stringResource(R.string.country_other)
    else -> code
}

@Composable
internal fun tripSummary(trip: Trip): String {
    val countries = trip.countries.map { countryName(it) }.joinToString(", ")
    return listOf(TimeText.range(trip.startDate, trip.endDate), countries).filter { it.isNotEmpty() }.joinToString(" · ")
}

@Composable
internal fun locale(): Locale = LocalConfiguration.current.locales[0]

/** `12.24 (목)` */
@Composable
internal fun dateLabel(date: String): String = "${TimeText.monthDay(date)} (${TimeText.weekday(date, locale())})"

/** `1일차 · 12.24 (목) · 지역` */
@Composable
internal fun dayTitle(day: TripDay?): String = if (day == null) {
    stringResource(R.string.plan_unassigned_title)
} else {
    listOfNotNull(stringResource(R.string.plan_day, day.dayNumber), dateLabel(day.travelDate), day.regionLabel?.takeIf { it.isNotBlank() }).joinToString(" · ")
}

/** 목록에 쓰는 한 줄 설명. 분류마다 현장에서 필요한 값만 고른다. */
@Composable
internal fun cardLine(card: PlanCard): String? {
    val parts = when (val details = card.details) {
        is CardDetails.Transit -> with(details.value) {
            listOf(
                lineName, trainOrFlightNo,
                listOfNotNull(depStation, arrStation).joinToString(" → "),
                depPlatform?.let { stringResource(R.string.card_platform, it) },
            )
        }
        is CardDetails.Lodging -> with(details.value) {
            listOf(checkInTime?.let { stringResource(R.string.card_check_in, it) }, checkOutTime?.let { stringResource(R.string.card_check_out, it) }, card.placeName)
        }
        is CardDetails.Dining -> listOf(details.value.cuisine, details.value.businessHours, card.placeName)
        else -> listOf(card.subtitle, card.placeName)
    }
    return parts.filterNot { it.isNullOrBlank() }.joinToString(" · ").ifEmpty { null }
}

private val FIELD_LABELS = mapOf(
    "category" to R.string.field_category, "status" to R.string.field_status, "title" to R.string.field_title, "subtitle" to R.string.field_subtitle,
    "day_id" to R.string.field_day, "start_at" to R.string.field_start, "end_at" to R.string.field_end, "all_day" to R.string.field_all_day,
    "place_name" to R.string.field_place_name, "place_name_local" to R.string.field_place_name_local, "address" to R.string.field_address,
    "phone" to R.string.field_phone, "country_code" to R.string.field_country, "countries" to R.string.field_country, "geom" to R.string.field_geom,
    "cost_amount" to R.string.field_cost_amount, "cost_currency" to R.string.field_cost_currency, "booking_ref" to R.string.field_booking_ref,
    "notes" to R.string.field_notes, "calendar_sync_on" to R.string.field_calendar_sync, "alarm_minutes" to R.string.field_alarms,
    "live_share_on" to R.string.field_live_share, "timezone" to R.string.field_timezone, "start_date" to R.string.field_start_date,
    "end_date" to R.string.field_end_date, "is_checked" to R.string.field_checked, "group_name" to R.string.field_group,
    "region_label" to R.string.field_region, "daily_note" to R.string.field_note,
    "activity_type" to R.string.field_activity_type, "opening_hours" to R.string.field_opening_hours, "admission_fee" to R.string.field_admission_fee,
    "dress_or_prep_note" to R.string.field_prep, "mode" to R.string.field_mode, "operator" to R.string.field_operator,
    "line_name" to R.string.field_line_name, "train_or_flight_no" to R.string.field_number, "dep_station" to R.string.field_dep_station,
    "arr_station" to R.string.field_arr_station, "dep_platform" to R.string.field_dep_platform, "arr_platform" to R.string.field_arr_platform,
    "seat_info" to R.string.field_seat_info, "ic_card_fare" to R.string.field_ic_fare, "transfer_count" to R.string.field_transfers,
    "delay_status" to R.string.field_delay, "hotel_type" to R.string.field_hotel_type, "check_in_time" to R.string.field_check_in,
    "check_out_time" to R.string.field_check_out, "room_type" to R.string.field_room_type, "meal_plan" to R.string.field_meal_plan,
    "onsen_hours" to R.string.field_onsen_hours, "pin_or_access_code" to R.string.field_access_code, "nights" to R.string.field_nights,
    "meal_slot" to R.string.field_meal_slot, "cuisine" to R.string.field_cuisine, "signature_menu" to R.string.field_signature_menu,
    "reservation_url" to R.string.field_reservation_url, "tablelog_or_naver_rating" to R.string.field_rating,
    "business_hours" to R.string.field_business_hours, "priority" to R.string.field_priority, "recommended_time_of_day" to R.string.field_recommended_time,
    "estimated_stay_min" to R.string.field_stay_min, "source_url" to R.string.field_source_url, "reason_memo" to R.string.field_reason,
    "sub_type" to R.string.field_sub_type, "reference_url" to R.string.field_reference_url,
)

/** 서버의 칸 이름에 맞는 문구. `details.mode`처럼 안쪽 칸이면 뒤의 이름을 쓴다. */
@StringRes
internal fun fieldLabel(key: String): Int = FIELD_LABELS[key.substringAfterLast('.')] ?: R.string.field_other

private val OPTION_LABELS = mapOf(
    "mode" to mapOf(
        "rail" to R.string.mode_rail, "shinkansen" to R.string.mode_shinkansen, "subway" to R.string.mode_subway, "bus" to R.string.mode_bus,
        "flight" to R.string.mode_flight, "ferry" to R.string.mode_ferry, "taxi" to R.string.mode_taxi, "car" to R.string.mode_car, "walk" to R.string.mode_walk,
    ),
    "hotel_type" to mapOf(
        "hotel" to R.string.hotel_hotel, "ryokan" to R.string.hotel_ryokan, "pension" to R.string.hotel_pension, "airbnb" to R.string.hotel_airbnb,
    ),
    "meal_plan" to mapOf("breakfast" to R.string.meal_plan_breakfast, "half_board" to R.string.meal_plan_half_board, "none" to R.string.meal_plan_none),
    "meal_slot" to mapOf(
        "breakfast" to R.string.meal_breakfast, "lunch" to R.string.meal_lunch, "dinner" to R.string.meal_dinner, "cafe" to R.string.meal_cafe,
    ),
    "priority" to mapOf("must" to R.string.priority_must, "want" to R.string.priority_want, "optional" to R.string.priority_optional),
    "sub_type" to mapOf(
        "luggage" to R.string.etc_luggage, "sim_wifi" to R.string.etc_sim_wifi, "insurance" to R.string.etc_insurance,
        "exchange" to R.string.etc_exchange, "memo" to R.string.etc_memo,
    ),
)

/** 고르는 칸의 값. 표에 없는 값은 그대로 쓴다. */
@Composable
internal fun optionName(key: String, value: String): String = OPTION_LABELS[key.substringAfterLast('.')]?.get(value)?.let { stringResource(it) } ?: value

/** 충돌한 칸의 값을 화면의 말로 바꾼다. */
@Composable
internal fun valueName(key: String, value: JsonElement, days: List<TripDay>, zone: String): String = when (value) {
    is JsonNull -> stringResource(R.string.value_empty)
    is JsonArray -> value.map { valueName(key, it, days, zone) }.joinToString(", ").ifEmpty { stringResource(R.string.value_empty) }
    is JsonObject -> if (key == "geom") {
        listOfNotNull(value["lat"], value["lng"]).joinToString(", ") { (it as? JsonPrimitive)?.contentOrNull.orEmpty().take(8) }
    } else {
        stringResource(R.string.field_other)
    }
    is JsonPrimitive -> {
        val content = value.contentOrNull.orEmpty()
        when (key) {
            "status" -> (CardStatus.of(content)?.label() ?: TripStatus.of(content)?.label())?.let { stringResource(it) } ?: content
            "category" -> CardCategory.of(content)?.let { stringResource(it.label()) } ?: content
            "group_name" -> ChecklistGroup.decode(content)?.let { stringResource(it.label()) } ?: content
            "countries", "country_code" -> countryName(content)
            "day_id" -> days.find { it.id == content }?.let { dayTitle(it) } ?: content
            "start_at", "end_at" -> CardForm.local(content, zone)?.let { (date, time) -> "${dateLabel(date)} $time" } ?: content
            "all_day", "calendar_sync_on", "live_share_on", "is_checked" -> stringResource(if (content == "true") R.string.value_yes else R.string.value_no)
            else -> optionName(key, content)
        }.ifEmpty { stringResource(R.string.value_empty) }
    }
}
