package com.seonology.journey.feature.places.record

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.VisitRating
import com.seonology.journey.core.designsystem.HIDDEN_AMOUNT
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.places.EmptyMap
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.PlacesMapContent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 지어낸 자료. 이름과 주소는 실제로 없다. */
private class RecordSample(ja: Boolean = false) {
    private val fixtures = PlaceFixtures(ja)
    val name = LocalizedName("波カフェ", ko = "파도 카페", ja = "波カフェ")
    val last = LastVisit(
        "2020-12-01", 3,
        listOf(LastDish("ラテ", "라테", Money(600, "JPY"), mine = true, partner = true), LastDish("チーズケーキ", "치즈 케이크", Money(720, "JPY"), mine = false, partner = null)),
        Money(1_320, "JPY"), VisitRating("a", 5, 1), VisitRating("b", 4, 0),
    )
    val catalog = PlaceCandidate(name, 0.9, address = fixtures.t("파도 마을 1-2", "波の町 1-2"), geom = Coordinates(30.0, 150.0), catalogId = "p1")
    val google = PlaceCandidate(LocalizedName("地図食堂"), 0.8, address = fixtures.t("파도 마을 3", "波の町 3"), geom = Coordinates(30.0, 150.0), googlePlaceId = "g1")
    val choose = RecordState(shared = fixtures.t("주말에 갈 곳", "週末に行く場所"), kind = RecordAs.WISH, found = listOf(catalog, google))
    val chosen = RecordState(target = RecordTarget.Known("p1", name, catalog.address), last = last)
}

@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class PlaceRecordScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private fun capture(name: String, state: RecordState) {
        compose.setContent { JourneyTestContent(device.fontScale) { PlaceRecordScreen(state, RecordActions(), EmptyMap) } }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun chosen() = capture("record-place", RecordSample(device.japanese).chosen)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class PlaceRecordScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val sample = RecordSample()
    private val calls = mutableListOf<String>()
    private val actions = RecordActions(
        close = { calls += "close" }, type = { calls += "type $it" }, find = { calls += "find" }, retry = { calls += "retry" }, pick = { calls += "pick ${it.catalogId ?: it.googlePlaceId}" },
        draft = { calls += "draft" }, edit = { calls += "edit ${it.name} ${it.pin?.lat}" }, choose = { calls += "choose $it" }, save = { calls += "save" }, undo = { calls += "undo" },
        rate = { calls += "rate $it" },
    )

    private fun show(state: RecordState, map: PlacesMapContent = EmptyMap, here: Coordinates? = null) = content { PlaceRecordScreen(state, actions, map, here = here) }
    private fun content(body: @Composable () -> Unit) = compose.setContent { JourneyTestContent { body() } }

    @Test
    fun `공유받은 글을 보여 주고 후보를 고르며 Google 결과에는 출처를 적는다`() {
        show(sample.choose)
        compose.onNodeWithText("주말에 갈 곳").assertIsDisplayed()
        compose.onNodeWithText("파도 마을 3 · Google Maps").assertIsDisplayed()
        compose.onNodeWithTag("record-candidate-p1").performClick()
        compose.onNodeWithTag("record-candidate-g1").performClick()
        assertEquals(listOf("pick p1", "pick g1"), calls)
    }

    @Test
    fun `오프라인이면 글을 남기고 다시 시도하거나 검색한다`() {
        show(sample.choose.copy(found = null, problem = RecordProblem.OFFLINE))
        compose.onNodeWithTag("record-shared").assertIsDisplayed()
        compose.onNodeWithTag("record-retry").performClick()
        compose.onNodeWithTag("record-query").performTextInput("라")
        assertEquals(listOf("retry", "type 라"), calls)
    }

    @Test
    fun `핀을 놓아야 저장할 수 있고 길게 누른 위치가 핀이 된다`() {
        var press: ((Double, Double) -> Unit)? = null
        val draft = RecordTarget.Draft("바다 식당", sample.google)
        show(RecordState(shared = "", kind = RecordAs.WISH, target = draft), { _, _, onLongPress, _ -> press = onLongPress })
        compose.onNodeWithTag("record-save").assertIsNotEnabled()
        compose.runOnIdle { press!!(31.0, 151.0) }
        assertEquals(listOf("edit 바다 식당 31.0"), calls)
    }

    @Test
    fun `이름과 핀이 있으면 저장한다`() {
        show(RecordState(target = RecordTarget.Draft("바다 식당", pin = Coordinates(31.0, 151.0))), here = Coordinates(32.0, 152.0))
        compose.onNodeWithTag("record-here").performScrollTo().performClick()
        compose.onNodeWithTag("record-save").assertIsEnabled().performClick()
        assertEquals(listOf("edit 바다 식당 32.0", "save"), calls)
    }

    @Test
    fun `고른 곳의 지난 메뉴와 금액과 두 사람의 평가를 보고 저장한다`() {
        show(sample.chosen)
        for (text in listOf("2020.12.01 · 3번 방문", "1,320엔", "라테", "나: 좋음 · 상대: 좋음", "나: 아쉬움", "나: 별점 5 · 또 가고 싶음", "상대: 별점 4 · 보통")) {
            compose.onNodeWithText(text).performScrollTo().assertIsDisplayed()
        }
        compose.onNodeWithTag("record-save").performClick()
        assertEquals(listOf("save"), calls)
    }

    @Test
    fun `금액을 숨기면 지난 방문의 금액이 하나도 보이지 않는다`() {
        content { CompositionLocalProvider(LocalAmountsHidden provides true) { PlaceRecordScreen(sample.chosen, actions, EmptyMap) } }
        for (amount in listOf("1,320", "600", "720")) compose.onAllNodesWithText(amount, substring = true).assertCountEquals(0)
        compose.onAllNodesWithText(HIDDEN_AMOUNT).assertCountEquals(0) // 읽어 주는 글은 「금액 숨김」이다
        compose.onNodeWithText("라테").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `저장한 뒤에는 되돌리거나 평가한다`() {
        show(RecordState(done = RecordDone(RecordAs.VISIT, sample.name, visitId = "v1", undo = PlaceEdits.deleteVisit("v1"))))
        compose.onNodeWithText("파도 카페").assertIsDisplayed()
        for (tag in listOf("record-rate", "record-undo", "record-done")) compose.onNodeWithTag(tag).performScrollTo().performClick()
        assertEquals(listOf("rate v1", "undo", "close"), calls)
    }

    @Test
    fun `이미 찜한 곳에는 되돌리기가 없다`() {
        show(RecordState(shared = "글", done = RecordDone(RecordAs.WISH, sample.name)))
        compose.onNodeWithText("이미 찜한 곳입니다").assertIsDisplayed()
        compose.onNodeWithTag("record-undo").assertDoesNotExist()
    }
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED_JA)
class PlaceRecordJapaneseTest {
    @get:Rule
    val compose = createComposeRule()

    private val korean = Regex("[가-힣]")

    @Test
    fun `일본어 화면에 한국어가 없다`() {
        val sample = RecordSample(ja = true)
        compose.setContent { JourneyTestContent { PlaceRecordScreen(sample.chosen, RecordActions(), EmptyMap) } }
        val texts = compose.onRoot(useUnmergedTree = true).fetchSemanticsNode().texts()
        assertFalse(texts.toString(), texts.any { korean.containsMatchIn(it) })
    }

    private fun androidx.compose.ui.semantics.SemanticsNode.texts(): List<String> =
        config.getOrElse(androidx.compose.ui.semantics.SemanticsProperties.Text) { emptyList() }.map { it.text } + children.flatMap { it.texts() }
}
