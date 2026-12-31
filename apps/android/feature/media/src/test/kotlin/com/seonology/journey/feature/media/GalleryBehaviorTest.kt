package com.seonology.journey.feature.media

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performTextInput
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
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
    @get:Rule
    val compose = createComposeRule()

    private val library = GalleryLibrary(
        trips = listOf(trip("t1")), days = listOf(day("d1", 1)), single = true,
        media = listOf(photo("a", day = "d1", caption = "강"), photo("b", day = "d1", caption = "산", type = MediaType.VIDEO)),
    )
    private var filter by mutableStateOf(GalleryFilter())
    private var retried = 0
    private val opened = mutableListOf<String>()

    private fun show(uploads: UploadSummary = UploadSummary()) = compose.setContent {
        JourneyTestContent {
            val state = GalleryState(single = true, filter = filter, sections = GallerySections.build(library, filter, null), uploads = uploads, loading = false)
            GalleryScreen(state, { filter = it(filter) }, { opened += it.id }, onAdd = {}, onRetryUploads = { retried++ }, onReload = {})
        }
    }

    @Test
    fun `여행 하나를 볼 때는 범위를 묻지 않고 사진을 누르면 연다`() {
        show()
        compose.onNodeWithText("아카이브").assertDoesNotExist()
        compose.onNodeWithText("1일차 · 1.10").assertIsDisplayed()
        compose.onNodeWithContentDescription("동영상, 산, 10:00").performClick()
        assertEquals(listOf("b"), opened)
    }

    @Test
    fun `자판의 검색을 눌러야 찾고 지우면 모두 보인다`() {
        show()
        compose.onNodeWithText("AI 테마").performClick()
        compose.onNodeWithTag("gallery-search").performTextInput(" 산 ")
        assertNull(filter.query)
        compose.onNodeWithTag("gallery-search").performImeAction()
        assertEquals("산", filter.query)
        compose.onNodeWithContentDescription("지우기").performClick()
        assertNull(filter.query)
    }

    @Test
    fun `실패한 파일이 있을 때만 다시 시도한다`() {
        show(UploadSummary(waiting = 2, failed = 1))
        compose.onNodeWithText("올리기 대기 2건").assertIsDisplayed()
        compose.onNodeWithTag("upload-retry").performClick()
        assertEquals(1, retried)
    }

    @Test
    fun `크게 보기에서 동영상은 재생하고 사진은 확대한다`() {
        val played = mutableListOf<String>()
        var start by mutableStateOf(0)
        compose.setContent {
            JourneyTestContent {
                androidx.compose.runtime.key(start) {
                    MediaViewer(library.media, start, onClose = {}, onFavorite = {}, onDelete = {}, onPlay = { played += it.id })
                }
            }
        }
        compose.onAllNodesWithContentDescription("확대")[0].performClick()
        compose.onNodeWithContentDescription("원래 크기로").assertIsDisplayed()
        start = 1
        compose.onNodeWithTag("viewer-play").performClick()
        assertEquals(listOf("b"), played)
        compose.onNodeWithTag("viewer-zoom").assertDoesNotExist()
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
