package com.seonology.journey.core.media

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

class AutoUploadRuleTest {
    private val tokyo = ZoneId.of("Asia/Tokyo")
    private val harbor = GeoPoint(35.0, 139.0)
    private val trip = TripWindow("t1", LocalDate.of(2027, 5, 3), LocalDate.of(2027, 5, 5), tokyo, listOf(harbor))

    private fun photo(id: String, at: String, location: GeoPoint? = harbor, path: String = "DCIM/Camera/") =
        ScannedMedia(id, path, Instant.parse(at), location)

    private fun decide(vararg media: ScannedMedia, trips: List<TripWindow> = listOf(trip)) = AutoUploadRule.decide(media.toList(), trips)

    @Test
    fun `여행지에서 찍은 사진만 올린다`() {
        val result = decide(
            photo("여행지", "2027-05-04T03:00:00Z"),
            photo("화면 캡처", "2027-05-04T03:00:00Z", path = "Pictures/Screenshots/"),
            photo("한 달 전", "2027-04-01T03:00:00Z"),
            photo("먼 곳", "2027-05-04T03:00:00Z", GeoPoint(43.0, 141.0)),
        )
        assertEquals(
            mapOf(
                "여행지" to UploadDecision.Upload("t1"), "화면 캡처" to UploadDecision.Skip,
                "한 달 전" to UploadDecision.Skip, "먼 곳" to UploadDecision.Ask("t1"),
            ),
            result,
        )
    }

    @Test
    fun `출발 전날과 도착 다음 날까지 여행지 시간으로 센다`() {
        val result = decide(
            photo("전날 0시", "2027-05-01T15:00:00Z"), photo("이틀 전 23시 59분", "2027-05-01T14:59:59Z"),
            photo("다음 날 23시 59분", "2027-05-06T14:59:59Z"), photo("이틀 뒤 0시", "2027-05-06T15:00:00Z"),
        )
        assertEquals(listOf("전날 0시", "다음 날 23시 59분"), result.filterValues { it is UploadDecision.Upload }.keys.toList())
    }

    @Test
    fun `위치가 없으면 한 시간 안의 여행 사진을 따라간다`() {
        val result = decide(
            photo("위치 있음", "2027-05-04T03:00:00Z"),
            photo("50분 뒤", "2027-05-04T03:50:00Z", null),
            photo("3시간 뒤", "2027-05-04T06:00:00Z", null),
        )
        assertEquals(UploadDecision.Upload("t1"), result["50분 뒤"])
        assertEquals(UploadDecision.Ask("t1"), result["3시간 뒤"])
    }

    @Test
    fun `여행이 겹치면 일정과 가까운 여행에 넣는다`() {
        val other = trip.copy(id = "t2", stops = listOf(GeoPoint(35.3, 139.0)))
        assertEquals(UploadDecision.Upload("t2"), decide(photo("a", "2027-05-04T03:00:00Z", GeoPoint(35.25, 139.0)), trips = listOf(trip, other))["a"])
    }
}
