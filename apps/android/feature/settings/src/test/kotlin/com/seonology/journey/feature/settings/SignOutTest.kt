package com.seonology.journey.feature.settings

import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncOutcome
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class SignOutTest {
    private val f = Fixtures()
    private val uploads = Uploads()
    private var ended = 0
    private val signOut = SignOut(f.db.outbox(), uploads, f.engine::run) { ended++ }

    private class Uploads : PendingUploads {
        val counts = MutableStateFlow(UploadCounts())
        var started = 0
        override fun counts() = counts
        override fun send() {
            started++
        }
    }

    @After
    fun close() = f.db.close()

    private suspend fun edit(id: String) {
        f.trip(id)
        f.engine.save(Edits.updateTrip(id, json("""{"title":"새 이름"}""")))
    }

    @Test
    fun `남은 변경과 사진의 건수를 센다`() = runBlocking {
        assertTrue(signOut.unsent().first().isEmpty)
        edit("a")
        edit("b")
        uploads.counts.value = UploadCounts(waiting = 3, failed = 1)
        val unsent = signOut.unsent().first()
        assertEquals(Unsent(changes = 2, uploads = 3, failedUploads = 1), unsent)
        assertEquals(4, unsent.allUploads)
    }

    @Test
    fun `보내지 못한 영수증도 건수에 넣고 모두 보낼 때까지 기다린다`() = runBlocking {
        uploads.counts.value = UploadCounts(receipts = 2, failedReceipts = 1)
        val unsent = signOut.unsent().first()
        assertEquals(Unsent(receipts = 2, failedReceipts = 1), unsent)
        assertFalse(unsent.isEmpty)
        assertEquals(3, unsent.allReceipts)
        val result = async { signOut.send() }
        delay(300)
        assertFalse(result.isCompleted)
        uploads.counts.value = UploadCounts(failedReceipts = 1)
        assertEquals("실패한 영수증은 확인이 필요하다", SendProblem.Blocked, result.await())
    }

    @Test
    fun `지난 방문도 건수에 넣고 모두 보낼 때까지 기다린다`() = runBlocking {
        uploads.counts.value = UploadCounts(visits = 500, failedVisits = 2)
        val unsent = signOut.unsent().first()
        assertEquals(Unsent(visits = 500, failedVisits = 2), unsent)
        assertEquals(Triple(500, 2, 502), Triple(unsent.sendable, unsent.stuck, unsent.allVisits))
        val result = async { signOut.send() }
        delay(300)
        assertFalse(result.isCompleted)
        uploads.counts.value = UploadCounts(failedVisits = 2)
        assertEquals("거절된 방문은 확인이 필요하다", SendProblem.Blocked, result.await())
    }

    @Test
    fun `이동 경로도 건수에 넣고 모두 보낼 때까지 기다린다`() = runBlocking {
        uploads.counts.value = UploadCounts(tracks = 4, failedTracks = 1)
        val unsent = signOut.unsent().first()
        assertEquals(Unsent(tracks = 4, failedTracks = 1), unsent)
        assertEquals(Triple(4, 1, 5), Triple(unsent.sendable, unsent.stuck, unsent.allTracks))
        val result = async { signOut.send() }
        delay(300)
        assertFalse(result.isCompleted)
        uploads.counts.value = UploadCounts(failedTracks = 1)
        assertEquals("거절된 경로는 확인이 필요하다", SendProblem.Blocked, result.await())
    }

    @Test
    fun `모두 보낼 때까지 기다린다`() = runBlocking {
        edit("a")
        uploads.counts.value = UploadCounts(waiting = 1)
        val result = async { signOut.send() }
        delay(300)
        assertFalse(result.isCompleted) // 사진이 남아 있다
        uploads.counts.value = UploadCounts()
        assertNull(result.await())
        assertEquals(1, uploads.started)
        assertEquals(1, f.server.sent.size)
        assertEquals(0, ended) // 지우는 일은 따로 부른다
    }

    @Test
    fun `연결되지 않으면 자료를 지우지 않고 이유를 돌려준다`() = runBlocking {
        edit("a")
        f.server.answer = { SendResult.Retry("offline", offline = true) }
        assertEquals(SendProblem.Offline, signOut.send())
        f.server.answer = { SendResult.SignedOut }
        // 다시 보낼 시각이 되지 않은 요청은 건너뛰므로, 로그인 만료는 새 변경으로 확인한다.
        edit("b")
        assertEquals(SendProblem.LoginExpired, signOut.send())
        assertEquals(0, ended)
    }

    @Test
    fun `서버가 거절한 변경은 보낼 수 없다고 알린다`() = runBlocking {
        edit("a")
        f.server.answer = { SendResult.Rejected("http_400") }
        assertEquals(SendProblem.Blocked, signOut.send())
        assertEquals(Unsent(blocked = 1), signOut.unsent().first())
    }

    @Test
    fun `보낼 것이 없으면 연결이 없어도 막지 않는다`() = runBlocking {
        val offline = SignOut(f.db.outbox(), uploads, { SyncOutcome.RetryIn(30_000) }) { ended++ }
        assertNull(offline.send())
        offline.finish()
        assertEquals(1, ended)
    }
}
