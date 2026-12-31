package com.seonology.journey.feature.today

import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.network.ApiJson
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.temporal.ChronoUnit

/** 다음 일정 한 줄. 날짜와 시각은 카드의 시간대로 적는다. */
data class NextPlan(
    val cardId: String,
    val tripId: String,
    val category: CardCategory,
    val title: String,
    val date: LocalDate,
    val startAt: String,
    val timezone: String,
    val place: String? = null,
    /** 카드의 시간대에서 오늘까지의 날 수. 0은 오늘, 1은 내일 */
    val inDays: Int = 0,
)

sealed interface TripPhase {
    /** 출발까지 남은 날. 0은 오늘 출발 */
    data class Before(val days: Int) : TripPhase

    /** 여행 며칠째. 1부터 센다. */
    data class During(val day: Int) : TripPhase
}

data class UpcomingTrip(val id: String, val title: String, val startDate: String, val endDate: String, val phase: TripPhase)

/** 휴대폰에 저장된 자료로 오늘 화면을 만든다. */
object TodayModel {
    const val NEXT_COUNT = 3

    /** 여행 중인 것부터, 그다음은 출발이 가까운 순서. 끝난 여행은 뺀다. */
    fun trips(rows: List<TripRow>, now: Instant): List<UpcomingTrip> = rows.mapNotNull { trip ->
        val start = date(trip.startDate) ?: return@mapNotNull null
        val end = date(trip.endDate) ?: return@mapNotNull null
        val today = now.atZone(zone(trip.timezone)).toLocalDate()
        if (trip.status == TripStatus.COMPLETED.value || end.isBefore(today)) return@mapNotNull null
        val until = ChronoUnit.DAYS.between(today, start).toInt()
        UpcomingTrip(trip.id, trip.title, trip.startDate, trip.endDate, if (until >= 0) TripPhase.Before(until) else TripPhase.During(1 - until))
    }.sortedWith(compareBy({ it.phase is TripPhase.Before }, { it.startDate }, { it.id }))

    /** 아직 시작하지 않은 일정을 이른 순서로. 정하지 않은 후보는 뺀다. */
    fun next(rows: List<PlanCardRow>, now: Instant): List<NextPlan> = rows
        .filter { it.status != CardStatus.CANDIDATE.value && (it.startAtMs ?: Long.MIN_VALUE) >= now.toEpochMilli() }
        .sortedBy { it.startAtMs }
        .take(NEXT_COUNT)
        .mapNotNull { row ->
            val zone = zone(row.timezone)
            val date = Instant.ofEpochMilli(row.startAtMs ?: return@mapNotNull null).atZone(zone).toLocalDate()
            NextPlan(
                cardId = row.id,
                tripId = row.tripId,
                category = CardCategory.of(row.category) ?: CardCategory.ETC,
                title = row.title,
                date = date,
                startAt = row.startAt.orEmpty(),
                timezone = row.timezone,
                place = runCatching { ApiJson.decodeFromString<PlanCard>(row.payload).placeName }.getOrNull()?.takeIf { it.isNotBlank() },
                inDays = ChronoUnit.DAYS.between(now.atZone(zone).toLocalDate(), date).toInt(),
            )
        }

    private fun date(text: String): LocalDate? = runCatching { LocalDate.parse(text) }.getOrNull()

    private fun zone(id: String): ZoneId = runCatching { ZoneId.of(id) }.getOrDefault(ZoneId.systemDefault())
}
