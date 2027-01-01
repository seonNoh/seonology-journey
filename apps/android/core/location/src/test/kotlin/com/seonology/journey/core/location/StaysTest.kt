package com.seonology.journey.core.location

import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofenceStatusCodes
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.GeofenceTarget
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.util.TimeZone

/** 머문 기록과 지오펜스의 신호 구분. 지금은 1월 10일 10시이다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "ko")
class StaysTest {
    private val f = Fixtures()
    private val zone = TimeZone.getDefault()
    private val point = GeoPoint(35.0, 135.0)
    private val saved = mutableListOf<LocalChange.Create>()

    @Before
    fun tokyo() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun close() {
        TimeZone.setDefault(zone)
        f.db.close()
    }

    private suspend fun stay(vararg ids: String, at: GeoPoint? = point) =
        StayRecorder(f.context, f.fences, f.db.planCards(), f.db.tripDays(), f.preferences, { saved += it }) { f.now }.stayed(ids.toList(), at)

    private fun LocalChange.Create.text(key: String) = (body[key] as? JsonPrimitive)?.contentOrNull

    @Test
    fun `머문 장소를 확인 전 방문으로 기록한다`() = runBlocking {
        assertTrue(stay(f.fence(GeofenceKind.WISH, "p1", name = "카페", dwell = 10)))
        val visit = saved.single()
        assertEquals(Entities.VISIT to "visits", visit.entity to visit.path)
        assertEquals(
            listOf("geofence", "suggested", "2027-01-10T09:50:00+09:00", "Asia/Tokyo", "p1", "카페"),
            listOf("source", "state", "arrived_at", "timezone", "place_id", "place_name").map { visit.text(it) },
        )
        // 현재 위치는 보내지 않는다.
        assertFalse("geom" in visit.body)
    }

    @Test
    fun `시각이 맞는 일정은 card로, 시각이 없거나 다른 일정은 geofence로 기록한다`() = runBlocking {
        f.trip()
        f.card("아침", "dining", day = "day-1", start = "2027-01-10T00:30:00Z")
        f.card("저녁", "dining", day = "day-1", lat = 35.1, start = "2027-01-10T10:00:00Z")
        f.card("시장", lat = 35.2)
        assertTrue(stay(f.fence(GeofenceKind.TODAY, "아침", dwell = 10)))
        assertTrue(stay(f.fence(GeofenceKind.TODAY, "저녁", lat = 35.1, dwell = 10), at = GeoPoint(35.1, 135.0)))
        assertTrue(stay(f.fence(GeofenceKind.TODAY, "시장", lat = 35.2, dwell = 15), at = GeoPoint(35.2, 135.0)))
        assertEquals(listOf("card", "geofence", "geofence"), saved.map { it.text("source") })
        assertEquals(listOf("아침", "저녁", "시장"), saved.map { it.text("card_id") })
        assertTrue(saved.all { it.text("trip_id") == Fixtures.TRIP && "geom" in it.body && "place_id" !in it.body })
    }

    @Test
    fun `조용한 시간에도, 이미 알린 곳에서도 기록한다`() = runBlocking {
        f.settings(from = "09:00", to = "12:00")
        SentAlerts(f.context).nearby(listOf("p1"), f.now.localDate()) { true }
        assertTrue(stay(f.fence(GeofenceKind.REVISIT, "p1", dwell = 10)))
    }

    @Test
    fun `기록 제외 구역 안에서는 기록하지 않는다`() = runBlocking {
        f.zone()
        val cafe = f.fence(GeofenceKind.WISH, "p1", dwell = 10)
        val far = f.fence(GeofenceKind.WISH, "p2", lat = 35.003, dwell = 10)
        assertFalse(stay(cafe, at = null))
        assertFalse(stay(far))
        assertTrue(saved.isEmpty())
    }

    @Test
    fun `여러 구역에 함께 들어 있으면 가장 가까운 한 곳만 기록한다`() = runBlocking {
        val near = f.fence(GeofenceKind.REVISIT, "가까운 곳", lat = 35.0001, dwell = 15)
        val next = f.fence(GeofenceKind.WISH, "옆 가게", lat = 35.001, dwell = 10)
        assertFalse(stay(next)) // 더 가까운 곳의 신호를 기다린다
        assertTrue(stay(next, near))
        assertEquals("가까운 곳", saved.single().text("place_id"))
    }

    @Test
    fun `시각이 맞는 일정은 더 가까운 가게보다 먼저 기록한다`() = runBlocking {
        f.trip()
        f.card("아침", "dining", day = "day-1", start = "2027-01-10T00:30:00Z")
        assertTrue(stay(f.fence(GeofenceKind.WISH, "옆 가게", dwell = 10), f.fence(GeofenceKind.TODAY, "아침", lat = 35.0005, dwell = 10)))
        assertEquals("아침", saved.single().text("card_id"))
    }

    @Test
    fun `머무는 동안 다시 등록해도 12시간 안에는 한 번만 기록한다`() = runBlocking {
        val hotel = f.fence(GeofenceKind.REVISIT, "숙소", dwell = 15)
        assertTrue(stay(hotel))
        f.now = f.now.plusSeconds(11 * 3_600)
        assertFalse(stay(hotel))
        f.now = f.now.plusSeconds(2 * 3_600)
        assertTrue(stay(hotel))
        assertEquals(2, saved.size)
    }

    @Test
    fun `교통 일정과 끝낸 일정은 기록하지 않는다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1")
        f.card("다녀온 곳", status = "completed")
        assertFalse(stay(f.fence(GeofenceKind.TODAY, "공항행"), f.fence(GeofenceKind.TODAY, "다녀온 곳", dwell = 15)))
    }

    @Test
    fun `신호와 오류에 따라 할 일을 나눈다`() {
        fun action(transition: Int, vararg ids: String, error: Int? = null) = FenceAction.of(error, transition, ids.toList())
        assertEquals(FenceAction.Enter, action(Geofence.GEOFENCE_TRANSITION_ENTER, "wish:p1"))
        assertEquals(FenceAction.Dwell, action(Geofence.GEOFENCE_TRANSITION_DWELL, "road_station:p1"))
        assertEquals(FenceAction.Refresh, action(Geofence.GEOFENCE_TRANSITION_EXIT, "move:here"))
        assertEquals(FenceAction.Ignore, action(Geofence.GEOFENCE_TRANSITION_EXIT, "wish:p1"))
        assertEquals(FenceAction.Ignore, action(Geofence.GEOFENCE_TRANSITION_ENTER, "0190c0de-0000-7000-8000-000000000001"))
        assertEquals(FenceAction.Refresh, action(-1, error = GeofenceStatusCodes.GEOFENCE_NOT_AVAILABLE))
        assertEquals(FenceAction.Invalidate, action(-1, error = GeofenceStatusCodes.GEOFENCE_TOO_MANY_GEOFENCES))
    }

    @Test
    fun `종류에 맞는 전환만 감지하고, 만들 수 있는 지오펜스이다`() {
        fun detected(kind: GeofenceKind, dwell: Int?) = GeofenceTarget(kind, "p1", "", 35.0, 135.0, dwell).let {
            assertEquals(it.requestId, geofence(it).requestId)
            transitions(it)
        }
        val both = Geofence.GEOFENCE_TRANSITION_ENTER or Geofence.GEOFENCE_TRANSITION_DWELL
        assertEquals(Geofence.GEOFENCE_TRANSITION_ENTER, detected(GeofenceKind.TODAY, null))
        assertEquals(both, detected(GeofenceKind.WISH, 10))
        assertEquals(both, detected(GeofenceKind.REVISIT, 15))
        assertEquals(Geofence.GEOFENCE_TRANSITION_DWELL, detected(GeofenceKind.ROAD_STATION, 5))
        assertEquals(Geofence.GEOFENCE_TRANSITION_EXIT, detected(GeofenceKind.MOVE, null))
    }

    @Test
    fun `저장한 구역을 그대로 다시 읽는다`() = runBlocking {
        val target = GeofenceTarget(GeofenceKind.REVISIT, "p1", "온천", 35.0, 135.0, 15)
        f.db.geofenceItems().replace(listOf(target.row(f.now.toEpochMilli() + 1)))
        assertEquals(target, f.db.geofenceItems().active(f.now.toEpochMilli()).single().target())
        assertNull(f.db.geofenceItems().active(f.now.toEpochMilli() + 1).singleOrNull())
    }
}
