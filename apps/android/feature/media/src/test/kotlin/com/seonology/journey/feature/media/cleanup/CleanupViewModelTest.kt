package com.seonology.journey.feature.media.cleanup

import com.seonology.journey.api.model.BatchConflict
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.CleanupPage
import com.seonology.journey.feature.media.photo
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.security.MessageDigest

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class CleanupViewModelTest {
    private val db = memoryDatabase()
    private val api = FakeMediaApi()
    private val control = FakeControl()
    private val content = "사진"
    private val sha = MessageDigest.getInstance("SHA-256").digest(content.toByteArray()).joinToString("") { "%02x".format(it) }
    private val burst = group(CleanupGroup.Kind.BURST, listOf(photo("cover"), photo("b"), photo("c"), photo("liked", favorite = true)), keep = listOf("cover"))
    private val blurry = group(CleanupGroup.Kind.BLURRY, listOf(photo("x"), photo("y")))
    private val models = mutableListOf<CleanupViewModel>()

    @Before
    fun main() = Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1))

    @After
    fun close() {
        runBlocking { models.forEach { it.viewModelScope.coroutineContext[Job]!!.cancelAndJoin() } }
        Dispatchers.resetMain()
        db.close()
    }

    private fun open(): CleanupViewModel {
        api.onCleanup = { cursor -> if (cursor == null) CleanupPage(listOf(burst), "2") else CleanupPage(listOf(blurry), null) }
        val originals = PhoneOriginals(db.uploads(), db.scanItems(), api) { content.byteInputStream() }
        return CleanupViewModel(null, api, MediaBatches(api, db.media()) {}, originals, engine(db), db.scanItems(), control).also { models += it }
    }

    private suspend fun CleanupViewModel.until(ready: (CleanupState) -> Boolean) = withTimeout(10_000) { state.first(ready) }
    private suspend fun CleanupViewModel.event() = withTimeout(10_000) { events.first() }

    private suspend fun sent(id: String, number: Int) = db.uploads().save(upload(id, uri = "content://media/external_primary/images/media/$number", sha = sha))

    @Test
    fun `묶음은 대표와 즐겨찾기를 남기고 흔들린 사진은 사람이 고른다`() = runBlocking<Unit> {
        val model = open()
        val state = model.until { !it.loading }
        assertEquals(listOf(burst, blurry), state.groups) // 마지막 쪽까지 읽는다
        assertEquals(setOf("b", "c"), state.picksOf(burst))
        assertEquals(emptySet<String>(), state.picksOf(blurry))

        model.toggle(burst, "cover")
        model.toggle(burst, "liked")
        model.toggle(burst, "c")
        model.toggle(blurry, "y")
        assertEquals(setOf("b"), model.state.value.picksOf(burst))
        assertEquals(setOf("y"), model.state.value.picksOf(blurry))
    }

    @Test
    fun `확인하기 전에는 보내지 않고 옮긴 사진은 목록에서 뺀다`() = runBlocking<Unit> {
        val model = open()
        model.until { !it.loading }
        model.ask(listOf(burst))
        val request = model.until { it.request?.phone != null }.request!!
        assertEquals(listOf("b", "c"), request.items.map { it.id })
        assertEquals(2L, request.bytes)
        assertEquals(0, request.phone)
        assertTrue(api.batches.isEmpty())

        model.trash()
        assertEquals(CleanupEvent.Trashed(BatchOutcome(setOf("b", "c"))), model.event())
        assertEquals(listOf(blurry), model.until { it.request == null }.groups)
    }

    @Test
    fun `휴지통으로 옮긴 사진의 백업된 원본만 확인 창에 넣는다`() = runBlocking<Unit> {
        sent("b", 1)
        sent("c", 2)
        api.onMedia = { detail(it, sha = sha) }
        api.onBatch = { BatchResult(listOf("b"), listOf(BatchConflict("c", 2)), emptyList()) }
        val model = open()
        model.until { !it.loading }
        model.ask(listOf(burst))
        assertEquals(2, model.until { it.request?.phone != null }.request?.phone)
        model.includePhone(true)
        assertEquals(2, model.until { it.request?.check != null }.request?.originals?.size)
        model.trash()
        assertEquals(BatchOutcome(setOf("b"), changed = 1), (model.event() as CleanupEvent.Trashed).outcome)
        assertEquals(CleanupEvent.ConfirmOriginals(listOf("content://media/external_primary/images/media/1")), model.event())
        model.answered(true)
        assertEquals(CleanupEvent.OriginalsDeleted(1), model.event())
    }

    @Test
    fun `백업되지 않은 원본은 확인 창에 넣지 않는다`() = runBlocking<Unit> {
        sent("b", 1)
        sent("c", 2)
        api.onMedia = { detail(it, sha = sha, backedUpAt = if (it == "b") null else "2027-01-11T00:00:00Z") }
        val model = open()
        model.until { !it.loading }
        model.ask(listOf(burst))
        model.includePhone(true)
        val check = model.until { it.request?.check != null }.request!!.check!!
        assertEquals(listOf("c"), check.ready.map { it.mediaId })
        assertEquals(1, check.blocked)

        model.deletePhoneOnly()
        assertEquals(CleanupEvent.ConfirmOriginals(listOf("content://media/external_primary/images/media/2")), model.event())
        assertTrue(api.batches.isEmpty()) // 서버의 사진은 그대로이다
        model.answered(false)
        assertNull(model.state.value.request)
    }

    @Test
    fun `불러오지 못하면 다시 시도할 수 있다`() = runBlocking<Unit> {
        val model = open()
        model.until { !it.loading }
        api.onCleanup = { throw java.io.IOException() }
        model.load()
        model.until { it.failed }
        api.onCleanup = { CleanupPage(listOf(blurry), null) }
        model.load()
        assertEquals(listOf(blurry), model.until { !it.loading && !it.failed }.groups)
    }
}
