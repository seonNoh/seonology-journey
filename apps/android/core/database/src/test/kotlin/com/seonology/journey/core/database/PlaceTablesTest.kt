package com.seonology.journey.core.database

import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.model.PlaceText
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PlaceTablesTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication())
        .setDriver(AndroidSQLiteDriver()).build()
    private val places = db.places()

    @After
    fun close() = db.close()

    private fun place(id: String, name: String = "장소 $id", lat: Double = 10.0, lng: Double = 20.0) =
        PlaceRow(id, "overture", name, null, null, PlaceText.searchable(name), "cafe", "JP", "01000", lat, lng, null, null, "{}")

    private fun visit(id: String, place: String?, on: String = "2027-01-05", state: String = "confirmed", area: String? = "01000", at: Long = 0) =
        VisitRow(id, place, "방문 $id", null, null, state, "manual", at, on, area, null, null, null, "{}")

    private fun dish(id: String, visit: String, name: String) = VisitDishRow(id, visit, name, null, 900, "JPY", "{}")
    private fun wish(id: String, place: String, archived: Boolean = false) = WishPlaceRow(id, place, null, true, archived, 1, "{}")
    private suspend fun search(text: String) = places.search(PlaceText.searchable(text), text, 20).first().map { it.place.id }

    @Test
    fun `다녀온 곳은 확정한 방문만 세어 최근 순서로 보이고 숨긴 곳은 뺀다`() = runTest {
        listOf("a", "b", "hidden", "suggested").forEach { places.save(place(it)) }
        db.visits().save(visit("1", "a", "2026-05-01"))
        db.visits().save(visit("2", "a", "2026-12-01"))
        db.visits().save(visit("3", "a", "2027-01-01", state = "rejected"))
        db.visits().save(visit("4", "b", "2027-01-02"))
        db.visits().save(visit("5", "hidden"))
        db.visits().save(visit("6", "suggested", state = "suggested"))
        db.visits().save(visit("7", null))
        db.placeProfiles().save(PlaceProfileRow("a", "단골", "창가 자리", false, "{}"))
        db.placeProfiles().save(PlaceProfileRow("hidden", null, null, true, "{}"))
        db.wishPlaces().save(wish("w", "a"))
        val rows = places.observeVisited().first()
        assertEquals(listOf("b", "a"), rows.map { it.place.id })
        assertEquals(PlaceSummary(place("a"), "단골", "창가 자리", 2, "2026-12-01", "w"), rows.last())
        assertEquals(listOf("6"), db.visits().observeSuggested().first().map { it.id })
        assertEquals("2", db.visits().latest("a")?.id)
    }

    @Test
    fun `찜한 곳은 보관한 것을 빼고 방문하지 않은 장소도 찾는다`() = runTest {
        listOf("a", "b", "c").forEach { places.save(place(it)) }
        db.wishPlaces().save(wish("1", "a"))
        db.wishPlaces().save(wish("2", "b"))
        db.wishPlaces().save(wish("3", "c", archived = true))
        assertEquals(listOf("b", "a"), places.observeWished().first().map { it.place.id })
        assertEquals(0 to null, places.observe("c").first()?.let { it.visitCount to it.wishId })
        assertNull(places.observe("x").first())
        assertEquals("1", db.wishPlaces().observePlace("a").first()?.id)
    }

    @Test
    fun `이름, 별칭, 메모, 먹은 메뉴로 찾고 추천에서 받은 장소는 나오지 않는다`() = runTest {
        places.save(place("name", "Cafe Blue・本店"))
        places.save(place("alias", "가"))
        places.save(place("dish", "나"))
        places.save(place("catalog", "Cafe Red"))
        listOf("name", "alias", "dish").forEach { db.visits().save(visit("v-$it", it)) }
        db.placeProfiles().save(PlaceProfileRow("alias", "비 오는 날 카페", "콘센트 많음", false, "{}"))
        db.visitDishes().save(dish("d", "v-dish", "미소 라멘"))
        assertEquals(listOf("name"), search("ｃａｆｅ　blue"))
        assertEquals(listOf("alias"), search("카페"))
        assertEquals(listOf("alias"), search("콘센트"))
        assertEquals(listOf("dish"), search("라멘"))
        assertTrue(search("없는 이름").isEmpty())
        assertTrue(search("?!").isEmpty()) // 기호만 적으면 이름 전체와 일치하지 않는다
    }

    @Test
    fun `방문을 지우면 메뉴도 지우고 시군구마다 확정한 방문을 센다`() = runTest {
        db.visits().save(visit("1", "a", "2026-05-01"))
        db.visits().save(visit("2", "a", "2027-01-01"))
        db.visits().save(visit("3", "b", area = "KR-11010"))
        db.visits().save(visit("4", "b", area = null))
        db.visitDishes().save(dish("d1", "1", "라멘"))
        db.visitDishes().save(dish("d2", "2", "카레"))
        assertEquals(listOf(AreaVisits("01000", 2, "2026-05-01", "2027-01-01"), AreaVisits("KR-11010", 1, "2027-01-05", "2027-01-05")), db.visits().observeAreas().first())
        db.visits().delete("1")
        assertEquals(listOf("d2"), db.visitDishes().observePlace("a").first().map { it.id })
        assertNull(db.visitDishes().find("d1"))
    }

    @Test
    fun `방문에 쓴 돈은 연결된 거래에서 환불을 빼고 더한다`() = runTest {
        db.visits().save(visit("1", "a"))
        suspend fun pay(id: String, minor: Long, type: String = "expense", visit: String? = "1", status: String = "posted") = db.transactions()
            .save(TransactionRow(id, type, status, "2027-01-05", minor, null, null, null, false, """{"visit_id":${visit?.let { "\"$it\"" }}}"""))
        pay("t1", 2_000)
        pay("t2", 300, "refund")
        pay("t3", 9_000, status = "voided")
        pay("t4", 50, visit = null)
        assertEquals(listOf(VisitSpent("1", 1_700)), db.visits().observeSpent("a").first())
        assertTrue(db.visits().observeSpent("b").first().isEmpty())
    }

    @Test
    fun `사각형 안의 장소와 등록할 구역을 바꿔 넣는다`() = runTest {
        places.save(place("in", lat = 10.001))
        places.save(place("out", lat = 11.0))
        places.save(place("unused", lat = 10.001))
        db.visits().save(visit("1", "in"))
        db.visits().save(visit("2", "out"))
        assertEquals(listOf("in"), places.within(9.99, 19.99, 10.01, 20.01).map { it.place.id })

        fun item(id: String, expires: Long) = GeofenceItemRow(id, GeofenceItemRow.WISH, "p", "찜", 10.0, 20.0, 200, "enter", null, expires)
        db.geofenceItems().replace(listOf(item("a", 100), item("b", 5)))
        assertEquals(listOf("a"), db.geofenceItems().active(10).map { it.id })
        db.geofenceItems().replace(listOf(item("c", 100)))
        assertNull(db.geofenceItems().find("a"))
    }

    @Test
    fun `지난 방문 묶음은 새 여행을 기다리고 여행의 번호가 바뀌면 따라간다`() = runTest {
        val batches = db.visitBatches()
        batches.add(listOf(VisitBatchRow("b1", """{"visits":[{"trip_id":"temp"}]}""", 2, createdAt = 1), VisitBatchRow("b2", "{}", 500, nextAttemptAt = 50, createdAt = 2)))
        db.outbox().save(OutboxEntry(opId = "op", entity = "trip", entityId = "temp", method = "POST", path = "trips", createdAt = 1))
        assertNull(batches.next(10))
        assertEquals("b2", batches.next(50)?.id)
        assertEquals(50L, batches.nextAttemptAt(10))
        db.outbox().delete("op")
        batches.moveTrip("temp", "server")
        assertEquals("""{"visits":[{"trip_id":"server"}]}""", batches.next(10)?.body)
        assertEquals(VisitBatchCounts(502, 0), batches.observeCounts().first())
        batches.save(batches.next(10)!!.copy(state = VisitBatchRow.FAILED))
        assertEquals(VisitBatchCounts(500, 2), batches.observeCounts().first())
    }

    @Test
    fun `구역의 좌표는 문자열에 나오지 않고 로그아웃하면 지워진다`() = runTest {
        val zone = PrivateZoneRow("z", "집", 12.345, 67.89, 200, "{}")
        db.privateZones().save(zone)
        places.save(place("a"))
        assertFalse("12.345" in "${db.privateZones().all()}")
        db.wipe()
        assertTrue(db.privateZones().all().isEmpty())
        assertNull(places.find("a"))
    }

    @Test
    fun `스키마 파일에 4단계의 테이블이 모두 있고 외래키는 없다`() {
        fun schema(version: Int) = File("schemas/com.seonology.journey.core.database.JourneyDatabase/$version.json").readText()
        fun tables(text: String) = Regex("\"tableName\": \"(\\w+)\"").findAll(text).map { it.groupValues[1] }.toSet()
        assertEquals(
            setOf("place", "place_profile", "visit", "visit_dish", "wish_place", "private_zone", "geofence_item", "discover_snapshot", "visit_batch"),
            tables(schema(3)) - tables(schema(2)),
        )
        assertFalse("\"foreignKeys\"" in schema(3) && "FOREIGN KEY" in schema(3))
    }
}
