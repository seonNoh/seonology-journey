package com.seonology.journey.core.database

import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.model.NearbyLocal
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File
import java.time.LocalDate

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class TripTablesTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication())
        .setDriver(AndroidSQLiteDriver()).build()

    @After
    fun close() = db.close()

    private fun trip(id: String, start: String = "2027-01-10", status: String = "planning") = TripRow(id, id, status, start, start, "Asia/Tokyo", "{}")

    private fun card(id: String, trip: String = "t", at: Long? = null, order: Double = 1.0, status: String = "planned", lat: Double? = null) = PlanCardRow(
        id, trip, null, "visit_candidate", status, id, null, at, "Asia/Tokyo", order, lat, lat?.let { 139.0 }, 350, null, "{}",
    )

    private fun upload(id: String, trip: String?) = UploadItem(id, "m$id", "original", "file:///$id", "{}", 1, false, false, createdAt = 1, tripId = trip)

    private fun create(id: String, entity: String = "trip", path: String = "trips") =
        OutboxEntry(opId = "op-$id", entity = entity, entityId = id, method = "POST", path = path, createdAt = 1)

    @Test
    fun `다음 일정은 여러 여행을 합쳐 이른 순서로 찾고 끝난 일정과 지운 여행은 뺀다`() = runTest {
        db.trips().save(trip("t"))
        db.trips().save(trip("u"))
        listOf(
            card("past", at = 50), card("later", at = 300), card("soon", "u", at = 200), card("skipped", at = 150, status = "skipped"),
            card("noTime"), card("deletedTrip", "x", at = 120),
        ).forEach { db.planCards().save(it) }
        assertEquals(listOf("soon", "later"), db.planCards().observeUpcoming(100, 5).first().map { it.id })
        assertEquals(listOf("soon"), db.planCards().observeUpcoming(100, 1).first().map { it.id })
    }

    @Test
    fun `저장한 행으로 여행 고르기와 근처 계산을 바로 한다`() = runTest {
        db.trips().save(trip("later", "2027-03-01"))
        db.trips().save(trip("soon", "2027-01-10"))
        assertEquals("soon", ActiveTrip.select(db.trips().observeAll().first(), LocalDate.parse("2027-01-01"))?.id)
        db.planCards().save(card("near", order = 2.0, lat = 35.001))
        db.planCards().save(card("far", order = 1.0, lat = 36.0))
        val cards = db.planCards().observe("t").first()
        assertEquals(listOf("far", "near"), cards.map { it.id })
        assertEquals(listOf("near"), NearbyLocal.within(cards, emptyList(), LocalDate.parse("2027-01-10"), 35.0, 139.0).map { it.first.id })
    }

    @Test
    fun `아직 보내지 않은 여행의 사진은 기다리고 여행의 번호가 바뀌면 따라간다`() = runTest {
        db.uploads().save(upload("a", "temp"))
        db.outbox().save(create("temp"))
        assertNull(db.uploads().next(wifi = true, charging = true))
        db.uploads().save(upload("b", null))
        assertEquals("b", db.uploads().next(wifi = true, charging = true)?.id)

        db.outbox().delete("op-temp")
        db.uploads().moveTrip("temp", "server")
        assertEquals(listOf("server"), db.uploads().observeActive().first().mapNotNull { it.tripId })
        assertEquals("a", db.uploads().next(wifi = true, charging = true)?.id)
    }

    @Test
    fun `번호가 어디에 들어 있든 그 번호를 가리키는 요청을 찾는다`() = runTest {
        val entry = create("card", "plan_card", "trips/T/cards")
        listOf(
            create("T"), entry.copy(opId = "path"), entry.copy(opId = "parent", path = "p", parentId = "T"), entry.copy(opId = "body", path = "p", body = """{"trip_id":"T"}"""),
            entry.copy(opId = "base", path = "p", base = """{"a":"T"}"""), entry.copy(opId = "other", path = "p"),
        ).forEach { db.outbox().save(it) }
        assertEquals(setOf("op-T", "path", "parent", "body", "base"), db.outbox().mentioning("T").map { it.opId }.toSet())
    }

    @Test
    fun `로그아웃하면 모든 테이블을 비운다`() = runTest {
        db.trips().save(trip("t"))
        db.planCards().save(card("c"))
        db.outbox().save(create("t"))
        db.uploads().save(upload("a", "t"))
        db.sync().saveState(SyncState(cursor = "c1", generation = 1, complete = true, entities = "trip"))
        db.sync().saveAlias(IdAlias("temp", "t", "trip", 1))
        db.userSettings().save(UserSettingsRow("sub", "ko", "system", "{}"))
        db.wipe()
        assertTrue(db.trips().observeAll().first().isEmpty())
        assertNull(db.planCards().find("c"))
        assertNull(db.outbox().next(10))
        assertNull(db.uploads().next(wifi = true, charging = true))
        assertNull(db.sync().state())
        assertTrue(db.sync().observeAliases().first().isEmpty())
        assertNull(db.userSettings().observe().first())
    }

    @Test
    fun `스키마 파일에 2단계의 테이블이 모두 있다`() {
        val schema = File("schemas/com.seonology.journey.core.database.JourneyDatabase/1.json").readText()
        val tables = listOf(
            "trip", "trip_day", "plan_card", "checklist", "checklist_template", "media", "user_settings", "notification",
            "transactions", "outbox", "sync_index", "sync_state", "id_alias", "upload_items",
        )
        assertEquals(tables.toSet(), Regex("\"tableName\": \"(\\w+)\"").findAll(schema).map { it.groupValues[1] }.toSet())
        assertTrue(schema.substringAfter("\"upload_items\"").contains("\"columnName\": \"tripId\""))
    }
}
