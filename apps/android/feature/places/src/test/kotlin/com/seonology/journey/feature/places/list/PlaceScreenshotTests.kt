package com.seonology.journey.feature.places.list

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.places.EmptyMap
import com.seonology.journey.feature.places.detail.PlaceDetailScreen
import com.seonology.journey.feature.places.rating.VisitRatingScreen
import com.seonology.journey.feature.places.visited.VisitedAreasScreen
import com.seonology.journey.feature.places.zones.PrivateZonesScreen
import org.junit.After
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.util.TimeZone

/**
 * 화면 하나를 접은 화면과 펼친 화면, 두 언어, 두 화면 모드, 글자 100%와 200%에서 그린다.
 * 한 클래스에 그림을 모으면 CI의 메모리를 넘을 수 있어 화면마다 클래스를 나눈다.
 */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
abstract class PlaceScreenshots(private val name: String, private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    // 기준 시각은 휴대폰의 시간대로 표시한다.
    @Before
    fun fixZone() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    @Composable
    internal abstract fun Screen(samples: PlaceSamples)

    @Test
    fun screen() {
        compose.setContent { JourneyTestContent(device.fontScale) { Screen(PlaceSamples(device.japanese)) } }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    companion object {
        fun cases(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}

class PlacesListScreenshotTest(device: DeviceCase) : PlaceScreenshots("places-list", device) {
    @Composable
    override fun Screen(samples: PlaceSamples) = PlacesScreen(samples.list, "", EmptyMap)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = PlaceScreenshots.cases()
    }
}

class PlaceDetailScreenshotTest(device: DeviceCase) : PlaceScreenshots("places-detail", device) {
    @Composable
    override fun Screen(samples: PlaceSamples) = PlaceDetailScreen(samples.detail)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = PlaceScreenshots.cases()
    }
}

class VisitRatingScreenshotTest(device: DeviceCase) : PlaceScreenshots("places-rating", device) {
    @Composable
    override fun Screen(samples: PlaceSamples) = VisitRatingScreen(samples.rating)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = PlaceScreenshots.cases()
    }
}

class VisitedAreasScreenshotTest(device: DeviceCase) : PlaceScreenshots("places-areas", device) {
    @Composable
    override fun Screen(samples: PlaceSamples) = VisitedAreasScreen(samples.areas)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = PlaceScreenshots.cases()
    }
}

class PrivateZonesScreenshotTest(device: DeviceCase) : PlaceScreenshots("places-zones", device) {
    @Composable
    override fun Screen(samples: PlaceSamples) = PrivateZonesScreen(samples.zones, EmptyMap)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = PlaceScreenshots.cases()
    }
}
