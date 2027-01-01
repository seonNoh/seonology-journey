package com.seonology.journey.feature.places.revisit

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.places.EmptyMap
import com.seonology.journey.feature.places.FakePlacesRepository
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.map.PlacesMap
import com.seonology.journey.feature.places.nearby.Dismissals
import com.seonology.journey.feature.places.nearby.FakeDevice
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

private const val FETCHED = 1_608_197_400_000 // 2020-12-17T09:30:00Z

private fun state(fixtures: PlaceFixtures) = RevisitState(Snapshot(fixtures.revisit(), FETCHED))
private fun last(fixtures: PlaceFixtures) = FakePlacesRepository(fixtures).let { LastVisit.of(listOf(fixtures.visit), it.dishRows.value, it.spentRows.value, "a") }

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class RevisitScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    @Test
    fun screen() {
        val fixtures = PlaceFixtures(device.japanese)
        compose.setContent { JourneyTestContent(device.fontScale) { RevisitScreen(state(fixtures), PlacesMap(mapsEnabled = false), { flowOf(last(fixtures)) }) } }
        compose.onRoot().captureScreen("places-revisit-$device")
        compose.assertNoClippedText()
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases(): List<DeviceCase> = Devices.ALL
    }
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class RevisitScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val fixtures = PlaceFixtures()

    @Test
    fun `지난번 메뉴와 금액, 두 사람의 평가를 보여 주고 추천에서 뺀다`() {
        val dismissed = mutableListOf<String>()
        compose.setContent { JourneyTestContent { RevisitScreen(state(fixtures), EmptyMap, { flowOf(last(fixtures)) }, onDismiss = { id, _ -> dismissed += id }) } }
        for (text in listOf("라테", "600엔", "치즈 케이크", "720엔", "1,320엔", "나: 평가 없음", "상대: 별점 4 · 또 가고 싶음")) compose.onNodeWithText(text).assertIsDisplayed()
        compose.onNodeWithContentDescription("파도 카페 추천에서 빼기").performClick()
        assertEquals(listOf("p1"), dismissed)
    }

    @Test
    fun `금액을 숨기면 메뉴의 값과 쓴 돈을 모두 가린다`() {
        compose.setContent {
            JourneyTestContent { CompositionLocalProvider(LocalAmountsHidden provides true) { RevisitScreen(state(fixtures), EmptyMap, { flowOf(last(fixtures)) }) } }
        }
        compose.onNodeWithText("라테").assertIsDisplayed()
        for (amount in listOf("600엔", "720엔", "1,320엔")) compose.onAllNodesWithText(amount).assertCountEquals(0)
    }

    @Test
    fun `오프라인에서는 받은 시각을 보여 준다`() {
        compose.setContent { JourneyTestContent { RevisitScreen(state(fixtures).copy(online = false), EmptyMap, { flowOf(null) }) } }
        compose.onNodeWithTag("basis").assertIsDisplayed()
        compose.onNodeWithText("파도 카페").assertIsDisplayed()
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
class RevisitModelTest {
    private val fixtures = PlaceFixtures()
    private val repository = FakePlacesRepository(fixtures)

    @Before
    fun main() = Dispatchers.setMain(UnconfinedTestDispatcher())

    @After
    fun reset() = Dispatchers.resetMain()

    private fun model(online: Boolean) = RevisitViewModel(repository, FakeDevice(online), Dismissals(repository, CoroutineScope(Dispatchers.Main)))

    @Test
    fun `가장 최근 방문의 메뉴와 쓴 돈만 고르고 내 평가와 상대의 평가를 나눈다`() = runTest {
        val older = PlaceFixtures.visit("v0", "p1", "파도 카페", "2020-10-01")
        repository.visitRows.value += older
        repository.dishRows.value += PlaceFixtures.dish("d0", "v0", "홍차", 500)
        val last = model(online = false).last("p1").first()!!
        assertEquals(listOf("2020-12-01", 1_320L, null, "b"), listOf(last.visitedOn, last.spentMinorJpy, last.mine, last.partner?.userSub))
        assertEquals(listOf("라테", "치즈 케이크"), last.dishes.map { it.name })
        assertNull(model(online = false).last("p3").first())
        assertNull(LastVisit.of(listOf(fixtures.visit), emptyList(), emptyList(), me = null)?.partner)
    }

    @Test
    fun `오프라인이면 요청하지 않고 저장된 추천에서 뺀 곳을 지운다`() = runTest {
        repository.revisitSnapshot.value = Snapshot(fixtures.revisit(), FETCHED)
        val model = model(online = false)
        model.state.launchIn(CoroutineScope(backgroundScope.coroutineContext + Dispatchers.Main))
        assertTrue(repository.requests.isEmpty())
        assertEquals(1 to FETCHED, model.state.value.items.size to model.state.value.basis?.toEpochMilli())
        model.dismiss("p1", "파도 카페")
        assertTrue(model.state.value.items.isEmpty())
    }

    @Test
    fun `새로 받지 못하면 알리고 다시 시도한다`() = runTest {
        val model = model(online = true)
        model.state.launchIn(CoroutineScope(backgroundScope.coroutineContext + Dispatchers.Main))
        assertTrue(model.state.value.failed)
        repository.failure = null
        model.retry()
        assertEquals(listOf<Any>("revisit", "revisit") to false, repository.requests to model.state.value.failed)
    }
}
