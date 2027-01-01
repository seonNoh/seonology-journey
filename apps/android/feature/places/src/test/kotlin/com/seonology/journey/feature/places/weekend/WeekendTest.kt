package com.seonology.journey.feature.places.weekend

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import com.seonology.journey.api.model.AreaWeather
import com.seonology.journey.api.model.ExcludedArea
import com.seonology.journey.api.model.WeekendPlan
import com.seonology.journey.api.poly.RecommendReason
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.sync.LocalChange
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
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
import java.time.Instant
import java.time.LocalDate
import java.util.TimeZone

private val FETCHED = Instant.parse("2020-12-17T09:30:00Z").toEpochMilli()

/** 강설 주의가 붙은 지역 하나와 눈 때문에 뺀 지역 하나 */
private fun plan(fixtures: PlaceFixtures): WeekendPlan = fixtures.weekend().let { plan ->
    plan.copy(
        areas = plan.areas.map { it.copy(reasons = it.reasons + RecommendReason("snow_warning", mapOf("cm" to "18"))) },
        excluded = listOf(ExcludedArea("01001", "雪の町", ExcludedArea.Reason.SNOW_EXCLUDED, "눈 마을", 34.0)),
    )
}

private fun state(fixtures: PlaceFixtures) = WeekendState(snapshot = Snapshot(plan(fixtures), FETCHED))

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class WeekendScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    @Before
    fun fixZone() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    @Test
    fun screen() {
        compose.setContent { JourneyTestContent(device.fontScale) { WeekendScreen(state(PlaceFixtures(device.japanese)), PlacesMap(mapsEnabled = false)) } }
        compose.onRoot().captureScreen("places-weekend-$device")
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
class WeekendScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val fixtures = PlaceFixtures()

    @Test
    fun `지역의 강설 주의와 코스를 보여 주고 여행으로 만든다`() {
        val made = mutableListOf<String>()
        compose.setContent { JourneyTestContent { WeekendScreen(state(fixtures), EmptyMap, actions = WeekendActions(onMakeTrip = { _, title -> made += title })) } }
        val list = compose.onNodeWithTag("weekend-list")
        list.performScrollToNode(hasText("주말 예상 강설 18cm. 도로 상황 확인 필요"))
        list.performScrollToNode(hasText("1. 고래 온천"))
        list.performScrollToNode(hasText("2. 돌고래 라멘"))
        list.performScrollToNode(hasTestTag("make-trip-01000"))
        compose.onNodeWithTag("make-trip-01000").performClick()
        assertEquals(listOf("파도 마을 나들이"), made)
    }

    @Test
    fun `눈 때문에 뺀 지역은 이유와 함께 따로 보여 준다`() {
        compose.setContent { JourneyTestContent { WeekendScreen(state(fixtures), EmptyMap) } }
        compose.onNodeWithTag("weekend-list").performScrollToNode(hasTestTag("excluded"))
        compose.onNodeWithText("눈 마을").assertIsDisplayed()
        compose.onNodeWithText("주말 예상 강설 34cm").assertIsDisplayed()
    }

    @Test
    fun `오프라인에서는 저장된 추천과 받은 시각을 보여 주고 빼기 버튼을 숨긴다`() {
        val zone = TimeZone.getDefault()
        TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))
        try {
            compose.setContent { JourneyTestContent { WeekendScreen(state(fixtures).copy(online = false), EmptyMap) } }
            compose.onNodeWithText("12월 17일 18:30 기준").assertIsDisplayed()
            compose.onAllNodesWithContentDescription("고래 온천 추천에서 빼기").assertCountEquals(0)
        } finally {
            TimeZone.setDefault(zone)
        }
    }

    @Test
    fun `금액을 숨기면 예상 비용도 가린다`() {
        compose.setContent { JourneyTestContent { CompositionLocalProvider(LocalAmountsHidden provides true) { WeekendScreen(state(fixtures), EmptyMap) } } }
        compose.onNodeWithTag("weekend-list").performScrollToNode(hasText("예상 비용"))
        compose.onAllNodesWithText("약 8,000엔").assertCountEquals(0)
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
class WeekendModelTest {
    private val fixtures = PlaceFixtures()
    private val repository = FakePlacesRepository(fixtures)

    @Before
    fun main() = Dispatchers.setMain(UnconfinedTestDispatcher())

    @After
    fun reset() = Dispatchers.resetMain()

    private fun model(online: Boolean) = WeekendViewModel(repository, FakeDevice(online), Dismissals(repository, CoroutineScope(Dispatchers.Main)))
        .apply { today = { LocalDate.of(2020, 12, 18) } }

    @Test
    fun `오프라인이면 요청하지 않고 저장된 계획을 쓴다`() = runTest {
        repository.weekendSnapshot.value = Snapshot(plan(fixtures), FETCHED)
        val model = model(online = false)
        model.state.launchIn(CoroutineScope(backgroundScope.coroutineContext + Dispatchers.Main))
        assertTrue(repository.requests.isEmpty())
        assertEquals(1 to FETCHED, model.state.value.areas.size to model.state.value.basis?.toEpochMilli())
    }

    @Test
    fun `당일과 1박을 바꾸면 그 계획을 받는다`() = runTest {
        repository.failure = null
        val model = model(online = true)
        model.select(1)
        assertEquals(listOf<Any>("weekend:0", "weekend:1"), repository.requests)
    }

    @Test
    fun `지역을 여행과 순서대로 놓은 카드로 한 번만 만든다`() = runTest {
        repository.weekendSnapshot.value = Snapshot(plan(fixtures), FETCHED)
        val model = model(online = false)
        model.state.launchIn(CoroutineScope(backgroundScope.coroutineContext + Dispatchers.Main))
        val area = model.state.value.areas.single()
        val opened = mutableListOf<String>()
        repeat(2) { model.makeTrip(area, "파도 마을 나들이", japanese = false) { opened += it } }
        val created = repository.changes.filterIsInstance<LocalChange.Create>()
        assertEquals(listOf("trip", "plan_card", "plan_card"), created.map { it.entity })
        assertEquals(listOf(created[0].id, created[0].id), opened)
        assertEquals(listOf("2020-12-19", "2020-12-19"), listOf("start_date", "end_date").map { created[0].body.text(it) })
        assertEquals("波の町", created[0].body.getValue("regions").jsonArray.single().jsonPrimitive.content)
        assertEquals(listOf("고래 온천" to "schedule", "돌고래 라멘" to "dining"), created.drop(1).map { it.body.text("title") to it.body.text("category") })
        assertEquals(listOf("1000", "2000"), created.drop(1).map { it.body.text("sort_order") })
        assertEquals(listOf("overture", "overture"), created.drop(1).map { it.body.text("external_provider") })
    }

    private fun JsonObject.text(key: String) = getValue(key).jsonPrimitive.content

    @Test
    fun `하루만 날씨가 좋으면 당일 여행을 그날로 만든다`() {
        val plan = fixtures.weekend()
        val area = plan.areas.single()
        val sunday = area.copy(weather = listOf(AreaWeather("01000", "2020-12-20")))
        assertEquals(LocalDate.of(2020, 12, 20), WeekendRules.start(plan, sunday, 0))
        assertEquals(LocalDate.of(2020, 12, 19), WeekendRules.start(plan, sunday, 1))
        assertEquals(LocalDate.of(2020, 12, 19), WeekendRules.start(plan, area.copy(weather = emptyList()), 0))
    }

    @Test
    fun `지난 주말의 계획은 이번 주말로 보여 주지 않는다`() {
        val plan = fixtures.weekend()
        assertTrue(WeekendRules.current(plan, LocalDate.of(2020, 12, 20)))
        assertFalse(WeekendRules.current(plan, LocalDate.of(2020, 12, 21)))
    }

    @Test
    fun `새로 받은 계획은 계산한 시각을 쓰고 받은 적이 없으면 비운다`() {
        val fresh = WeekendState(snapshot = Snapshot(fixtures.weekend(), FETCHED))
        assertEquals(Instant.parse("2020-12-17T09:00:00Z"), fresh.basis)
        assertEquals(FETCHED, fresh.copy(failed = true).basis?.toEpochMilli())
        assertNull(WeekendState().basis)
    }
}
