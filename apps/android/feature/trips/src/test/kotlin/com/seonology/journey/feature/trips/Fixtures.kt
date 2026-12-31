package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.core.database.TripRow

/** 시험에 쓰는 지어낸 자료. 서버의 응답과 같은 JSON에서 만든다. */
internal object Fixtures {
    fun trip(
        id: String = "t1", title: String = "겨울 온천 여행", start: String = "2020-12-24", end: String = "2020-12-26",
        status: String = "planning", countries: String = "\"JP\"", timezone: String = "Asia/Tokyo", version: Int = 1, liveShare: Boolean = false,
    ): Trip = decode<Trip>(
        """{"id":"$id","title":"$title","countries":[$countries],"regions":[],"start_date":"$start","end_date":"$end","timezone":"$timezone",
        "status":"$status","live_share_on":$liveShare,"tags":[],"created_by":"u","updated_by":"u","version":$version,
        "created_at":"2020-12-01T00:00:00Z","updated_at":"2020-12-01T00:00:00Z"}""",
    )!!

    fun row(id: String, start: String, end: String, title: String = "여행 $id") = TripRow(id, title, "planning", start, end, "Asia/Tokyo", "{}")

    fun day(number: Int, date: String, region: String? = null) =
        TripDay(id = "d$number", tripId = "t1", dayNumber = number, travelDate = date, version = 1, regionLabel = region)

    /** [more]는 `"day_id":"d1"`처럼 카드에 더할 칸 */
    fun card(
        id: String, category: String = "schedule", title: String = "일정 $id", status: String = "planned", more: String = "", details: String = "",
    ): PlanItem {
        val payload = """{"id":"$id","trip_id":"t1","category":"$category","status":"$status","title":"$title","timezone":"Asia/Tokyo","all_day":false,
            "sort_order":0,"geofence_radius_m":350,"calendar_sync_on":false,"alarm_minutes":[],
            "details":{"category":"$category"${if (details.isEmpty()) "" else ",$details"}},
            "created_by":"u","updated_by":"u","version":1,"created_at":"2020-12-01T00:00:00Z","updated_at":"2020-12-01T00:00:00Z"
            ${if (more.isEmpty()) "" else ",$more"}}"""
        return PlanItem(decode(payload) ?: error("카드를 읽지 못했습니다: $payload"), json(payload))
    }
}
