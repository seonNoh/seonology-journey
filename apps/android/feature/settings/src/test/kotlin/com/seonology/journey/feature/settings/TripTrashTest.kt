package com.seonology.journey.feature.settings

import com.seonology.journey.core.database.IdAlias
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import retrofit2.HttpException
import retrofit2.Response
import java.io.IOException
import java.util.concurrent.TimeUnit

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class TripTrashTest {
    private val f = Fixtures()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val restored = mutableListOf<String>()
    private var failure: Exception? = null
    private var clock = 1_800_000_000_000L

    private fun trash() = TripTrash(
        f.context, f.db.trips(), f.db.outbox(), f.transactor, f.engine, SyncTrigger { f.syncs++ },
        {
            failure?.let { error -> throw error }
            restored += it
        },
        { clock },
    )

    private suspend fun watched(): TripTrash = trash().also {
        scope.launch { it.watch() }
        delay(300) // 첫 목록을 받을 때까지. 그 전에 지운 여행은 기록하지 않는다
    }

    private fun TripTrash.ids() = items.value.map { it.id }

    @After
    fun close() {
        scope.cancel()
        f.db.close()
    }

    @Test
    fun `지운 여행을 기록하고, 보내지 않은 삭제는 서버에 묻지 않고 되살린다`() = runBlocking {
        f.trip("a", "겨울 여행")
        f.trip("b")
        val trash = watched()
        f.engine.save(Edits.deleteTrip("a"))
        waitUntil("휴지통") { trash.ids() == listOf("a") }
        assertEquals("겨울 여행", trash.items.value.single().title)

        assertEquals(RestoreResult.Restored, trash.restore("a"))
        assertNotNull(f.db.trips().find("a"))
        assertTrue(f.db.outbox().forEntity("a").isEmpty())
        assertTrue(restored.isEmpty())
        assertTrue(trash.ids().isEmpty())
    }

    @Test
    fun `이미 보낸 삭제는 서버에서 되살린 뒤 동기화한다`() = runBlocking {
        f.trip("a")
        val trash = watched()
        f.engine.save(Edits.deleteTrip("a"))
        f.engine.run()
        waitUntil("휴지통") { trash.ids() == listOf("a") }
        assertEquals(RestoreResult.Restored, trash.restore("a"))
        assertEquals(listOf("a"), restored)
        assertEquals(1, f.syncs)
    }

    @Test
    fun `답을 받지 못한 삭제가 남아 있으면 되살리지 않는다`() = runBlocking {
        f.trip("a")
        val trash = watched()
        f.server.answer = { SendResult.Retry("timeout", offline = true) }
        f.engine.save(Edits.deleteTrip("a"))
        f.engine.run()
        waitUntil("휴지통") { trash.ids() == listOf("a") }
        assertEquals(RestoreResult.Offline, trash.restore("a"))
        assertTrue(restored.isEmpty())
        assertEquals(listOf("a"), trash.ids())
    }

    @Test
    fun `서버에서 이미 지워졌으면 목록에서 빼고, 연결 오류면 남겨 둔다`() = runBlocking {
        f.trip("a")
        val trash = watched()
        f.engine.save(Edits.deleteTrip("a"))
        f.engine.run()
        waitUntil("휴지통") { trash.ids() == listOf("a") }
        failure = IOException("offline")
        assertEquals(RestoreResult.Offline, trash.restore("a"))
        failure = HttpException(Response.error<Unit>(500, "".toResponseBody()))
        assertEquals(RestoreResult.Failed, trash.restore("a"))
        assertEquals(listOf("a"), trash.ids())
        failure = HttpException(Response.error<Unit>(404, "".toResponseBody()))
        assertEquals(RestoreResult.Gone, trash.restore("a"))
        assertTrue(trash.ids().isEmpty())
    }

    @Test
    fun `번호가 바뀐 새 여행과 로그아웃은 삭제로 보지 않는다`() = runBlocking {
        f.trip("temporary")
        f.trip("b")
        val trash = watched()
        f.db.sync().saveAlias(IdAlias("temporary", "server", "trip", 1))
        f.transactor.run {
            f.db.trips().delete("temporary")
            f.trip("server")
        }
        delay(300)
        assertTrue(trash.ids().isEmpty())

        trash.clear()
        f.db.trips().delete("b")
        f.db.trips().delete("server")
        delay(300)
        assertTrue(trash.ids().size <= 1) // 기준을 다시 잡은 뒤에 하나씩 지운 것만 남을 수 있다
    }

    @Test
    fun `앱을 다시 켜도 남고 30일이 지나면 사라진다`() = runBlocking {
        f.trip("a")
        val trash = watched()
        f.engine.save(Edits.deleteTrip("a"))
        waitUntil("휴지통") { trash.ids() == listOf("a") }
        assertEquals(listOf("a"), trash().ids())
        clock += TimeUnit.DAYS.toMillis(31)
        assertTrue(trash().ids().isEmpty())
    }
}
