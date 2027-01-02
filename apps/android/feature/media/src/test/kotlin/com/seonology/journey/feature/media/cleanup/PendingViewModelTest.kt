package com.seonology.journey.feature.media.cleanup

import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.feature.media.trip
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.IOException

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PendingViewModelTest {
    private val db = memoryDatabase()
    private val control = FakeControl()
    private lateinit var model: PendingViewModel

    @Before
    fun open() {
        Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1))
        runBlocking {
            db.trips().save(trip("t1"))
            db.trips().save(trip("t2"))
            fun row(uri: String, trip: String?, state: String = ScanItemRow.ASK) = ScanItemRow(uri, 1, "image/jpeg", 1, null, null, trip, state)
            db.scanItems().save(listOf(row("a", "t1"), row("b", "t2"), row("c", null), row("done", "t1", ScanItemRow.UPLOAD)))
        }
        model = PendingViewModel(db.scanItems(), db.trips(), control)
    }

    @After
    fun close() {
        runBlocking { model.viewModelScope.coroutineContext[Job]!!.cancelAndJoin() }
        Dispatchers.resetMain()
        db.close()
    }

    /** 화면이 보이는 동안처럼 상태를 계속 읽는다. */
    private fun test(block: suspend () -> Unit) = runBlocking {
        val shown = CoroutineScope(Dispatchers.Default).launch { model.state.collect() }
        try {
            until { !it.loading }
            block()
        } finally {
            shown.cancelAndJoin()
        }
    }

    private suspend fun until(ready: (PendingState) -> Boolean) = withTimeout(10_000) { model.state.first(ready) }
    private suspend fun event() = withTimeout(10_000) { model.events.first() }
    private suspend fun pick(vararg uris: String) {
        uris.forEach(model::toggle)
        until { it.picked == uris.toSet() }
    }

    @Test
    fun `제안하는 여행별로 나눠 올린다`() = test {
        pick("a", "b")
        assertTrue(model.state.value.suggested)
        model.upload(null)
        assertEquals(PendingEvent.Uploaded(2, 0), event())
        assertEquals(setOf("upload t1 [a]", "upload t2 [b]"), control.calls.toSet())
        until { it.picked.isEmpty() && !it.working }
    }

    @Test
    fun `제안할 여행이 없는 사진은 여행을 골라야 올린다`() = test {
        pick("a", "c")
        assertFalse(model.state.value.suggested)
        model.upload(null)
        assertTrue(control.calls.isEmpty())
        control.onUpload = { _, _ -> 1 }
        model.upload("t2")
        assertEquals(PendingEvent.Uploaded(1, 1), event())
        assertEquals(listOf("upload t2 [a, c]"), control.calls)
    }

    @Test
    fun `올리다가 멈추면 넣지 못한 수를 알린다`() = test {
        control.onUpload = { _, _ -> throw IOException() }
        pick("a", "b")
        model.upload("t1")
        assertEquals(PendingEvent.Uploaded(0, 2), event())
    }

    @Test
    fun `제외하면 목록에서 빠지고 되돌릴 수 있다`() = test {
        model.pickAll(true)
        until { it.picked.size == 3 }
        model.exclude()
        val excluded = event() as PendingEvent.Excluded
        until { it.groups.isEmpty() }
        assertEquals(ScanItemRow.SKIP, db.scanItems().find("a")?.state)
        model.undoExclude(excluded.uris)
        assertEquals(setOf("a", "b", "c"), until { it.all.size == 3 }.all.map { it.uri }.toSet())
        assertEquals(ScanItemRow.UPLOAD, db.scanItems().find("done")?.state)
    }
}
