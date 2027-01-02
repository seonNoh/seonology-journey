package com.seonology.journey.feature.media

import com.seonology.journey.api.model.BatchConflict
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.api.model.VersionedId
import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.core.sync.LocalChange
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.IOException

@OptIn(ExperimentalCoroutinesApi::class)
class MediaEditsTest {
    private val saved = mutableListOf<LocalChange>()
    private var synced = 0

    private val sent = mutableListOf<MediaBatchRequest>()

    /** 차례로 돌려줄 응답. 비면 모두 처리한 것으로 답한다. */
    private val answers = ArrayDeque<(MediaBatchRequest) -> BatchResult>()

    private fun TestScope.edits() = MediaEdits({ saved += it }, { synced++ }, backgroundScope) { request ->
        sent += request
        answers.removeFirstOrNull()?.invoke(request) ?: BatchResult(request.items.map { it.id }, emptyList(), emptyList())
    }

    @Test
    fun `삭제는 5초 뒤에 전송하고 화면에서는 바로 숨긴다`() = runTest {
        val edits = edits()
        edits.delete("a", isVideo = false)
        assertEquals(setOf("a"), edits.hidden.value)
        assertEquals("a", edits.undoable.value?.id)
        advanceTimeBy(UNDO_MILLIS)
        assertTrue(saved.isEmpty())
        runCurrent()
        assertEquals(listOf("media/a"), saved.map { (it as LocalChange.Delete).path })
        assertEquals(setOf("a"), edits.hidden.value)
        assertNull(edits.undoable.value)
        assertEquals(1, synced)
        edits.undo("a") // 늦은 되돌리기는 무시한다
        assertEquals(setOf("a"), edits.hidden.value)
    }

    @Test
    fun `되돌리면 전송하지 않고 다시 보인다`() = runTest {
        val edits = edits()
        edits.delete("a", isVideo = false)
        edits.delete("b", isVideo = true)
        assertEquals("b", edits.undoable.value?.id)
        edits.undo("b")
        advanceTimeBy(UNDO_MILLIS + 1)
        assertEquals(listOf("a"), saved.map { it.id })
        assertEquals(setOf("a"), edits.hidden.value)
    }

    @Test
    fun `즐겨찾기는 바뀐 칸만 보낸다`() = runTest {
        edits().favorite("a", true)
        runCurrent()
        assertEquals("""{"is_favorite":true}""", (saved.single() as LocalChange.Update).fields.toString())
        assertEquals(1, synced)
    }

    @Test
    fun `여러 장은 500장씩 나눠 바로 휴지통에 넣는다`() = runTest {
        val edits = edits()
        val outcome = edits.trash(List(1_001) { photo("p$it") } + photo("p0"))!!
        assertEquals(listOf(500, 500, 1), sent.map { it.items.size })
        assertTrue(sent.all { it.action == MediaBatchRequest.Action.TRASH })
        assertEquals(1_001, outcome.done.size)
        assertEquals(1_001, edits.hidden.value.size)
        assertEquals(1, synced)
        assertTrue(saved.isEmpty()) // 전송 대기열을 거치지 않는다
    }

    @Test
    fun `다른 기기가 고친 사진은 다시 보이고 나머지는 되돌릴 수 있다`() = runTest {
        val edits = edits()
        answers += { BatchResult(listOf("a"), listOf(BatchConflict("b", 9)), listOf("c")) }
        val outcome = edits.trash(listOf(photo("a"), photo("b"), photo("c")))!!
        assertEquals(1, outcome.kept)
        assertEquals(setOf("a", "c"), edits.hidden.value)
        assertTrue(edits.restore(outcome.done))
        assertEquals(MediaBatchRequest.Action.RESTORE, sent.last().action)
        assertEquals(listOf(VersionedId("a", 2), VersionedId("c", 2)), sent.last().items) // 휴지통에 넣으면서 오른 버전
        assertEquals(emptySet<String>(), edits.hidden.value)
    }

    @Test
    fun `복원은 그사이에 오른 버전으로 한 번 더 보낸다`() = runTest {
        val edits = edits()
        val outcome = edits.trash(listOf(photo("a")))!!
        answers += { BatchResult(emptyList(), listOf(BatchConflict("a", 7)), emptyList()) }
        assertTrue(edits.restore(outcome.done))
        assertEquals(listOf(VersionedId("a", 7)), sent.last().items)
        answers += { BatchResult(emptyList(), listOf(BatchConflict("a", 7, BatchConflict.ConflictReason.DUPLICATE)), emptyList()) }
        assertFalse(edits.restore(outcome.done))
    }

    @Test
    fun `연결되지 않으면 숨긴 사진을 다시 보여 준다`() = runTest {
        val edits = edits()
        answers += { throw IOException("offline") }
        assertNull(edits.trash(listOf(photo("a"))))
        assertEquals(emptySet<String>(), edits.hidden.value)
        // 둘째 묶음에서 끊기면 보낸 만큼만 지운 것으로 본다
        answers += { BatchResult(it.items.map { item -> item.id }, emptyList(), emptyList()) }
        answers += { throw IOException("offline") }
        assertEquals(500, edits.trash(List(600) { photo("p$it") })!!.done.size)
        assertEquals(500, edits.hidden.value.size)
    }
}
