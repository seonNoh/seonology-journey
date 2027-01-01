package com.seonology.journey.feature.places.nearby

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.places.EmptyMap
import com.seonology.journey.feature.places.PlaceAt
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.map.PlacesMap
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

private fun state(fixtures: PlaceFixtures) = NearbyPlacesState(me = PlaceFixtures.LAT to PlaceFixtures.LNG, result = fixtures.nearby())

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class NearbyPlacesScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    @Test
    fun screen() {
        compose.setContent { JourneyTestContent(device.fontScale) { NearbyPlacesScreen(state(PlaceFixtures(device.japanese)), PlacesMap(mapsEnabled = false)) } }
        compose.onRoot().captureScreen("places-nearby-$device")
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
class NearbyPlacesScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val fixtures = PlaceFixtures()

    @Test
    fun `이동 시간과 기분을 바꾸고 추천에서 뺀다`() {
        val filters = mutableListOf<NearbyFilter>()
        val dismissed = mutableListOf<Pair<String, String>>()
        val actions = NearbyActions(onFilter = { filters += it }, onDismiss = { id, name -> dismissed += id to name })
        compose.setContent { JourneyTestContent { NearbyPlacesScreen(state(fixtures), EmptyMap, actions = actions) } }
        compose.onNodeWithTag("travel-CAR_30").performClick()
        compose.onNodeWithTag("mood-meal").performClick()
        compose.onNodeWithTag("nearby-list").performScrollToNode(hasTestTag("place-p1"))
        compose.onNodeWithContentDescription("파도 카페 추천에서 빼기").performClick()
        assertEquals(listOf(NearbyFilter(Travel.CAR_30), NearbyFilter(mood = NearbyRequest.Mood.MEAL)), filters)
        assertEquals(listOf("p1" to "파도 카페"), dismissed)
    }

    @Test
    fun `Google 결과에는 표시를 붙이고 빼기 버튼을 두지 않는다`() {
        val opened = mutableListOf<String>()
        compose.setContent { JourneyTestContent { NearbyPlacesScreen(state(fixtures), EmptyMap, actions = NearbyActions(onOpenGoogle = { opened += it.placeId })) } }
        compose.onNodeWithTag("nearby-list").performScrollToNode(hasTestTag("google-g1"))
        compose.onNodeWithText("Google Maps").assertIsDisplayed()
        compose.onAllNodesWithContentDescription("지도 식당 추천에서 빼기").assertCountEquals(0)
        compose.onNodeWithTag("google-g1").performClick()
        assertEquals(listOf("g1"), opened)
    }

    @Test
    fun `오프라인에서는 저장된 장소를 이유 없이 보여 준다`() {
        val offline = NearbyPlacesState(me = 30.0 to 150.0, online = false, saved = listOf(PlaceAt(fixtures.cafe, 120.0), PlaceAt(fixtures.onsen, 2_224.0)))
        compose.setContent { JourneyTestContent { NearbyPlacesScreen(offline, EmptyMap) } }
        compose.onNodeWithText("인터넷에 연결되어 있지 않습니다").assertIsDisplayed()
        compose.onNodeWithTag("nearby-list").performScrollToNode(hasText("카페 · 120m · 3번 방문"))
        compose.onAllNodesWithContentDescription("비 오는 날 카페 추천에서 빼기").assertCountEquals(0)
        compose.onAllNodesWithText("Google Maps").assertCountEquals(0)
    }

    @Test
    fun `권한이 없으면 허용 버튼을 보여 준다`() {
        var asked = 0
        compose.setContent { JourneyTestContent { NearbyPlacesScreen(NearbyPlacesState(allowed = false), EmptyMap, actions = NearbyActions(onAllow = { asked++ })) } }
        compose.onNodeWithText("위치 허용").performClick()
        assertEquals(1, asked)
    }
}
