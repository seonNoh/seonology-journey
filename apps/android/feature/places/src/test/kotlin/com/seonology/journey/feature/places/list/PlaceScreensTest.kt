package com.seonology.journey.feature.places.list

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.places.EmptyMap
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlaceRecordKey
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.VisitedAreasKey
import com.seonology.journey.feature.places.detail.PlaceActions
import com.seonology.journey.feature.places.detail.PlaceDetailScreen
import com.seonology.journey.feature.places.detail.PlaceDetailState
import com.seonology.journey.feature.places.detail.PlaceProblem
import com.seonology.journey.feature.places.detail.PlaceProblemActions
import com.seonology.journey.feature.places.rating.RatingDraft
import com.seonology.journey.feature.places.rating.VisitRatingScreen
import com.seonology.journey.feature.places.visited.VisitedAreasScreen
import com.seonology.journey.feature.places.zones.PrivateZonesScreen
import com.seonology.journey.feature.places.zones.PrivateZonesState
import com.seonology.journey.feature.places.zones.ZoneActions
import com.seonology.journey.feature.places.zones.ZoneDraft
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class PlaceScreensTest {
    @get:Rule
    val compose = createComposeRule()

    private val samples = PlaceSamples()

    @Test
    fun `목록에서 장소와 바로가기를 열고 찜한 곳으로 바꾼다`() {
        val opened = mutableListOf<Any>()
        compose.setContent { JourneyTestContent { PlacesScreen(samples.list, "", EmptyMap, onNavigate = { opened += it }) } }
        compose.onAllNodesWithTag("place-p3").assertCountEquals(0)
        compose.onNodeWithTag("place-p1").performClick()
        compose.onNodeWithText("내 지도").performScrollTo().performClick()
        compose.onNodeWithTag("places-record").performClick()
        compose.onNodeWithTag("tab-wished").performClick()
        compose.onNodeWithTag("place-p3").assertIsDisplayed()
        assertEquals(listOf(PlaceKey("p1"), VisitedAreasKey, PlaceRecordKey()), opened)
    }

    @Test
    fun `지도에서 핀을 누르면 그 장소를 아래에 보여 준다`() {
        var drawn = PlacesMapState()
        var select: (String) -> Unit = {}
        val map = PlacesMapContent { state, onSelect, _, _ ->
            drawn = state
            select = onSelect
        }
        compose.setContent { JourneyTestContent { PlacesScreen(samples.list, "", map) } }
        compose.onNodeWithTag("places-view").performClick()
        compose.runOnIdle {
            assertEquals(listOf("p1", "p2"), drawn.pins.map { it.id })
            select("p2")
        }
        compose.onNodeWithTag("place-p2").assertIsDisplayed()
    }

    @Test
    fun `금액 숨김을 켜면 상세의 금액을 모두 가린다`() {
        compose.setContent { JourneyTestContent { CompositionLocalProvider(LocalAmountsHidden provides true) { PlaceDetailScreen(samples.detail) } } }
        for (amount in listOf("1,320", "660엔", "600엔", "720엔")) compose.onAllNodesWithText(amount, substring = true).assertCountEquals(0)
        compose.onNodeWithTag("spent").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `외부 구역은 값이 있을 때만 출처와 함께 보여 준다`() {
        var state by mutableStateOf(samples.detail)
        compose.setContent { JourneyTestContent { PlaceDetailScreen(state) } }
        compose.onNodeWithTag("open-google").performScrollTo().assertIsDisplayed()
        assertTrue(compose.onAllNodesWithText("Google Maps").fetchSemanticsNodes().isNotEmpty())
        compose.onNodeWithText("Powered by ホットペッパーグルメ Webサービス").performScrollTo().assertIsDisplayed()
        compose.runOnIdle { state = samples.offlineDetail }
        compose.onAllNodesWithTag("google").assertCountEquals(0)
        compose.onAllNodesWithTag("hotpepper").assertCountEquals(0)
        compose.onNodeWithText("사진과 거래는 인터넷에 연결되면 나타납니다.").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("visit-v1").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `상세에서 찜과 평가를 누르고 충돌한 값을 고른다`() {
        val done = mutableListOf<Any>()
        val problem = PlaceProblem("o1", "place_profile", "p1", conflict = true)
        compose.setContent {
            JourneyTestContent {
                PlaceDetailScreen(
                    samples.detail.copy(problems = listOf(problem)),
                    actions = PlaceActions(
                        onWish = { done += "wish" }, onRate = { done += "rate:$it" }, onDismissPlace = { done += "dismiss" },
                        problems = PlaceProblemActions(onChoose = { _, mine -> done += mine }),
                    ),
                )
            }
        }
        compose.onNodeWithTag("wish").performClick()
        compose.onNodeWithTag("use-theirs").performClick()
        compose.onNodeWithTag("rate").performScrollTo().performClick()
        compose.onNodeWithTag("dismiss").performScrollTo().performClick()
        assertEquals(listOf("wish", false, "rate:v1", "dismiss"), done)
    }

    @Test
    fun `휴대폰에 없는 장소는 인터넷이 없으면 다시 시도하게 한다`() {
        var retried = 0
        compose.setContent {
            JourneyTestContent { PlaceDetailScreen(PlaceDetailState(failure = ApiFailure.Offline), actions = PlaceActions(onRetry = { retried++ })) }
        }
        compose.onNodeWithText("다시 시도").performClick()
        assertEquals(1, retried)
    }

    @Test
    fun `별점과 재방문 의사와 메뉴의 평가를 골라 저장한다`() {
        val saved = mutableListOf<RatingDraft>()
        compose.setContent { JourneyTestContent { VisitRatingScreen(samples.rating, onSave = { saved += it }) } }
        compose.onNodeWithTag("rating-save").assertIsNotEnabled()
        compose.onNodeWithTag("star-4").performClick()
        compose.onNodeWithTag("star-4").assertIsSelected()
        compose.onNodeWithTag("again--1").performScrollTo().performClick()
        compose.onNodeWithTag("dish-good-d2").performScrollTo().performClick()
        compose.onNodeWithTag("rating-save").assertIsEnabled().performClick()
        assertEquals(listOf(RatingDraft(4, -1, "", mapOf("d2" to 1))), saved)
    }

    @Test
    fun `평가를 저장하지 않고 나가면 먼저 묻는다`() {
        var left = 0
        compose.setContent { JourneyTestContent { VisitRatingScreen(samples.rating, onBack = { left++ }) } }
        compose.onNodeWithTag("star-2").performClick()
        compose.onNodeWithContentDescription("뒤로").performClick()
        compose.runOnIdle { assertEquals(0, left) }
        compose.onNodeWithTag("confirm-ok").performClick()
        compose.runOnIdle { assertEquals(1, left) }
    }

    @Test
    fun `지역을 누르면 방문과 지출을 보여 주고 소속이 없는 땅은 누를 수 없다`() {
        compose.setContent { JourneyTestContent { VisitedAreasScreen(samples.areas) } }
        compose.onNodeWithTag("area-map").performTouchInput { click(Offset(width * 0.48f, height * 0.5f)) } // 오른쪽 땅
        compose.mainClock.advanceTimeBy(1_000)
        compose.onAllNodesWithTag("selected-area").assertCountEquals(0)
        compose.onNodeWithTag("areas").performScrollToNode(hasTestTag("area-01000"))
        compose.onNodeWithTag("area-01000").performClick()
        compose.onNodeWithTag("areas").performScrollToNode(hasTestTag("selected-area"))
        compose.onNodeWithTag("selected-area").assertIsDisplayed()
        compose.onNodeWithText("5,320엔").assertExists()
    }

    @Test
    fun `구역의 이름과 반경을 정해 저장하고 좌표는 화면에 적지 않는다`() {
        val saved = mutableListOf<Pair<String, Int>>()
        val removed = mutableListOf<String>()
        compose.setContent {
            var state by remember { mutableStateOf(samples.zones) }
            JourneyTestContent {
                PrivateZonesScreen(
                    state, EmptyMap,
                    actions = ZoneActions(
                        onEdit = { state = PrivateZonesState(samples.zones.zones, ZoneDraft(it.lat, it.lng, it.label, it.radiusM, it.id)) },
                        onSave = { label, radius ->
                            saved += label to radius
                            state = samples.zones
                        },
                        onRemove = { removed += it },
                    ),
                )
            }
        }
        for (number in listOf("29.0", "149.0")) compose.onAllNodesWithText(number, substring = true).assertCountEquals(0)
        compose.onNodeWithTag("zone-z1").performClick()
        compose.onNodeWithTag("zone-radius-300").performClick()
        compose.onNodeWithTag("zone-save").performClick()
        compose.onNodeWithTag("zone-delete-z1").performClick()
        compose.onNodeWithTag("confirm-ok").performClick()
        compose.runOnIdle { assertEquals(listOf("집" to 300) to listOf("z1"), saved to removed) }
    }
}
