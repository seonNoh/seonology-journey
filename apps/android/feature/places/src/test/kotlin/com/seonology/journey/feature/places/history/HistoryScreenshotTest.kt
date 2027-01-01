package com.seonology.journey.feature.places.history

import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import com.seonology.journey.core.media.history.PhotoAccess
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.places.PlaceFixtures
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Duration

/** 지어낸 방문 세 건. 사진은 없는 파일이라 빈 칸으로 나온다. */
internal fun historySamples(fixtures: PlaceFixtures = PlaceFixtures()): List<HistoryVisit> = listOf(
    HistoryVisit(0, NOON, NOON.plus(Duration.ofMinutes(42)), TOKYO, 5, PlaceFixtures.LAT, PlaceFixtures.LNG, near = fixtures.cafe),
    HistoryVisit(1, NOON.plus(Duration.ofDays(1)), NOON.plus(Duration.ofDays(1)), TOKYO, 1, PlaceFixtures.LAT, PlaceFixtures.LNG),
    HistoryVisit(2, NOON.plus(Duration.ofDays(400)), NOON.plus(Duration.ofDays(400)), TOKYO, 1, PlaceFixtures.LAT, PlaceFixtures.LNG),
)

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class HistoryScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private fun check(name: String, state: HistoryUiState, before: () -> Unit = {}) {
        compose.setContent { JourneyTestContent(device.fontScale) { HistoryScreen(state, HistoryActions()) } }
        before()
        compose.onRoot().captureScreen("history-$name-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun intro() = check("intro", HistoryUiState(access = PhotoAccess.DENIED, failed = 3))

    @Test
    fun preview() {
        val found = HistoryFound(historySamples(PlaceFixtures(ja = device.japanese)), 1_240, 30)
        check("preview", HistoryUiState(HistoryStep.Preview(found, setOf(0)), PhotoAccess.SELECTED)) { compose.onNodeWithTag("history-year-2020").performClick() }
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}
