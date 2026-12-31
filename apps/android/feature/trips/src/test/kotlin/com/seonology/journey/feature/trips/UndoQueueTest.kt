package com.seonology.journey.feature.trips

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class UndoQueueTest {
    @Test
    fun `숨긴 뒤에 시간이 지나야 지운다`() = runTest {
        val queue = UndoQueue(backgroundScope)
        val deleted = mutableListOf<String>()
        queue.defer(RemovedKind.CARD, "a", "일정") { deleted += "a" }
        assertEquals(setOf("a"), queue.hidden.value)
        advanceTimeBy(UNDO_MILLIS - 1)
        assertTrue(deleted.isEmpty())
        advanceTimeBy(2)
        assertEquals(listOf("a"), deleted)
        assertNull(queue.current.value)
        assertTrue(queue.hidden.value.isEmpty())
    }

    @Test
    fun `되돌리면 지우지 않고 다시 보인다`() = runTest {
        val queue = UndoQueue(backgroundScope)
        val deleted = mutableListOf<String>()
        queue.defer(RemovedKind.CHECKLIST, "a", "여권") { deleted += "a" }
        queue.undo(queue.current.value!!.key)
        advanceTimeBy(UNDO_MILLIS * 2)
        assertTrue(deleted.isEmpty())
        assertTrue(queue.hidden.value.isEmpty())
    }

    @Test
    fun `이어서 지우면 앞의 것은 바로 확정한다`() = runTest {
        val queue = UndoQueue(backgroundScope)
        val deleted = mutableListOf<String>()
        queue.defer(RemovedKind.CARD, "a", "첫째") { deleted += "a" }
        val first = queue.current.value!!.key
        queue.defer(RemovedKind.CARD, "b", "둘째") { deleted += "b" }
        runCurrent()
        assertEquals(listOf("a"), deleted)
        queue.undo(first) // 지난 알림의 되돌리기는 새 항목을 되돌리지 않는다
        assertEquals("b", queue.current.value?.id)
    }

    @Test
    fun `서버의 복원이 실패하면 알린다`() = runTest {
        val queue = UndoQueue(backgroundScope)
        val failed = mutableListOf<String>()
        backgroundScope.launch { queue.failures.collect { failed += it.id } }
        runCurrent()
        queue.done(RemovedKind.TRIP, "t1", "여행") { false }
        queue.undo(queue.current.value!!.key)
        runCurrent()
        assertEquals(listOf("t1"), failed)
    }
}
