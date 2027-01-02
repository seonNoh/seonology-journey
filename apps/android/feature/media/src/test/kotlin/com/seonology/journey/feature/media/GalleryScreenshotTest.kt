package com.seonology.journey.feature.media

import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.runtime.Composable
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.Scene
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.media.player.MediaLinks
import com.seonology.journey.feature.media.player.Playback
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 갤러리, 크게 보기, 촬영 화면을 모든 조합으로 찍는다. 그림 파일은 받지 않으므로 사진 자리에는 아이콘이 나온다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class GalleryScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val drain = DrainRule()

    @get:Rule(order = 2)
    val compose = createComposeRule()

    private fun say(korean: String, japanese: String) = if (device.japanese) japanese else korean

    /** [tag]가 나온 뒤에 찍는다. 사진 목록은 다른 스레드를 거쳐 들어온다. */
    private fun shoot(name: String, tag: String? = null, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(device.fontScale, content) }
        if (tag != null) assertTrue(compose.settle { compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty() })
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    private val library = GalleryLibrary(trips = listOf(trip("t1", title = say("겨울 여행", "冬の旅行"))), days = listOf(day("d1", 1), day("d2", 2)))
    private val media = List(4) { photo("b$it", day = "d2", at = "2027-01-11T01:00:00Z") } +
        List(7) { photo("a$it", day = "d1", favorite = it == 1, type = if (it == 2) MediaType.VIDEO else MediaType.PHOTO).copy(durationMs = 65_000) }

    @Composable
    private fun Gallery(state: GalleryState, items: List<MediaItem>) = GalleryScreen(
        state.copy(loading = false), entries(library, state.filter, items), onFilter = {}, onOpen = {}, onAdd = {}, onRetryUploads = {}, onReload = {},
        links = listOf(AlbumsKey(), MediaMapKey(), CleanupKey()), actions = MediaActions({}, {}, {}),
    )

    @Test
    fun gallery() = shoot("gallery", "photo") { Gallery(GalleryState(uploads = UploadSummary(waiting = 3, failed = 1)), media) }

    @Test
    fun select() = shoot("gallery-select", "photo") { Gallery(GalleryState(selected = setOf("b1", "a1", "a2")), media) }

    @Test
    fun search() = shoot("gallery-search", "gallery-empty") {
        Gallery(GalleryState(filter = GalleryFilter(axis = GalleryAxis.THEME, query = say("눈", "雪")), notice = GalleryNotice.SEARCH_OFFLINE), emptyList())
    }

    @Test
    fun viewer() = shoot("viewer", "viewer-favorite") {
        SampleViewer(JourneyFold(), device.japanese)
    }

    /** 세워서 접은 화면. 위는 동영상, 아래는 조작이다. */
    @Test
    fun tabletop() = shoot("viewer-tabletop", "viewer-favorite") { SampleViewer(JourneyFold(FoldPosture.TABLETOP), device.japanese) }

    @Test
    fun camera() = shoot("camera") {
        CaptureScreen(
            CaptureState(granted = false, target = CaptureTarget("t1", say("겨울 여행", "冬の旅行")), taken = 2), onShutter = {}, onAllow = {}, onClose = {},
        )
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}

/** 동영상 하나를 보는 크게 보기 */
@Composable
internal fun SampleViewer(fold: JourneyFold, japanese: Boolean) {
    fun say(korean: String, ja: String) = if (japanese) ja else korean
    val item = photo(
        "a", place = say("강변 공원", "川辺の公園"), scene = Scene.SCENERY, caption = say("눈 덮인 강과 다리", "雪に覆われた川と橋"),
        tags = listOf(say("눈", "雪"), say("다리", "橋")), favorite = true, type = MediaType.VIDEO,
    ).copy(durationMs = 65_000, widthPx = 1_920, heightPx = 1_080, byteSize = 48_000_000, originalState = OriginalState.PENDING)
    val photos = pages(listOf(item))
    if (photos.itemCount == 0) return
    MediaViewer(
        photos, rememberPagerState { photos.itemCount }, links = MediaLinks("p1", listOf("x1")), fold = fold, actions = MediaActions({}, {}, {}),
        playback = Playback("a", Playback.Status.PAUSED, 12_000, 65_000),
    )
}
