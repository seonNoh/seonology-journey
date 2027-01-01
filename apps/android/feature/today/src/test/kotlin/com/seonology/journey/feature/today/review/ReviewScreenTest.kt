package com.seonology.journey.feature.today.review

import android.graphics.Color
import android.graphics.drawable.ColorDrawable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import androidx.compose.ui.test.swipeUp
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 지어낸 자료. 사진은 주소가 없어 아이콘으로 나온다. */
private object Sample {
    val names = mapOf("grocery" to CategoryName("장보기", "食料品"), "living" to CategoryName("생활용품", "日用品"), "eatout" to CategoryName("외식", "外食"))

    val receipt = ReviewEntry(
        ReviewType.RECEIPT, "r", 3, 0, title = "モリノ", titleKo = "모리노 마트", amount = Money(3_482, "JPY"), date = "2020-12-14",
        categories = listOf("grocery", "living", "eatout"), ownCategories = 2, splitByItem = true, suspects = setOf(Suspect.TOTAL, Suspect.ITEMS),
        gap = Money(3, "JPY"), itemCount = 14, match = ReviewMatch("t", "モリノ", "2020-12-14"),
    )
    val transaction = ReviewEntry(
        ReviewType.TRANSACTION, "t2", 5, 1, title = "ハルカ食堂", titleKo = "하루카 식당", amount = Money(48_000, "KRW"), jpy = Money(5_120, "JPY"), jpyEstimated = true,
        date = "2020-12-13", categories = listOf("eatout", "grocery"), ownCategories = 1, partner = "partner", askedMe = true,
    )
    val failed = ReviewEntry(ReviewType.FAILED, "s", 2, 2, failureCode = "IMAGE_UNREADABLE", tripId = "trip")

    val visit = ReviewEntry(
        ReviewType.VISIT, "v", 2, 3, date = "2020-12-12",
        visit = ReviewVisit("12:30", VisitSource.PHOTO, null, listOf(ReviewPlace("p1", "波カフェ", "파도 카페", address = "波の町 1"), ReviewPlace("p2", "鯨茶房", "고래 다방"))),
    )
    val card = ReviewEntry(ReviewType.CARD_PLACE, "c", 4, 4, title = "바닷가 점심", date = "2020-12-20", tripId = "trip")

    fun state(vararg entries: ReviewEntry) = ReviewState(waiting = entries.toList(), names = names)
}

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ReviewScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    @Test
    fun review() {
        compose.setContent {
            JourneyTestContent(device.fontScale) { ReviewScreen(Sample.state(Sample.receipt, Sample.transaction, Sample.failed).copy(later = 1)) }
        }
        compose.onRoot().captureScreen("review-$device")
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
class ReviewScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val handlers = ReviewHandlers(
        confirm = { calls += "confirm ${it.id}" }, totalOnly = { calls += "total ${it.id}" }, edit = { calls += "edit ${it.id}" },
        reject = { calls += "reject ${it.id}" }, later = { calls += "later ${it.id}" }, ask = { calls += "ask ${it.id}" }, retry = { calls += "retry ${it.id}" },
        retake = { calls += "retake ${it.tripId}" }, enter = { calls += "enter ${it.tripId}" },
        choose = { _, choice -> calls += choice.place?.let { "place ${it.id}" } ?: "choose ${choice.categoryId} ${choice.link}" },
        searchPlace = { calls += "search ${it.id}" }, typePlace = { calls += "type $it" }, findPlace = { calls += "find" }, pickPlace = { calls += "pick ${it.id}" },
        select = { calls += "select ${it.id}" }, undo = { calls += "undo ${it.number}" }, showLater = { calls += "show later" },
    )

    private fun show(state: ReviewState) = compose.setContent { JourneyTestContent { ReviewScreen(state, handlers = handlers) } }
    private fun press(vararg labels: String) = labels.forEach { compose.onNodeWithText(it).performScrollTo().performClick() }

    @Test
    fun `밀기로 하는 일은 버튼으로도 할 수 있다`() {
        show(Sample.state(Sample.receipt))
        press("확정", "수정", "합계만 저장", "나중에", "제외")
        assertEquals(listOf("confirm r", "edit r", "total r", "later r", "reject r"), calls)
        compose.onAllNodesWithText("상대에게 묻기").assertCountEquals(0) // 영수증에는 확인할 사람 칸이 없다
    }

    @Test
    fun `오른쪽으로 밀면 확정하고 왼쪽으로 밀면 미룬다`() {
        show(Sample.state(Sample.transaction))
        compose.onNodeWithTag("review-card").performTouchInput { swipeRight() }
        compose.waitForIdle()
        compose.onNodeWithTag("review-card").performTouchInput { swipeLeft() }
        compose.waitForIdle()
        assertEquals(listOf("confirm t2", "later t2"), calls)
    }

    @Test
    fun `위로 밀거나 버튼을 누르면 상대에게 묻는다`() {
        show(Sample.state(Sample.transaction))
        compose.onNodeWithTag("review-card").performTouchInput { swipeUp() }
        compose.waitForIdle()
        press("상대에게 묻기")
        assertEquals(listOf("ask t2", "ask t2"), calls)
    }

    @Test
    fun `합계를 읽지 못한 영수증은 밀어도 확정하지 않는다`() {
        show(Sample.state(Sample.receipt.copy(amount = null)))
        compose.onNodeWithText("확정").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("review-card").performTouchInput { swipeRight() }
        compose.waitForIdle()
        assertEquals(emptyList<String>(), calls)
    }

    @Test
    fun `인터넷이 없으면 영수증만 확정할 수 있다`() {
        show(Sample.state(Sample.receipt).copy(online = false))
        compose.onNodeWithText("확정").performScrollTo().assertIsEnabled()
    }

    @Test
    fun `인터넷이 없으면 거래의 확정 버튼을 끄고 이유를 적는다`() {
        show(Sample.state(Sample.transaction).copy(online = false))
        compose.onNodeWithText("확정").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithText("거래는 인터넷에 연결되면 확정할 수 있습니다.").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `읽지 못한 영수증은 다시 읽거나 다시 찍거나 직접 입력한다`() {
        show(Sample.state(Sample.failed))
        press("다시 읽기", "다시 찍기", "직접 입력")
        assertEquals(listOf("retry s", "retake trip", "enter trip"), calls)
        compose.onAllNodesWithText("확정").assertCountEquals(0)
    }

    @Test
    fun `방문은 후보를 고르거나 다른 장소를 찾거나 방문이 아니라고 답한다`() {
        show(Sample.state(Sample.visit))
        compose.onNodeWithText("방문 · 12.12 12:30 · 사진").assertIsDisplayed()
        press("고래 다방", "다른 장소", "확정", "방문 아님")
        assertEquals(listOf("place p2", "search v", "confirm v", "reject v"), calls)
        compose.onAllNodesWithText("분류").assertCountEquals(0)
    }

    @Test
    fun `장소를 고르지 않은 방문은 확정할 수 없고 찾은 곳을 고르면 확정할 수 있다`() {
        val entry = Sample.visit.copy(visit = Sample.visit.visit!!.copy(places = emptyList()))
        var state by mutableStateOf(Sample.state(entry))
        compose.setContent { JourneyTestContent { ReviewScreen(state, handlers = handlers) } }
        compose.onNodeWithText("확정").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithText("다녀온 곳을 골라 주세요.").assertExists()
        state = state.copy(choices = mapOf(entry.key to ReviewChoice(place = ReviewPlace("p9", "別の店", "다른 가게"))))
        compose.waitForIdle()
        compose.onNodeWithText("다른 가게").assertExists()
        compose.onNodeWithText("확정").performScrollTo().assertIsEnabled()
    }

    @Test
    fun `다른 장소는 저장한 곳과 찾은 곳에서 고른다`() {
        val search = PlaceSearch(Sample.visit, "고래", saved = listOf(ReviewPlace("p2", "鯨茶房", "고래 다방")), found = listOf(ReviewPlace("p2", "鯨茶房"), ReviewPlace("p3", "鯨食堂", "고래 식당")))
        compose.setContent { JourneyTestContent { PlaceSearchContent(search, online = true, handlers = handlers) } }
        compose.onNodeWithTag("place-find").performClick()
        compose.onAllNodesWithText("고래 다방").assertCountEquals(1)
        compose.onNodeWithTag("place-p3").performClick()
        assertEquals(listOf("find", "pick p3"), calls)
    }

    @Test
    fun `장소를 못 찾은 일정은 일정을 열거나 미룬다`() {
        show(Sample.state(Sample.card))
        press("일정 열기", "나중에")
        assertEquals(listOf("edit c", "later c"), calls)
        for (label in listOf("확정", "제외")) compose.onAllNodesWithText(label).assertCountEquals(0)
        compose.onNodeWithTag("review-card").performTouchInput { swipeRight() }
        compose.waitForIdle()
        assertEquals(2, calls.size)
    }

    @Test
    fun `분류와 연결할 거래를 고른다`() {
        show(Sample.state(Sample.receipt))
        press("생활용품", "새 거래로 저장")
        assertEquals(listOf("choose living true", "choose null false"), calls)
    }

    @Test
    fun `모두 처리하면 미룬 것 다시 보기와 되돌리기가 나온다`() {
        show(ReviewState(later = 2, undo = ReviewStep(7, ReviewAction.LATER, Sample.receipt)))
        press("미룬 것 다시 보기")
        assertEquals(listOf("show later"), calls)
        compose.onAllNodesWithText("되돌리기").assertCountEquals(2) // 화면의 버튼과 아래의 알림
    }

    @Test
    fun `되돌리기를 누르면 마지막에 한 일을 되돌린다`() {
        show(ReviewState(undo = ReviewStep(7, ReviewAction.CONFIRM, Sample.receipt)))
        compose.onNodeWithText("확정: 모리노 마트").assertIsDisplayed()
        compose.onNodeWithTag("snackbar-action").performClick()
        compose.waitForIdle()
        assertEquals(listOf("undo 7"), calls)
    }

    @Test
    fun `금액 숨김을 켜면 합계와 차이가 보이지 않는다`() {
        compose.setContent { CompositionLocalProvider(LocalAmountsHidden provides true) { JourneyTestContent { ReviewScreen(Sample.state(Sample.receipt)) } } }
        compose.onAllNodesWithText("3,482엔").assertCountEquals(0)
        compose.onAllNodesWithText("3엔").assertCountEquals(0)
    }

    @Test
    fun `금액을 숨기는 동안 카드의 영수증 원본도 가린다`() {
        var hidden by mutableStateOf(false)
        val entry = Sample.receipt.copy(image = ReviewImage(ColorDrawable(Color.RED), "sample"))
        compose.setContent { CompositionLocalProvider(LocalAmountsHidden provides hidden) { JourneyTestContent { ReviewScreen(Sample.state(entry)) } } }
        compose.onNodeWithContentDescription("영수증 원본").assertExists()
        hidden = true
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription("영수증 원본").assertCountEquals(0)
        compose.onNodeWithContentDescription("금액을 숨겨 원본을 가림").assertExists()
    }
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.UNFOLDED)
class ReviewWideScreenTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun `펼친 화면은 대기 목록에서 다른 항목을 고를 수 있다`() {
        val selected = mutableListOf<String>()
        compose.setContent {
            JourneyTestContent { ReviewScreen(Sample.state(Sample.receipt, Sample.transaction), handlers = ReviewHandlers(select = { selected += it.id })) }
        }
        compose.onNodeWithText("하루카 식당").performScrollTo().performClick()
        assertEquals(listOf("t2"), selected)
    }

    @Test
    fun `금액을 숨기는 동안 펼친 화면의 영수증 원본도 가린다`() {
        var hidden by mutableStateOf(false)
        val entry = Sample.receipt.copy(image = ReviewImage(ColorDrawable(Color.RED), "sample"))
        compose.setContent { CompositionLocalProvider(LocalAmountsHidden provides hidden) { JourneyTestContent { ReviewScreen(Sample.state(entry)) } } }
        compose.onNodeWithContentDescription("영수증 원본").assertExists()
        hidden = true
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription("영수증 원본").assertCountEquals(0)
        compose.onNodeWithContentDescription("금액을 숨겨 원본을 가림").assertExists()
    }
}
