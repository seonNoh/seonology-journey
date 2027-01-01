package com.seonology.journey.feature.places.history

import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.media.history.PhotoAccess
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.IOException
import java.time.Duration

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class HistoryViewModelTest {
    private val f = HistoryFixtures()
    private lateinit var model: HistoryViewModel

    @Before
    fun start() {
        Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1))
        model = HistoryViewModel(f.importer)
        model.state.launchIn(model.viewModelScope)
    }

    @After
    fun close() {
        runBlocking { model.viewModelScope.coroutineContext[Job]!!.cancelAndJoin() }
        Dispatchers.resetMain()
        f.close()
    }

    private suspend fun main(block: () -> Unit) = withContext(Dispatchers.Main) { block() }
    private suspend fun until(ready: (HistoryUiState) -> Boolean) = withTimeout(10_000) { model.state.first(ready) }
    private suspend fun preview(ready: (HistoryStep.Preview) -> Boolean = { true }) =
        until { state -> (state.step as? HistoryStep.Preview)?.let(ready) == true }.step as HistoryStep.Preview

    @Test
    fun `연도별로 모으고 아무것도 고르지 않은 채로 시작한다`() = runBlocking {
        f.photos.photos = listOf(photo(NOON), photo(NOON.plus(Duration.ofDays(1))), photo(NOON.plus(Duration.ofDays(400))))
        main { model.read() }
        val preview = preview()
        assertEquals(listOf(2021 to 1, 2020 to 2), preview.years.map { (year, visits) -> year to visits.size })
        assertEquals(emptySet<Int>(), preview.selected)
        assertEquals(5 to 2, preview.found.photos to preview.found.withoutLocation)
    }

    @Test
    fun `연도 전체와 하나씩 고르고 저장하면 고른 방문만 목록에서 빠진다`() = runBlocking {
        f.photos.photos = days(3)
        main { model.read() }
        preview()
        main { model.toggleYear(2020) }
        assertEquals(3, preview { it.selected.isNotEmpty() }.selected.size)
        main { model.toggle(0) }
        preview { it.selected == setOf(1, 2) }
        main { model.toggleYear(2020) } // 일부만 골랐으면 모두 고른다
        preview { it.selected.size == 3 }
        main { model.toggleYear(2020) }
        preview { it.selected.isEmpty() }
        main { model.toggle(1) }
        preview { it.selected == setOf(1) }
        main {
            model.confirm()
            model.confirm() // 두 번 눌러도 한 번만 저장한다
        }
        assertEquals(listOf(0, 2), preview { it.found.visits.size == 2 }.found.visits.map { it.id })
        assertEquals(1, until { it.waiting > 0 }.waiting)
        assertEquals(1, f.starter.started)
    }

    @Test
    fun `읽는 중에 취소하면 첫 화면으로 돌아간다`() = runBlocking {
        f.photos.photos = days(3)
        f.photos.gate = CompletableDeferred()
        main { model.read() }
        until { it.step == HistoryStep.Reading(0, 3) }
        main { model.cancel() }
        until { it.step == HistoryStep.Intro }
        f.photos.gate = null
        main { model.read() }
        assertEquals(3, preview().found.visits.size)
    }

    @Test
    fun `읽지 못하면 알리고 권한이 없으면 읽지 않는다`() = runBlocking {
        f.photos.failure = IOException()
        main { model.read() }
        assertEquals(HistoryMessage.READ_FAILED, withTimeout(10_000) { model.messages.first() })
        until { it.step == HistoryStep.Intro }
        f.photos.allowed = PhotoAccess.NO_LOCATION
        main { model.read() }
        assertEquals(HistoryStep.Intro, until { it.access == PhotoAccess.NO_LOCATION }.step)
    }

    @Test
    fun `내 식별자가 없으면 고른 것을 그대로 두고 알린다`() = runBlocking {
        f.photos.photos = days(1)
        f.places.me.value = null
        main { model.read() }
        preview()
        main { model.toggle(0) }
        preview { it.selected == setOf(0) }
        main { model.confirm() }
        assertEquals(HistoryMessage.NOT_SYNCED, withTimeout(10_000) { model.messages.first() })
        assertEquals(setOf(0), preview().selected)
    }
}
