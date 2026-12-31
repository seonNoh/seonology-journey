package com.seonology.journey.core.database

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class DaoTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication())
        .setDriver(AndroidSQLiteDriver()).build()

    @After
    fun close() = db.close()

    private fun entry(op: String, id: String, at: Long, state: String = OutboxEntry.PENDING, parent: String? = null, next: Long = 0) =
        OutboxEntry(opId = op, entity = "card", entityId = id, parentId = parent, method = "PATCH", path = "p", state = state, nextAttemptAt = next, createdAt = at)

    @Test
    fun `앞선 변경이 남은 항목과 상위 항목이 없는 항목은 건너뛴다`() = runTest {
        val dao = db.outbox()
        dao.save(entry("1", "a", 1, OutboxEntry.CONFLICT))
        dao.save(entry("2", "a", 2)) // 충돌을 고르기 전이라 대기
        dao.save(entry("3", "trip", 3, next = 500))
        dao.save(entry("4", "day", 4, parent = "trip")) // 여행을 먼저 보내야 함
        dao.save(entry("5", "b", 5))
        assertEquals("5", dao.next(100)?.opId)
        dao.delete("5")
        assertNull(dao.next(100))
        assertEquals(500L, dao.nextAttemptAt(100))
        assertEquals("3", dao.next(500)?.opId)
        dao.delete("3")
        assertEquals("4", dao.next(500)?.opId)
        assertEquals(4L, dao.lastCreatedAt())
    }

    @Test
    fun `앱이 꺼지며 남은 전송 중 표시를 되돌린다`() = runTest {
        db.outbox().save(entry("1", "a", 1, OutboxEntry.SENDING))
        assertNull(db.outbox().next(1))
        db.outbox().resetSending()
        assertEquals("1", db.outbox().next(1)?.opId)
    }

    @Test
    fun `이번 달 지출은 환불을 빼고 취소와 이체를 제외한다`() = runTest {
        fun row(id: String, type: String, minor: Long, status: String = "confirmed", on: String = "2027-01-10") =
            TransactionRow(id, type, status, on, minor, null, null, null, false, "{}")
        db.withWriteTransaction {
            listOf(
                row("1", "expense", 3_000), row("2", "refund", 500), row("3", "transfer", 9_000),
                row("4", "expense", 700, status = "voided"), row("5", "expense", 100, on = "2026-12-31"),
            ).forEach { db.transactions().save(it) }
        }
        assertEquals(2_500L, db.transactions().observeSpent("2027-01-01", "2027-01-31").first())
    }
}
