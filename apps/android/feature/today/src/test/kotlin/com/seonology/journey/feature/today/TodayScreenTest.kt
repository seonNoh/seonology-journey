package com.seonology.journey.feature.today

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.today.review.ReviewCounts
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.LocalDate

/** 지어낸 자료. 해가 바뀌어도 그림이 같도록 날짜에 연도가 나오는 해를 쓴다. */
private fun state(japanese: Boolean = false) = TodayState(
    date = LocalDate.of(2020, 12, 20),
    next = listOf(
        NextPlan(
            "c1", "t1", CardCategory.TRANSIT, if (japanese) "空港行き特急" else "공항 가는 특급",
            LocalDate.of(2020, 12, 20), "2020-12-20T09:05:00+09:00", "Asia/Tokyo", if (japanese) "中央駅" else "중앙역", inDays = 0,
        ),
        NextPlan(
            "c2", "t1", CardCategory.DINING, if (japanese) "夕食" else "저녁 식사",
            LocalDate.of(2020, 12, 21), "2020-12-21T18:30:00+09:00", "Asia/Tokyo", inDays = 1,
        ),
        NextPlan(
            "c3", "t1", CardCategory.LODGING, if (japanese) "温泉旅館" else "온천 숙소",
            LocalDate.of(2020, 12, 24), "2020-12-24T15:00:00+09:00", "Asia/Tokyo", inDays = 4,
        ),
    ),
    trips = listOf(
        UpcomingTrip("t1", if (japanese) "冬の温泉旅行" else "겨울 온천 여행", "2021-01-01", "2021-01-04", TripPhase.Before(12)),
        UpcomingTrip("t2", if (japanese) "春の週末旅行" else "봄 주말 여행", "2021-03-20", "2021-03-21", TripPhase.Before(90)),
    ),
    online = false,
    reauth = true,
    waiting = 2,
    problems = 1,
)

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class TodayScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    @Test
    fun today() {
        compose.setContent { JourneyTestContent(device.fontScale) { TodayScreen(state(device.japanese)) } }
        // 한국어의 밝은 화면은 기존 기준 그림의 이름을 그대로 쓴다.
        compose.onRoot().captureScreen("today-$device".replace("-ko-light", ""))
        compose.assertNoClippedText()
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class TodayScreenTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun `로그인이 만료돼도 일정과 여행은 그대로 보인다`() {
        var logins = 0
        compose.setContent { JourneyTestContent { TodayScreen(state(), onLogin = { logins++ }) } }
        compose.onNodeWithText("공항 가는 특급").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("겨울 온천 여행").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("다시 로그인").performScrollTo().performClick()
        assertEquals(1, logins)
    }

    @Test
    fun `일정과 여행을 누르면 그 항목을 연다`() {
        val opened = mutableListOf<String>()
        compose.setContent {
            JourneyTestContent { TodayScreen(state(), onOpenTrip = { opened += it }, onOpenCard = { trip, card -> opened += "$trip/$card" }) }
        }
        compose.onNodeWithText("저녁 식사").performScrollTo().performClick()
        compose.onNodeWithText("봄 주말 여행").performScrollTo().performClick()
        assertEquals(listOf("t1/c2", "t2"), opened)
    }

    @Test
    fun `자료가 없으면 여행 만들기만 안내한다`() {
        var trips = 0
        compose.setContent { JourneyTestContent { TodayScreen(TodayState(LocalDate.of(2020, 12, 20)), onOpenTrips = { trips++ }) } }
        compose.onNodeWithText("예정된 일정이 없습니다").assertIsDisplayed()
        compose.onNodeWithText("여행 만들기").performScrollTo().performClick()
        assertEquals(1, trips)
    }

    @Test
    fun `연결되어 있으면 전송 대기 건수를 배지로 보여 준다`() {
        compose.setContent { JourneyTestContent { TodayScreen(state().copy(online = true, reauth = false)) } }
        compose.onNodeWithText("전송 대기 2").assertIsDisplayed()
        compose.onNodeWithText("확인 필요 1").assertIsDisplayed()
        compose.onAllNodesWithText("다시 로그인").assertCountEquals(0)
    }

    @Test
    fun `2단계에 없는 가계부 자료는 나오지 않는다`() {
        compose.setContent { JourneyTestContent { TodayScreen(state()) } }
        compose.onAllNodesWithText("이번 달 지출").assertCountEquals(0)
    }

    @Test
    fun `확인할 항목이 있으면 건수를 보여 주고 누르면 확인함을 연다`() {
        var opened = 0
        compose.setContent { JourneyTestContent { TodayScreen(state().copy(review = ReviewCounts(receipts = 2, transactions = 1, visits = 3, cards = 1)), onOpenReview = { opened++ }) } }
        compose.onNodeWithText("영수증 2 · 거래 1 · 방문 3 · 일정 장소 1").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("7건").performClick()
        assertEquals(1, opened)
    }

    @Test
    fun `확인할 항목이 없으면 카드를 보여 주지 않는다`() {
        compose.setContent { JourneyTestContent { TodayScreen(state()) } }
        compose.onAllNodesWithText("확인할 항목").assertCountEquals(0)
    }

    @Test
    fun `좁은 화면에서는 머리글의 프로필로 설정을 연다`() {
        var opened = 0
        compose.setContent { JourneyTestContent { TodayScreen(state(), onOpenSettings = { opened++ }) } }
        compose.onNodeWithContentDescription("설정").performClick()
        assertEquals(1, opened)
    }

    @Test
    @Config(qualifiers = Devices.UNFOLDED)
    fun `왼쪽 메뉴에 설정이 있는 넓은 화면에는 프로필이 없다`() {
        compose.setContent { JourneyTestContent { TodayScreen(state()) } }
        compose.onAllNodesWithTag("today-settings").assertCountEquals(0)
    }
}
