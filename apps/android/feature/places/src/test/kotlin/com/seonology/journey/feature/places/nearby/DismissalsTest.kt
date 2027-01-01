package com.seonology.journey.feature.places.nearby

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.feature.places.FakePlacesRepository
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class DismissalsTest {
    private val repository = FakePlacesRepository().apply { failure = null }

    @Test
    fun `바로 숨기고 되돌리기 시간이 지난 뒤에 한 번만 보낸다`() = runTest {
        val dismissals = Dismissals(repository, backgroundScope)
        dismissals.dismiss("p1", "가게")
        dismissals.dismiss("p1", "가게")
        advanceTimeBy(UNDO_MILLIS - 1)
        assertEquals(setOf("p1") to emptyList<Any>(), dismissals.hidden.value to repository.requests)
        advanceTimeBy(2)
        runCurrent()
        assertEquals(listOf<Any>("dismiss:p1"), repository.requests)
        assertEquals(setOf("p1"), dismissals.hidden.value)
        assertNull(dismissals.current.value)
    }

    @Test
    fun `되돌리면 다시 보이고 보내지 않는다`() = runTest {
        val dismissals = Dismissals(repository, backgroundScope)
        dismissals.dismiss("p1", "가게")
        dismissals.undo(dismissals.current.value!!.key)
        advanceTimeBy(UNDO_MILLIS * 2)
        assertTrue(dismissals.hidden.value.isEmpty() && repository.requests.isEmpty())
    }

    @Test
    fun `새로 빼면 앞의 것은 바로 보낸다`() = runTest {
        val dismissals = Dismissals(repository, backgroundScope)
        dismissals.dismiss("p1", "가게")
        runCurrent()
        dismissals.dismiss("p2", "공원")
        runCurrent()
        assertEquals(listOf<Any>("dismiss:p1"), repository.requests)
        assertEquals("p2", dismissals.current.value?.placeId)
    }

    @Test
    fun `보내지 못하면 다시 보여 주고 알린다`() = runTest {
        repository.failure = java.io.IOException("오프라인")
        val dismissals = Dismissals(repository, backgroundScope)
        val failed = mutableListOf<String>()
        dismissals.failures.onEach { failed += it.placeId }.launchIn(backgroundScope)
        runCurrent()
        dismissals.dismiss("p1", "가게")
        advanceTimeBy(UNDO_MILLIS + 1)
        runCurrent()
        assertEquals(listOf("p1") to emptySet<String>(), failed to dismissals.hidden.value)
    }
}
