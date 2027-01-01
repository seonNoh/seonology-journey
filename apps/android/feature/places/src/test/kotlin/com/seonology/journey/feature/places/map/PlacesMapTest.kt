package com.seonology.journey.feature.places.map

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.places.MapCircle
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlacesMapState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class PlacesMapTest {
    @get:Rule
    val compose = createComposeRule()

    private val pin = PlacePin("p1", "가게", 30.0, 150.0, PlacePin.Kind.VISITED)

    private fun show(mapsEnabled: Boolean) = compose.setContent {
        JourneyTestContent { PlacesMap(mapsEnabled).Content(PlacesMapState(listOf(pin)), {}, null, Modifier.fillMaxWidth()) }
    }

    @Test
    fun `지도 키가 없으면 이유를 보여 준다`() {
        show(mapsEnabled = false)
        compose.onNodeWithText("지도 키가 없는 빌드라 지도를 표시하지 않습니다").assertIsDisplayed()
    }

    @Test
    fun `Google Play 서비스가 없는 기기에서는 지도를 만들지 않는다`() {
        show(mapsEnabled = true) // Robolectric에는 Google Play 서비스가 없다
        compose.onNodeWithText("Google Play 서비스를 쓸 수 없어 지도를 표시하지 않습니다").assertIsDisplayed()
    }

    @Test
    fun `지도를 그릴 수 없는 이유를 키, 서비스, 인터넷의 순서로 고른다`() {
        assertEquals(MapBlock.NO_KEY, MapStart.block(mapsEnabled = false, service = false, online = false))
        assertEquals(MapBlock.NO_SERVICE, MapStart.block(mapsEnabled = true, service = false, online = false))
        assertEquals(MapBlock.OFFLINE, MapStart.block(mapsEnabled = true, service = true, online = false))
        assertNull(MapStart.block(mapsEnabled = true, service = true, online = true))
    }

    @Test
    fun `고른 핀, 첫 핀, 구역, 현재 위치의 순서로 시작 위치를 정한다`() {
        val other = pin.copy(id = "p2", lat = 31.0)
        val circle = MapCircle("z1", 32.0, 150.0, 200)
        val me = 33.0 to 150.0
        assertEquals(31.0, MapStart.of(PlacesMapState(listOf(pin, other), listOf(circle), "p2", me)).lat, 0.0)
        assertEquals(30.0, MapStart.of(PlacesMapState(listOf(pin, other), listOf(circle), "없음", me)).lat, 0.0)
        assertEquals(32.0, MapStart.of(PlacesMapState(circles = listOf(circle), me = me)).lat, 0.0)
        assertEquals(33.0, MapStart.of(PlacesMapState(me = me)).lat, 0.0)
        assertEquals(5f, MapStart.of(PlacesMapState()).zoom)
        assertEquals(listOf(30.0 to 150.0, me), MapStart.points(PlacesMapState(listOf(pin, pin), me = me)))
        assertTrue(MapStart.points(PlacesMapState(me = me)).isEmpty())
    }
}
