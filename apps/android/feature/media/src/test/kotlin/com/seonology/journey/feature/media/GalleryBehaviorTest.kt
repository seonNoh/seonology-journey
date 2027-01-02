package com.seonology.journey.feature.media

import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.pinch
import androidx.compose.ui.unit.width
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.core.database.MediaDate
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.media.player.MediaLinks
import com.seonology.journey.feature.media.player.Playback
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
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
class GalleryBehaviorTest {
    @get:Rule(order = 0)
    val drain = DrainRule()

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val library = GalleryLibrary(trips = listOf(trip("t1")), days = listOf(day("d1", 1)), single = true)
    private val media = listOf(
        photo("a", day = "d1", caption = "강"), photo("b", day = "d1", caption = "산", type = MediaType.VIDEO).copy(durationMs = 65_000),
    )
    private var state by mutableStateOf(GalleryState(single = true, loading = false))
    private var retried = 0
    private val opened = mutableListOf<GalleryEntry.Photo>()
    private val visible = mutableListOf<List<String>>()
    private val acted = mutableListOf<String>()

    private fun show(items: List<MediaItem> = media, actions: MediaActions = MediaActions()) = compose.setContent {
        JourneyTestContent {
            GalleryScreen(
                state, entries(library, state.filter, items), { state = state.copy(filter = it(state.filter)) }, { opened += it }, onAdd = {},
                onRetryUploads = { retried++ }, onReload = {}, actions = actions, onTrash = { acted += "trash" },
                onSelect = { state = state.copy(selected = state.selected.let { now -> if (it.key in now) now - it.key else now + it.key }) },
                onClearSelection = { state = state.copy(selected = emptySet()) }, onVisible = { visible += it.map(MediaItem::id) },
            )
        }
    }.also { ready(hasContentDescription(items.first().aiCaption!!, substring = true)) }

    /** 목록은 다른 스레드를 거쳐 들어오므로 첫 사진이나 버튼이 나올 때까지 기다린다. */
    private fun ready(matcher: SemanticsMatcher) = assertTrue(compose.settle { compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty() })

    private fun tile(text: String) = compose.onNodeWithContentDescription(text)

    @Test
    fun `여행 하나를 볼 때는 범위를 묻지 않고 사진을 누르면 연다`() {
        show()
        compose.onNodeWithText("아카이브").assertDoesNotExist()
        compose.onNodeWithText("1일차 · 1.10").assertIsDisplayed()
        compose.onNodeWithText("1:05", useUnmergedTree = true).assertIsDisplayed()
        tile("동영상, 산, 10:00").performClick()
        assertEquals(listOf("b"), opened.map { it.item.id })
    }

    @Test
    fun `자판의 검색을 눌러야 찾고 지우면 모두 보인다`() {
        show()
        compose.onNodeWithText("AI 테마").performClick()
        compose.onNodeWithTag("gallery-search").performTextInput(" 산 ")
        assertNull(state.filter.query)
        compose.onNodeWithTag("gallery-search").performImeAction()
        assertEquals("산", state.filter.query)
        compose.onNodeWithContentDescription("지우기").performClick()
        assertNull(state.filter.query)
    }

    @Test
    fun `실패한 파일이 있을 때만 다시 시도한다`() {
        state = state.copy(uploads = UploadSummary(waiting = 2, failed = 1))
        show()
        compose.onNodeWithText("올리기 대기 2건").assertIsDisplayed()
        compose.onNodeWithTag("upload-retry").performClick()
        assertEquals(1, retried)
    }

    @Test
    fun `길게 눌러 고르고 이어서 누르면 더 고른다`() {
        show(actions = MediaActions(addToAlbum = { acted += "album $it" }, download = { acted += "download $it" }))
        compose.onNodeWithTag("selection").assertDoesNotExist()
        tile("사진, 강, 10:00").performTouchInput { longClick() }
        tile("사진, 강, 10:00").assertIsSelected()
        tile("동영상, 산, 10:00").performClick()
        assertTrue(opened.isEmpty())
        compose.onNodeWithText("2장 선택").assertIsDisplayed()
        compose.onNodeWithTag("media-share").assertDoesNotExist() // 연결하지 않은 동작은 버튼도 없다
        compose.onNodeWithTag("media-album").performClick()
        compose.onNodeWithTag("media-download").performClick()
        compose.onNodeWithTag("selection-trash").performClick()
        assertEquals(listOf("album [a, b]", "download [a, b]", "trash"), acted)
        tile("사진, 강, 10:00").performClick()
        compose.onNodeWithText("1장 선택").assertIsDisplayed()
        compose.onNodeWithTag("selection-close").performClick()
        compose.onNodeWithTag("selection").assertDoesNotExist()
        tile("사진, 강, 10:00").performClick()
        assertEquals(listOf("a"), opened.map { it.item.id })
    }

    @Test
    fun `두 손가락으로 열 수를 바꾸고 사진은 눌리지 않는다`() {
        show()
        fun width() = tile("사진, 강, 10:00").getBoundsInRoot().width.value
        fun pinch(from: Float, to: Float) = compose.onNodeWithTag("gallery").performTouchInput {
            pinch(center - Offset(from, 0f), center - Offset(to, 0f), center + Offset(from, 0f), center + Offset(to, 0f))
        }
        val three = width()
        pinch(100f, 160f)
        val two = width()
        assertTrue("$three -> $two", two > three * 1.4f)
        pinch(300f, 80f)
        assertTrue("$two -> ${width()}", width() < three)
        assertTrue(opened.isEmpty() && state.selected.isEmpty())
    }

    @Test
    fun `빠른 스크롤은 사진이 많을 때만 나오고 그 날짜로 뛴다`() {
        val many = List(400) { n -> photo("p%03d".format(n), caption = "n$n", at = if (n < 200) "2027-01-11T01:00:00Z" else "2027-01-10T01:00:00Z") }
        state = state.copy(dates = listOf(MediaDate("2027-01-11", 200), MediaDate("2027-01-10", 200)))
        show(many)
        compose.mainClock.autoAdvance = false
        compose.onNodeWithTag("gallery").performTouchInput {
            down(center)
            repeat(5) { moveBy(Offset(0f, -60f)) }
        }
        compose.mainClock.advanceTimeBy(100)
        compose.onNodeWithTag("fast-scroll").performSemanticsAction(SemanticsActions.SetProgress) { it(0.9f) }
        compose.onNodeWithTag("gallery").performTouchInput { up() }
        compose.mainClock.advanceTimeBy(500)
        compose.onNodeWithTag("fast-scroll").assert(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, "1.10"))
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(1_000)
        compose.waitForIdle()
        assertTrue("${visible.last()}", visible.last().all { it.removePrefix("p").toInt() > 300 })
        assertTrue(visible.last().size < 60) // 화면에 보이는 사진만 알린다
    }

    @Test
    fun `검색 결과는 제목 없이 받은 순서대로 보이고 맞은 장면부터 연다`() {
        val found = listOf(photo("z", caption = "셋째", at = "2027-01-12T01:00:00Z"), media[1], media[0])
        compose.setContent {
            JourneyTestContent {
                GalleryScreen(
                    state.copy(filter = GalleryFilter(axis = GalleryAxis.THEME, query = "산")), pages(found.map { GalleryEntry.Photo(it, matchMs = 12_000L.takeIf { _ -> it.isVideo }) }),
                    {}, { opened += it }, {}, {}, {},
                )
            }
        }
        ready(hasContentDescription("셋째", substring = true))
        val lefts = listOf("사진, 셋째, 10:00", "동영상, 산, 10:00", "사진, 강, 10:00").map { tile(it).getBoundsInRoot().left }
        assertEquals(lefts.sorted(), lefts)
        compose.onNodeWithText("1일차", substring = true).assertDoesNotExist()
        compose.onNodeWithText("0:12", useUnmergedTree = true).assertIsDisplayed()
        tile("동영상, 산, 10:00").performClick()
        assertEquals(12_000L, opened.single().matchMs)
    }

    private val events = ViewerEvents(
        toggle = { acted += "toggle ${it.id}" }, seek = { item, ms -> acted += "seek ${item.id} $ms" }, openPlace = { acted += "place $it" },
        openTransaction = { acted += "transaction $it" },
    )

    @Composable
    private fun Viewer(
        items: List<MediaItem>, start: Int = 0, links: MediaLinks = MediaLinks(), playback: Playback = Playback(), fold: JourneyFold = JourneyFold(),
        actions: MediaActions = MediaActions(),
    ) = JourneyTestContent {
        val photos = pages(items)
        if (photos.itemCount > 0) {
            val pager = rememberPagerState(start) { photos.itemCount }
            MediaViewer(photos, pager, links = links, playback = playback, fold = fold, actions = actions, on = events)
        }
    }

    @Test
    fun `크게 보기에서 사진은 확대한다`() {
        compose.setContent { Viewer(media) }
        ready(hasTestTag("viewer-favorite"))
        compose.onNodeWithTag("viewer-play").assertDoesNotExist()
        compose.onNodeWithTag("viewer-zoom").performScrollTo().performClick()
        compose.onNodeWithContentDescription("원래 크기로").assertIsDisplayed()
    }

    @Test
    fun `크게 보기에서 동영상은 앱 안에서 재생한다`() {
        var playback by mutableStateOf(Playback())
        compose.setContent { Viewer(media, start = 1, playback = playback) }
        ready(hasTestTag("viewer-favorite"))
        compose.onNodeWithText("0:00 / 1:05").assertIsDisplayed()
        compose.onNodeWithTag("viewer-play").performClick()
        playback = Playback("b", Playback.Status.PLAYING, 12_000, 65_000)
        compose.onNodeWithTag("viewer-play").assertDoesNotExist()
        compose.onNodeWithText("0:12 / 1:05").assertIsDisplayed()
        compose.onNodeWithContentDescription("일시정지").performClick()
        compose.onNodeWithTag("video-position").performSemanticsAction(SemanticsActions.SetProgress) { it(30_000f) }
        assertEquals(listOf("toggle b", "toggle b", "seek b 30000"), acted)
        playback = playback.copy(status = Playback.Status.FAILED)
        compose.onNodeWithTag("video-failed").assertIsDisplayed()
        compose.onNodeWithTag("viewer-play").assertIsDisplayed()
        compose.onNodeWithTag("viewer-zoom").assertDoesNotExist()
    }

    @Test
    fun `연결된 방문과 지출로 이동하고 금액은 적지 않는다`() {
        compose.setContent { Viewer(media, links = MediaLinks("p1", listOf("x1", "x2"))) }
        ready(hasTestTag("viewer-favorite"))
        compose.onNodeWithTag("viewer-place").performScrollTo().performClick()
        compose.onNodeWithText("연결된 지출 2").performScrollTo().performClick()
        assertEquals(listOf("place p1", "transaction x2"), acted)
        for (sign in listOf("¥", "₩", "円", "원 ")) assertEquals(0, compose.onAllNodesWithText(sign, substring = true).fetchSemanticsNodes().size)
    }

    @Test
    fun `원본이 없으면 내려받을 수 없고 상태를 알린다`() {
        val actions = MediaActions(share = { acted += "share $it" }, download = { acted += "download $it" })
        var item by mutableStateOf(media[0]) // 서버가 상태를 보내지 않으면 저장된 것으로 본다
        compose.setContent { Viewer(listOf(item), actions = actions) }
        ready(hasTestTag("viewer-favorite"))
        compose.onNodeWithTag("media-download").performScrollTo().performClick()
        compose.onNodeWithTag("media-share").performClick()
        assertEquals(listOf("download [a]", "share [a]"), acted)
        item = item.copy(originalState = OriginalState.SKIPPED)
        compose.onNodeWithText("재생용 파일만 보관").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("media-download").assertIsNotEnabled()
    }

    @Test
    fun `접고 펼쳐도 보던 사진이 그대로이고 세우면 조작이 아래에 온다`() {
        var fold by mutableStateOf(JourneyFold())
        compose.setContent { Viewer(media, start = 1, fold = fold) }
        ready(hasTestTag("viewer-favorite"))
        for (posture in listOf(FoldPosture.TABLETOP, FoldPosture.BOOK, FoldPosture.FLAT)) {
            fold = JourneyFold(posture)
            compose.onNodeWithTag("video-toggle").assertIsDisplayed() // 둘째 장인 동영상
            val picture = compose.onNodeWithTag("viewer-pager").getBoundsInRoot()
            val control = compose.onNodeWithTag("video-toggle").getBoundsInRoot()
            if (posture == FoldPosture.BOOK) assertTrue(control.left >= picture.right) else assertTrue(control.top >= picture.bottom)
        }
    }

    @Test
    fun `권한이나 여행이 없으면 찍을 수 없다`() {
        var state by mutableStateOf(CaptureState(granted = false, target = CaptureTarget("t1")))
        val shots = mutableListOf<String>()
        compose.setContent { JourneyTestContent { CaptureScreen(state, onShutter = { shots += it }, onAllow = {}, onClose = {}) } }
        compose.onNodeWithTag("camera-shutter").assertIsNotEnabled()
        compose.onNodeWithText("권한 허용").assertIsDisplayed()
        state = state.copy(blocked = true)
        compose.onNodeWithText("설정 열기").assertIsDisplayed()
        state = CaptureState(granted = true, target = CaptureTarget(null))
        compose.onNodeWithTag("camera-shutter").assertIsNotEnabled()
        compose.onNodeWithText("먼저 여행을 만들어 주세요").assertIsDisplayed()
        state = CaptureState(granted = true, target = CaptureTarget("t1"))
        repeat(2) { compose.onNodeWithTag("camera-shutter").performClick() }
        assertEquals(listOf("t1", "t1"), shots)
    }
}
