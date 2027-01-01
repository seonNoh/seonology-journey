package com.seonology.journey.feature.places.nearby

import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.feature.places.FakePlacesRepository
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.PlacePin
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class NearbyPlacesModelTest {
    private val fixtures = PlaceFixtures()
    private val repository = FakePlacesRepository(fixtures).apply { failure = null }

    @Before
    fun main() = Dispatchers.setMain(UnconfinedTestDispatcher())

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.open(device: FakeDevice): NearbyPlacesViewModel {
        val model = NearbyPlacesViewModel(repository, device, Dismissals(repository, CoroutineScope(Dispatchers.Main)))
        model.state.launchIn(CoroutineScope(backgroundScope.coroutineContext + Dispatchers.Main))
        model.locate()
        return model
    }

    @Test
    fun `좌표를 소수점 셋째 자리로 줄이고 고른 조건을 함께 보낸다`() = runTest {
        val model = open(FakeDevice())
        model.change(NearbyFilter(Travel.CAR_60, NearbyRequest.Mood.MEAL, PlaceCategory.BAKERY))
        val sent = repository.requests.filterIsInstance<NearbyRequest>()
        assertEquals(
            listOf(
                NearbyRequest(Coordinates(30.0, 150.0), NearbyRequest.Mode.WALK, 15),
                NearbyRequest(Coordinates(30.0, 150.0), NearbyRequest.Mode.CAR, 60, listOf(PlaceCategory.BAKERY), NearbyRequest.Mood.MEAL),
            ),
            sent,
        )
        assertEquals(1, model.state.value.result?.google?.size)
    }

    @Test
    fun `같은 건물 안에서 움직이면 다시 요청하지 않는다`() = runTest {
        val device = FakeDevice()
        val model = open(device)
        device.at = 30.000_31 to 150.000_12
        model.locate()
        assertEquals(1, repository.requests.size)
        device.at = 30.002 to 150.0
        model.locate()
        assertEquals(2, repository.requests.size)
    }

    @Test
    fun `인터넷이 없으면 요청하지 않고 저장된 장소를 가까운 순서로 보여 준다`() = runTest {
        val model = open(FakeDevice(online = false))
        model.change(NearbyFilter(Travel.CAR_30))
        val state = model.state.value
        assertTrue(repository.requests.isEmpty())
        assertEquals(listOf("p1", "p2", "p3"), state.saved?.map { it.place.place.id })
        assertTrue(state.entries().none { it is NearbyEntry.Recommended || it is NearbyEntry.Google })
        model.change(NearbyFilter(Travel.CAR_30, NearbyRequest.Mood.REST))
        assertEquals(listOf("p1", "p3"), model.state.value.saved?.map { it.place.place.id })
        model.change(NearbyFilter(Travel.CAR_30, NearbyRequest.Mood.RAIN))
        assertEquals(emptyList<String>(), model.state.value.saved?.map { it.place.place.id }) // 실내로 표시된 곳이 없다
    }

    @Test
    fun `추천을 받지 못하면 저장된 장소를 보여 주고 다시 시도할 수 있다`() = runTest {
        repository.failure = java.io.IOException("서버 오류")
        val model = open(FakeDevice())
        assertTrue(model.state.value.failed)
        repository.failure = null
        model.retry()
        assertEquals(1, model.state.value.result?.revisit?.size)
        assertNull(model.state.value.saved)
    }

    @Test
    fun `위치 권한이 없으면 아무것도 요청하지 않는다`() = runTest {
        val state = open(FakeDevice(allowed = false)).state.value
        assertEquals(false to null, state.allowed to state.me)
        assertTrue(repository.requests.isEmpty())
    }

    @Test
    fun `Google 결과는 출처 뒤의 맨 아래에 받은 순서대로 두고 없으면 구역을 숨긴다`() {
        val first = fixtures.nearby().google.single()
        val result = fixtures.nearby().copy(google = listOf(first.copy(placeId = "g9", rating = 1.0), first, first.copy(placeId = "g5", rating = 5.0)))
        val keys = NearbyPlacesState(result = result).entries().map { it.key }
        assertEquals(listOf("sources", "google-header", "google-g9", "google-g1", "google-g5"), keys.takeLast(5))
        assertTrue(NearbyPlacesState(result = fixtures.nearby(google = false)).entries().none { it.key.startsWith("google") })
    }

    @Test
    fun `추천에서 뺀 곳은 목록과 지도에서 모두 사라진다`() {
        val entries = NearbyPlacesState(result = fixtures.nearby(), hidden = setOf("p1")).entries()
        assertEquals(listOf("place-p3" to PlacePin.Kind.WISHED, "place-p2" to PlacePin.Kind.NEW, "google-g1" to PlacePin.Kind.GOOGLE), entries.pins(false).map { it.id to it.kind })
        assertTrue(entries.none { it == NearbyEntry.Header(NearbyEntry.Group.REVISIT) })
    }

    @Test
    fun `기분을 바꾸면 맞지 않는 분류를 지우고 다시 누르면 해제한다`() {
        val cafe = NearbyFilter(mood = NearbyRequest.Mood.REST, category = PlaceCategory.CAFE)
        assertNull(cafe.withMood(NearbyRequest.Mood.MEAL).category)
        assertEquals(NearbyFilter(category = PlaceCategory.CAFE), cafe.withMood(NearbyRequest.Mood.REST))
        assertNull(cafe.withCategory(PlaceCategory.CAFE).category)
    }

    @Test
    fun `저장된 장소의 반경은 서버의 이동 시간 어림식과 같다`() {
        fun minutes(meters: Int) = (minOf(meters, 5_000) * 1.35 / (25_000 / 60.0)) + (maxOf(0, meters - 5_000) * 1.35 / (50_000 / 60.0))
        assertEquals(15.0, Travel.WALK_15.radiusM * 1.35 / 80, 0.05)
        assertEquals(30.0, minutes(Travel.CAR_30.radiusM), 0.05)
        assertTrue(minutes(Travel.CAR_60.radiusM) < 60)
    }

    @Test
    fun `처음 보는 장소만 저장한 뒤에 연다`() = runTest {
        val model = open(FakeDevice())
        var opened = 0
        model.open(fixtures.savedPlace(fixtures.cafe)) { opened++ }
        model.open(fixtures.savedPlace(PlaceFixtures.summary("p9", "새 가게", "cafe"))) { opened++ }
        assertEquals(listOf("p9") to 2, repository.remembered.map { it.id } to opened)
    }
}
