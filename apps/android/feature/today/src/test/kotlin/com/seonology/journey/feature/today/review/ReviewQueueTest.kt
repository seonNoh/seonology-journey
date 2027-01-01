package com.seonology.journey.feature.today.review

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
import java.io.IOException

@OptIn(ExperimentalCoroutinesApi::class)
class ReviewQueueTest {
    private val a = ReviewEntry(ReviewType.RECEIPT, "a", 1, 0)
    private val b = ReviewEntry(ReviewType.RECEIPT, "b", 1, 1)
    private val done = mutableListOf<String>()

    @Test
    fun `5초가 지나야 저장하고 목록에 반영될 때까지 숨긴다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        queue.act(ReviewAction.CONFIRM, a) { done += "a" }
        advanceTimeBy(UNDO_MILLIS - 1)
        assertTrue(done.isEmpty())
        advanceTimeBy(2)
        assertEquals(listOf("a"), done)
        assertNull(queue.current.value)
        assertEquals(setOf(a.key), queue.hidden.value)
        advanceTimeBy(UNDO_MILLIS)
        assertTrue(queue.hidden.value.isEmpty())
    }

    @Test
    fun `5초 안에 되돌리면 저장하지 않고 카드가 다시 나온다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        queue.act(ReviewAction.REJECT, a) { done += "a" }
        advanceTimeBy(UNDO_MILLIS - 1)
        assertEquals(a.key, queue.undo(queue.current.value!!.number))
        advanceTimeBy(UNDO_MILLIS * 2)
        assertTrue(done.isEmpty())
        assertTrue(queue.hidden.value.isEmpty())
    }

    @Test
    fun `다음 카드를 처리하면 앞의 것은 바로 저장한다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        queue.act(ReviewAction.CONFIRM, a) { done += "a" }
        val first = queue.current.value!!.number
        queue.act(ReviewAction.CONFIRM, b) { done += "b" }
        runCurrent()
        assertEquals(listOf("a"), done)
        assertNull(queue.undo(first)) // 지난 알림의 되돌리기는 새 카드를 되돌리지 않는다
        assertEquals(b, queue.current.value?.entry)
    }

    @Test
    fun `같은 카드를 두 번 밀어도 한 번만 저장한다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        repeat(2) { queue.act(ReviewAction.CONFIRM, a) { done += "a" } }
        advanceTimeBy(UNDO_MILLIS * 2)
        assertEquals(listOf("a"), done)
    }

    @Test
    fun `미룬 것은 되돌리거나 다시 꺼낼 수 있다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        queue.postpone(a)
        assertEquals(setOf(a.key), queue.later.value)
        assertEquals(a.key, queue.undo(queue.current.value!!.number))
        assertTrue(queue.later.value.isEmpty())

        queue.postpone(a)
        queue.postpone(b)
        advanceTimeBy(UNDO_MILLIS * 2)
        assertEquals(setOf(a.key, b.key), queue.later.value) // 시간이 지나도 미룬 채로 남는다
        queue.showLater()
        assertTrue(queue.later.value.isEmpty())
    }

    @Test
    fun `저장하지 못하면 이유를 알리고 카드를 돌려놓는다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        val failed = mutableListOf<ReviewProblem>()
        backgroundScope.launch { queue.failures.collect { failed += ReviewProblem.of(it.error) } }
        runCurrent()
        queue.act(ReviewAction.CONFIRM, a) { throw IOException("offline") }
        advanceTimeBy(UNDO_MILLIS + 1)
        runCurrent()
        assertEquals(listOf(ReviewProblem.OFFLINE), failed)
        assertTrue(queue.hidden.value.isEmpty())
    }
}
