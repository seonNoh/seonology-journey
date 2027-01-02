package com.seonology.journey.feature.media.cleanup

import com.seonology.journey.api.model.BatchConflict
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.IOException

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class MediaBatchesTest {
    private val db = memoryDatabase()
    private val api = FakeMediaApi()
    private var synced = 0
    private val batches = MediaBatches(api, db.media()) { synced++ }

    @After
    fun close() = db.close()

    @Test
    fun `500장씩 나눠 보내고 요청마다 다른 키를 쓴다`() = runBlocking {
        val outcome = batches.trash(List(1_001) { photo("p$it").copy(version = it + 1) })
        assertEquals(listOf(500, 500, 1), api.batches.map { it.items.size })
        assertTrue(api.batches.all { it.action == MediaBatchRequest.Action.TRASH })
        assertEquals(3, api.keys.toSet().size)
        assertEquals(1_001, api.batches.flatMap { it.items }.map { it.id }.toSet().size)
        assertEquals(501, api.batches[1].items.first().version)
        assertEquals(1_001, outcome.done.size)
        assertEquals(1, synced)
    }

    @Test
    fun `즐겨찾기한 사진과 고른 대표는 보내지 않는다`() = runBlocking {
        db.media().save(photo("local", favorite = true).row()) // 목록을 받은 뒤에 즐겨찾기했다
        val outcome = batches.trash(listOf(photo("a"), photo("favorite", favorite = true), photo("locked").copy(primaryLocked = true), photo("local")))
        assertEquals(listOf("a"), api.batches.single().items.map { it.id })
        assertEquals(BatchOutcome(setOf("a"), kept = 3), outcome)
        api.batches.clear()
        assertEquals(BatchOutcome(kept = 1), batches.trash(listOf(photo("favorite", favorite = true))))
        assertTrue(api.batches.isEmpty())
    }

    @Test
    fun `도중에 끊기면 보낸 것과 보내지 못한 것을 나눠 센다`() = runBlocking {
        api.onBatch = { body ->
            if (api.batches.size == 2) throw IOException()
            val ids = body.items.map { it.id }
            BatchResult(ids.drop(2), listOf(BatchConflict(ids[0], 9)), listOf(ids[1]))
        }
        val outcome = batches.trash(List(700) { photo("p$it") })
        assertEquals(499, outcome.done.size) // 이미 휴지통에 있는 사진도 옮긴 것이다
        assertEquals(1, outcome.changed)
        assertEquals(200, outcome.unsent)
    }
}
