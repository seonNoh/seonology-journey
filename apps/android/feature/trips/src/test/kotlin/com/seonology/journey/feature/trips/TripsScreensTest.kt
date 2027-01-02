package com.seonology.journey.feature.trips

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.model.Username
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.ChecklistRow
import com.seonology.journey.core.database.CurrencyTotal
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.FoldCase
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertHingeIsClear
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import kotlinx.serialization.json.JsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Instant
import java.time.LocalDate
import java.util.TimeZone

private val TODAY = LocalDate.of(2020, 12, 14)

/** 지어낸 자료. 실제 좌표는 쓰지 않는다. */
private class Sample(private val ja: Boolean = false) {
    private fun t(ko: String, japanese: String) = if (ja) japanese else ko

    val trip = Fixtures.trip(title = t("겨울 온천 여행", "冬の温泉旅行"), status = "ongoing", liveShare = true)
    val trips = TripsState(
        trips = listOf(
            trip,
            Fixtures.trip("t2", t("봄 주말 여행", "春の週末旅行"), "2021-03-20", "2021-03-21", countries = "\"KR\""),
            Fixtures.trip("t3", t("여름 섬 여행", "夏の島旅行"), "2020-08-01", "2020-08-03", status = "completed"),
        ),
        selectedId = "t1",
        problems = listOf(problem),
    )
    private val days = listOf(Fixtures.day(1, "2020-12-24", t("시내", "市内")), Fixtures.day(2, "2020-12-25"), Fixtures.day(3, "2020-12-26"))
    private val train = Fixtures.card(
        "c1", "transit", t("공항 가는 특급", "空港行き特急"), "confirmed",
        more = "\"day_id\":\"d1\",\"start_at\":\"2020-12-24T09:05:00+09:00\",\"end_at\":\"2020-12-24T10:10:00+09:00\",\"booking_ref\":\"AB12CD\"",
        details = "\"mode\":\"rail\",\"dep_station\":\"${t("중앙역", "中央駅")}\",\"arr_station\":\"${t("공항역", "空港駅")}\",\"dep_platform\":\"3\",\"delay_status\":\"${t("10분 지연", "10分遅れ")}\"",
    )
    private val inn = Fixtures.card(
        "c2", "lodging", t("온천 숙소", "温泉旅館"),
        more = "\"day_id\":\"d1\",\"start_at\":\"2020-12-24T15:00:00+09:00\",\"place_name\":\"${t("온천 숙소", "温泉旅館")}\"," +
            "\"place_name_local\":\"温泉旅館\",\"address\":\"見本県見本市1-2-3\"",
        details = "\"check_in_time\":\"15:00\"",
    )
    private val wish = Fixtures.card("c3", "visit_candidate", t("전망대", "展望台"), "candidate")
    val plan = PlanState(trip, days, listOf(train, inn, wish))
    val nearby = NearbyState(
        trip = trip,
        cards = plan.items.map { it.card },
        departure = Departure(train.card, "2020-12-24T08:40:00+09:00"),
        briefing = inn.card,
        nearby = listOf(wish.card to 240.0),
        location = 1.0 to 2.0,
        allowed = true,
        precise = true,
        partner = PartnerPresenceData(Username.entries.first(), true, "2020-12-24T08:20:00+09:00", LocationPresenceData(1.0, 2.0, 20.0, "2020-12-24T08:20:00+09:00", 82)),
        now = Instant.parse("2020-12-23T23:25:00Z"),
    )
    val checklist = ChecklistState(
        trip.title,
        listOf(
            ChecklistRow("k1", "t1", "packing", t("여권", "パスポート"), true, 0.0, "{}"),
            ChecklistRow("k2", "t1", "packing", t("충전기", "充電器"), false, 1.0, "{}"),
            ChecklistRow("k3", "t1", "booking", t("식당 예약", "レストランの予約"), false, 2.0, "{}"),
        ),
    )
    val expenses = TripExpensesState(
        "t1", trip.title,
        rows = listOf(
            TransactionRow(
                "e1", "expense", "posted", "2020-12-24", 3_400, t("골목 식당", "路地裏の食堂"), "food", "t1", false, "{}", totalMinor = 3_400, occurredAt = "2020-12-24T12:10:00+09:00",
            ),
            TransactionRow(
                "e2", "expense", "posted", "2020-12-24", 2_100, t("공항 특급", "空港特急"), "move", "t1", false, "{}", "KRW", 19_950, estimated = true,
                occurredAt = "2020-12-24T09:00:00+09:00",
            ),
        ),
        currencies = listOf(CurrencyTotal("JPY", 3_400, 3_400), CurrencyTotal("KRW", 19_950, 2_100)),
        categories = listOf(CategoryTotal("food", 3_400, 1), CategoryTotal("move", 2_100, 1)),
        names = listOf(
            CategoryRow("food", null, "food", "식비", "食費", "expense", "variable", "utensils", 0, false, "{}"),
            CategoryRow("move", null, "move", "교통", "交通", "expense", "variable", "train-front", 1, false, "{}"),
        ).associateBy { it.id },
        budget = TripBudget(limit = 120_000, spent = 5_500, reserved = 48_000),
        fetchedAt = Instant.parse("2020-12-24T03:00:00Z").toEpochMilli(),
    )
    val calendar = listOf(
        Fixtures.row("t1", "2020-12-24", "2020-12-26", trip.title), Fixtures.row("t4", "2020-12-05", "2020-12-08", t("시골 여행", "田舎の旅")),
    )
}

private val problem = Problem(
    "o1", "plan_card", "c1", "t1", "특급 3호", conflict = true, diffs = listOf(FieldDiff("booking_ref", JsonPrimitive("AB12"), JsonPrimitive("ZX98"))),
)

private val screens: Map<String, @Composable (Sample) -> Unit> = mapOf(
    "trips" to { TripsScreen(it.trips, today = TODAY) },
    "plan" to { TripPlanScreen(it.plan) },
    "nearby" to { NearbyScreen(it.nearby, sharing = true) },
    "checklist" to { ChecklistScreen(it.checklist) },
    "expenses" to { TripExpensesScreen(it.expenses) },
    "calendar" to { CalendarScreen(it.calendar, today = TODAY) },
)

/** 화면 6개를 접은 화면과 펼친 화면, 두 언어, 두 화면 모드, 글자 100%와 200%에서 그린다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class TripsScreenshotTest(private val screen: String, private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    // 상대의 갱신 시각은 휴대폰의 시간대로 표시한다.
    @Before
    fun fixZone() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    @Test
    fun screen() {
        compose.setContent { JourneyTestContent(device.fontScale) { screens.getValue(screen)(Sample(device.japanese)) } }
        compose.onRoot().captureScreen("$screen-$device")
        compose.assertNoClippedText()
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}-{1}")
        fun cases(): List<Array<Any>> = screens.keys.flatMap { screen -> Devices.ALL.map { arrayOf<Any>(screen, it) } }
    }
}

/** 세워서 반쯤 접은 화면의 일정과 지금 주변. 위는 지도, 아래는 목록이다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class TripsFoldScreenshotTest(private val case: FoldCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(case)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    @Before
    fun fixZone() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    private fun shoot(name: String, content: @Composable (Sample) -> Unit) {
        compose.setContent { JourneyTestContent { content(Sample(case.japanese)) } }
        compose.onRoot().captureScreen("$name-$case")
        compose.assertNoClippedText()
        compose.assertHingeIsClear(case.fold)
    }

    @Test
    fun plan() = shoot("plan") { TripPlanScreen(it.plan, initialCard = "c1", fold = case.fold, media = TripMedia({}, { _, _ -> }, {})) }

    @Test
    fun nearby() = shoot("nearby") { NearbyScreen(it.nearby, sharing = true, fold = case.fold) }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases(): List<Array<Any>> = FoldCase.ALL.filter { it.posture == FoldPosture.TABLETOP }.map { arrayOf<Any>(it) }
    }
}

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class TripsScreensTest {
    @get:Rule
    val compose = createComposeRule()

    private val sample = Sample()

    @Test
    fun `진행 중인 여행과 지난 여행을 나누고 보는 중인 여행을 표시한다`() {
        val opened = mutableListOf<String>()
        compose.setContent { JourneyTestContent { TripsScreen(sample.trips, today = TODAY, onOpen = { opened += it.id }) } }
        compose.onNodeWithText("보는 중").assertIsDisplayed()
        compose.onAllNodesWithText("여름 섬 여행").assertCountEquals(0)
        compose.onNodeWithText("지난 여행").performClick()
        compose.onNodeWithText("여름 섬 여행").performClick()
        assertEquals(listOf("t3"), opened)
    }

    @Test
    fun `제목 없이 여행을 만들면 저장하지 않고 이유를 알린다`() {
        var saved = 0
        compose.setContent { JourneyTestContent { TripsScreen(TripsState(), today = TODAY, onSave = { _, _ -> saved++ }) } }
        compose.onNodeWithContentDescription("새 여행").performClick()
        compose.onNodeWithTag("trip-save").performClick()
        compose.onNodeWithText("제목을 입력하세요").assertIsDisplayed()
        assertEquals(0, saved)
    }

    @Test
    fun `접은 화면에서는 카드를 시트로 연다`() {
        compose.setContent { JourneyTestContent { TripPlanScreen(sample.plan) } }
        compose.onNodeWithTag("plan-list").performScrollToNode(hasTestTag("card-c1"))
        compose.onNodeWithTag("card-c1").performClick()
        compose.onNodeWithTag("sheet").assertIsDisplayed()
        compose.onNodeWithTag("directions").performScrollTo().assertIsDisplayed()
    }

    @Test
    @Config(qualifiers = Devices.UNFOLDED)
    fun `펼친 화면에서는 목록 옆에 카드를 보여 준다`() {
        compose.setContent { JourneyTestContent { TripPlanScreen(sample.plan, initialCard = "c2") } }
        compose.onNodeWithTag("card-view").assertIsDisplayed()
        compose.onNodeWithTag("plan-list").assertIsDisplayed()
        compose.onAllNodesWithTag("sheet").assertCountEquals(0)
        compose.onNodeWithText("지도 키가 없는 빌드라 지도를 표시하지 않습니다").assertIsDisplayed()
    }

    @Test
    @Config(qualifiers = Devices.UNFOLDED)
    fun `세워서 접으면 위에는 지도만 두고 접히는 부분에는 버튼이 없다`() {
        val hinge = with(Density(2.625f)) { Rect(0f, 440.dp.toPx(), 840.dp.toPx(), 460.dp.toPx()) }
        var nearby by mutableStateOf(false)
        var fold by mutableStateOf(JourneyFold(FoldPosture.TABLETOP, hinge))
        compose.setContent { JourneyTestContent { if (nearby) NearbyScreen(sample.nearby, sharing = true, fold = fold) else TripPlanScreen(sample.plan, initialCard = "c2", fold = fold) } }
        fun separated(below: String) {
            assertTrue(compose.onNodeWithTag("trip-map").fetchSemanticsNode().boundsInWindow.bottom <= hinge.top)
            assertTrue(compose.onNodeWithTag(below).fetchSemanticsNode().boundsInWindow.top >= hinge.bottom)
            val buttons = compose.onAllNodes(hasClickAction()).fetchSemanticsNodes().map { it.boundsInWindow }.filter { it.height > 0 && it.width > 0 }
            assertTrue(buttons.isNotEmpty() && buttons.none { it.top < hinge.bottom && it.bottom > hinge.top })
        }
        separated(below = "plan-list")
        compose.onNodeWithTag("card-view").assertIsDisplayed()

        // 다시 펼쳐도 고른 카드가 남는다.
        fold = JourneyFold()
        compose.onNodeWithTag("card-view").assertIsDisplayed()

        fold = JourneyFold(FoldPosture.TABLETOP, hinge)
        nearby = true
        separated(below = "departure")
    }

    @Test
    fun `일정의 메뉴에서 앨범과 공유 링크와 원본 내려받기를 연다`() {
        val calls = mutableListOf<String>()
        val media = mutableStateOf<TripMedia?>(null)
        compose.setContent { JourneyTestContent { TripPlanScreen(sample.plan, media = media.value) } }
        compose.onNodeWithTag("plan-more").assertDoesNotExist()
        media.value = TripMedia({ calls += "albums $it" }, { id, title -> calls += "share $id $title" }, { calls += "download $it" })
        for (item in listOf("plan-albums", "plan-share", "plan-download")) {
            compose.onNodeWithTag("plan-more").performClick()
            compose.onNodeWithTag(item).performClick()
            compose.onNodeWithTag(item).assertDoesNotExist()
        }
        assertEquals(listOf("albums t1", "share t1 ${sample.trip.title}", "download t1"), calls)
    }

    @Test
    @Config(qualifiers = Devices.FOLDED_JA)
    fun `일본어 글자를 200퍼센트로 키워도 일정의 메뉴가 잘리지 않는다`() {
        RuntimeEnvironment.setFontScale(2f)
        val media = TripMedia({}, { _, _ -> }, {})
        compose.setContent { JourneyTestContent(2f) { TripPlanScreen(Sample(ja = true).plan, media = media) } }
        compose.onNodeWithTag("plan-more").performClick()
        compose.onNodeWithText("オリジナルをダウンロード").assertIsDisplayed()
        compose.assertNoClippedText()
    }

    @Test
    fun `임시 번호로 연 카드를 전송된 뒤에도 찾는다`() {
        compose.setContent { JourneyTestContent { TripPlanScreen(sample.plan.copy(aliases = mapOf("temp" to "c2")), initialCard = "temp") } }
        compose.onNodeWithTag("card-view").assertIsDisplayed()
    }

    @Test
    fun `카드를 고친 뒤 저장하면 처음 값과 고친 값을 함께 넘긴다`() {
        val titles = mutableListOf<Pair<String, String>>()
        val actions = PlanActions(onSave = { id, before, form, _, _ -> titles += before.title to form.title; id.orEmpty() })
        compose.setContent { JourneyTestContent { TripPlanScreen(sample.plan, initialCard = "c3", actions = actions) } }
        compose.onNodeWithTag("card-edit").performScrollTo().performClick()
        compose.onNodeWithTag("card-title").performScrollTo().performTextInput("야경 ")
        compose.onNodeWithTag("card-save").performClick()
        assertEquals(listOf("전망대"), titles.map { it.first })
        assertEquals(true, titles.single().second.contains("야경"))
    }

    @Test
    fun `충돌한 칸의 두 값을 나란히 보여 주고 고른 쪽을 넘긴다`() {
        val chosen = mutableListOf<Boolean>()
        val actions = ProblemActions(onChoose = { _, mine -> chosen += mine })
        compose.setContent { JourneyTestContent { TripsScreen(sample.trips, today = TODAY, problemActions = actions) } }
        compose.onNodeWithText("확인할 변경 1건").performClick()
        compose.onNodeWithText("AB12").assertIsDisplayed()
        compose.onNodeWithText("ZX98").assertIsDisplayed()
        compose.onNodeWithTag("use-latest").performClick()
        compose.onNodeWithTag("keep-mine").performClick()
        assertEquals(listOf(false, true), chosen)
    }

    @Test
    fun `남은 분과 출발 시각과 승강장을 보여 준다`() {
        compose.setContent { JourneyTestContent { NearbyScreen(sample.nearby) } }
        compose.onNodeWithText("15분 뒤 출발").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("08:40 출발 · 승강장 3").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `위치 권한이 없으면 허용을 안내하고 공유를 켤 수 없다`() {
        var asked = 0
        var shared = 0
        val state = sample.nearby.copy(allowed = false, precise = false, location = null, nearby = emptyList())
        compose.setContent { JourneyTestContent { NearbyScreen(state, onAllow = { asked++ }, onSharingChange = { shared++ }) } }
        compose.onNodeWithText("권한 허용").performScrollTo().performClick()
        compose.onNodeWithTag("share").performScrollTo().performClick()
        compose.onNodeWithText("현재 위치를 확인하지 못했습니다").performScrollTo().assertIsDisplayed()
        assertEquals(1 to 0, asked to shared)
    }

    @Test
    fun `준비물을 추가하고 체크한다`() {
        val events = mutableListOf<String>()
        compose.setContent {
            JourneyTestContent {
                ChecklistScreen(sample.checklist, onAdd = { title, group -> events += "$title/${group.value}" }, onCheck = { item, on -> events += "${item.id}=$on" })
            }
        }
        compose.onNodeWithTag("checklist-title").performTextInput("우산")
        compose.onNodeWithText("추가").performScrollTo().performClick()
        compose.onNodeWithText("충전기").performScrollTo().performClick()
        assertEquals(listOf("우산/packing", "k2=true"), events)
    }

    @Test
    fun `금액 숨김을 켜면 지출의 합계와 금액을 가린다`() {
        compose.setContent {
            JourneyTestContent { CompositionLocalProvider(LocalAmountsHidden provides true) { TripExpensesScreen(sample.expenses) } }
        }
        compose.onAllNodesWithText("5,500", substring = true).assertCountEquals(0)
        compose.onAllNodesWithText("3,400", substring = true).assertCountEquals(0)
        compose.onNodeWithTag("trip-expenses").performScrollToNode(hasTestTag("expense-e1"))
        compose.onNodeWithText("골목 식당").assertIsDisplayed()
    }

    @Test
    fun `지출 입력과 거래 상세를 연다`() {
        val opened = mutableListOf<String>()
        compose.setContent { JourneyTestContent { TripExpensesScreen(sample.expenses, onAdd = { opened += "new" }, onOpen = { opened += it }) } }
        compose.onNodeWithTag("expense-add").performClick()
        compose.onNodeWithTag("trip-expenses").performScrollToNode(hasTestTag("expense-e2"))
        compose.onNodeWithTag("expense-e2").performClick()
        assertEquals(listOf("new", "e2"), opened)
    }

    @Test
    fun `달력의 막대를 누르면 그 여행을 연다`() {
        val opened = mutableListOf<String>()
        compose.setContent { JourneyTestContent { CalendarScreen(sample.calendar, today = TODAY, onOpen = { opened += it }) } }
        compose.onNodeWithTag("bar-t1").performClick()
        compose.onNodeWithContentDescription("다음 달").performClick()
        compose.onNodeWithText("이 달에는 여행이 없습니다").performScrollTo().assertIsDisplayed()
        assertEquals(listOf("t1"), opened)
    }
}
