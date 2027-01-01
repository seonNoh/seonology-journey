package com.seonology.journey.core.database

import androidx.sqlite.SQLiteConnection
import androidx.sqlite.driver.AndroidSQLiteDriver
import androidx.sqlite.execSQL
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.json.JSONArray
import org.json.JSONObject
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

/** 1.16.0의 DB를 `schemas/1.json`으로 만들고, 앱과 같은 설정으로 열어 이관한다. Room은 여는 동안 표의 형식이 버전 2와 같은지 검사한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class MigrationTest {
    private val context = RuntimeEnvironment.getApplication()
    private val driver = AndroidSQLiteDriver()

    private fun schema(version: Int) =
        JSONObject(File("schemas/com.seonology.journey.core.database.JourneyDatabase/$version.json").readText()).getJSONObject("database")

    private fun JSONArray.objects() = (0 until length()).map { getJSONObject(it) }

    private fun createVersion1(fill: (SQLiteConnection) -> Unit) {
        val file = context.getDatabasePath("journey-v2.db")
        file.parentFile?.mkdirs()
        val connection = driver.open(file.path)
        val database = schema(1)
        for (entity in database.getJSONArray("entities").objects()) {
            fun run(sql: String) = connection.execSQL(sql.replace("\${TABLE_NAME}", entity.getString("tableName")))
            run(entity.getString("createSql"))
            entity.optJSONArray("indices")?.objects()?.forEach { run(it.getString("createSql")) }
        }
        database.getJSONArray("setupQueries").let { queries -> (0 until queries.length()).forEach { connection.execSQL(queries.getString(it)) } }
        connection.execSQL("PRAGMA user_version = 1")
        fill(connection)
        connection.close()
    }

    private fun open() = DatabaseModule.database(context, driver)

    @Test
    fun `보내지 않은 변경과 사진, 여행, 거래를 지우지 않고 버전 2로 올린다`() = runBlocking {
        createVersion1 { db ->
            db.execSQL(
                """INSERT INTO outbox (opId, entity, entityId, parentId, method, path, resource, baseVersion, base, body, theirs, state, attempts, nextAttemptAt, lastError, createdAt)
                VALUES ('op-1', 'plan_card', 'card', 'trip', 'PATCH', 'cards/card', 'cards/card', 3, '{"title":"점심"}', '{"title":"저녁"}', NULL, 'pending', 2, 0, 'http_503', 10),
                       ('op-2', 'trip', 'trip', NULL, 'PATCH', 'trips/trip', 'trips/trip', 1, '{"title":"가"}', '{"title":"나"}', '{"title":"다"}', 'conflict', 1, 0, NULL, 11)""",
            )
            db.execSQL(
                """INSERT INTO upload_items (id, mediaId, role, uri, request, byteSize, needsWifi, needsCharging, state, sentBytes, attempts, lastError, createdAt, tripId)
                VALUES ('up-1', 'm1', 'original', 'file:///a.jpg', '{"a":1}', 1234, 1, 0, 'queued', 100, 1, 'x', 20, 'trip'), ('up-2', 'm2', 'original', 'file:///b.jpg', '{}', 5, 0, 0, 'failed', 0, 9, 'y', 21, NULL)""",
            )
            db.execSQL("INSERT INTO trip (id, title, status, startDate, endDate, timezone, payload) VALUES ('trip', '교토', 'planning', '2027-01-10', '2027-01-12', 'Asia/Tokyo', '{\"id\":\"trip\"}')")
            db.execSQL("INSERT INTO transactions (id, type, status, bookedOn, baseMinorJpy, merchant, categoryId, tripId, private, payload) VALUES ('tx', 'expense', 'posted', '2027-01-10', 3482, '시험 상점', 'food', 'trip', 1, '{\"id\":\"tx\"}')")
            db.execSQL("INSERT INTO sync_state (id, cursor, generation, complete, entities) VALUES (1, 'c9', 4, 1, 'trip')")
        }

        val db = open()
        try {
            assertEquals(
                listOf(
                    OutboxEntry(
                        "op-1", "plan_card", "card", "trip", "PATCH", "cards/card", "cards/card", 3, """{"title":"점심"}""", """{"title":"저녁"}""",
                        attempts = 2, lastError = "http_503", createdAt = 10,
                    ),
                ),
                db.outbox().forEntity("card"),
            )
            assertEquals(listOf("op-2"), db.outbox().observeProblems().first().map { it.opId })
            assertEquals(
                listOf(
                    UploadItem("up-1", "m1", "original", "file:///a.jpg", """{"a":1}""", 1234, needsWifi = true, needsCharging = false, sentBytes = 100, attempts = 1, lastError = "x", createdAt = 20, tripId = "trip"),
                    UploadItem("up-2", "m2", "original", "file:///b.jpg", "{}", 5, needsWifi = false, needsCharging = false, state = "failed", attempts = 9, lastError = "y", createdAt = 21),
                ),
                db.uploads().observeActive().first(),
            )
            assertEquals(TripRow("trip", "교토", "planning", "2027-01-10", "2027-01-12", "Asia/Tokyo", """{"id":"trip"}"""), db.trips().find("trip"))
            // 새 열은 Kotlin의 기본값과 같은 값으로 채운다.
            assertEquals(
                TransactionRow("tx", "expense", "posted", "2027-01-10", 3_482, "시험 상점", "food", "trip", true, """{"id":"tx"}"""),
                db.transactions().find("tx"),
            )
            assertEquals(3_482L, db.transactions().observeSpent("2027-01-01", "2027-01-31").first())
            assertEquals("c9", db.sync().state()?.cursor)
            // 새 테이블에 바로 쓸 수 있다.
            assertNull(db.accounts().find("a"))
            assertEquals(ReceiptUploadCounts(0, 0), db.receiptUploads().counts().first())
        } finally {
            db.close()
        }
        // 다시 열어도 이관을 되풀이하지 않고 자료가 남아 있다.
        open().run {
            assertEquals(1, outbox().forEntity("card").size)
            close()
        }
    }

    @Test
    fun `이관한 표는 새로 만든 표와 같다`() = runBlocking {
        createVersion1 {}
        open().apply { trips().find("x") }.close()
        val connection = driver.open(context.getDatabasePath("journey-v2.db").path)
        val statement = connection.prepare("SELECT name FROM sqlite_master WHERE type IN ('table', 'index') AND name NOT LIKE 'sqlite_%' AND name NOT IN ('android_metadata', 'room_master_table')")
        val migrated = buildSet { while (statement.step()) add(statement.getText(0)) }
        statement.close()
        connection.close()
        val expected = schema(2).getJSONArray("entities").objects().flatMap { entity ->
            listOf(entity.getString("tableName")) + entity.optJSONArray("indices")?.objects().orEmpty().map { it.getString("name") }
        }
        assertEquals(expected.toSet(), migrated)
    }

    @Test
    fun `전송 대기 자료를 지우는 이관을 쓰지 않는다`() {
        val sources = File("src/main").walk().filter { it.extension == "kt" }.map { it.readText() }.toList()
        assertTrue(sources.isNotEmpty())
        assertFalse(sources.any { Regex("""\.fallbackToDestructiveMigration""").containsMatchIn(it) })
    }
}
