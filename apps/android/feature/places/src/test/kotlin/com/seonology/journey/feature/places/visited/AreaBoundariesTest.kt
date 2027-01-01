package com.seonology.journey.feature.places.visited

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.feature.places.FakePlacesRepository
import com.seonology.journey.feature.places.PlaceFixtures
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class AreaBoundariesTest {
    private val server = MockWebServer()
    private val boundaries = AreaBoundaries(RuntimeEnvironment.getApplication(), OkHttpClient())
    private val base get() = server.url("/areas/").toString()

    @Before
    fun start() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        server.start()
    }

    @After
    fun stop() {
        runBlocking { boundaries.clear() }
        server.close()
        Dispatchers.resetMain()
    }

    @Test
    fun `고른 도도부현의 파일만 받아 저장하고 로그아웃하면 지운다`() = runBlocking {
        server.enqueue(MockResponse(body = topology()))
        assertTrue(boundaries.fetch(base, "jp-01.topojson").isSuccess)
        assertEquals("/areas/jp-01.topojson", server.takeRequest().url.encodedPath)
        assertEquals(2, boundaries.saved("jp-01.topojson")?.shapes?.size)
        assertFalse(boundaries.stale("jp-01.topojson"))
        assertNull(boundaries.saved("jp-13.topojson"))
        boundaries.clear()
        assertNull(boundaries.saved("jp-01.topojson"))
    }

    @Test
    fun `웹 서버가 HTML이나 오류를 보내면 저장하지 않는다`() = runBlocking {
        server.enqueue(MockResponse(body = "<!doctype html><html></html>"))
        assertTrue(boundaries.fetch(base, "jp-01.topojson").isFailure)
        server.enqueue(MockResponse(code = 404))
        assertTrue(boundaries.fetch(base, "jp-01.topojson").isFailure)
        assertNull(boundaries.saved("jp-01.topojson"))
    }

    @Test
    fun `인터넷이 없으면 받아 둔 경계와 마지막 집계를 보여 준다`() = runBlocking {
        server.enqueue(MockResponse(body = topology()))
        assertEquals(2, boundaries.fetch(base, "jp-01.topojson").getOrThrow().shapes.size)
        val repository = FakePlacesRepository() // 온라인 요청은 모두 실패한다
        repository.areasSnapshot.value = Snapshot(PlaceFixtures().areas(), 1_607_000_000_000)
        val model = VisitedAreasViewModel(repository, boundaries)
        val state = withTimeout(10_000) { model.state.filterNotNull().first { it.map != null && it.offline } }
        assertEquals("01" to 1_892, state.prefecture to state.total)
        assertEquals(listOf("01000" to 5_320L), state.shown.map { it.code to it.spentMinorJpy })
        assertEquals(1, server.requestCount) // 새로 받지 않았다

        model.choose(CountryCode.KR)
        val korea = withTimeout(10_000) { model.state.filterNotNull().first { it.country == CountryCode.KR && !it.loadingMap } }
        assertNull(korea.prefecture)
        assertNull(korea.map)
        assertTrue("areas:KR" in repository.requests)
    }
}
