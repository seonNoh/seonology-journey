package com.seonology.journey.feature.media

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.Scene
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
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
    val compose = createComposeRule()

    private fun say(korean: String, japanese: String) = if (device.japanese) japanese else korean

    private fun shoot(name: String, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(device.fontScale, content) }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    private val library = GalleryLibrary(
        trips = listOf(trip("t1", title = say("겨울 여행", "冬の旅行"))), days = listOf(day("d1", 1), day("d2", 2)),
        media = List(7) { photo("a$it", day = "d1", favorite = it == 1, type = if (it == 2) MediaType.VIDEO else MediaType.PHOTO) } +
            List(4) { photo("b$it", day = "d2", at = "2027-01-11T01:00:00Z") },
    )

    private fun state(filter: GalleryFilter, uploads: UploadSummary = UploadSummary(), notice: GalleryNotice? = null, empty: Boolean = false) = GalleryState(
        filter = filter, uploads = uploads, loading = false, notice = notice,
        sections = if (empty) emptyList() else GallerySections.build(library, filter, null),
    )

    @Composable
    private fun Gallery(state: GalleryState) =
        GalleryScreen(state, onFilter = {}, onOpen = {}, onAdd = {}, onRetryUploads = {}, onReload = {})

    @Test
    fun gallery() = shoot("gallery") { Gallery(state(GalleryFilter(), UploadSummary(waiting = 3, failed = 1))) }

    @Test
    fun search() = shoot("gallery-search") {
        Gallery(state(GalleryFilter(axis = GalleryAxis.THEME, query = say("눈", "雪")), notice = GalleryNotice.SEARCH_OFFLINE, empty = true))
    }

    @Test
    fun viewer() = shoot("viewer") {
        val item = photo(
            "a", place = say("강변 공원", "川辺の公園"), scene = Scene.SCENERY, caption = say("눈 덮인 강과 다리", "雪に覆われた川と橋"),
            tags = listOf(say("눈", "雪"), say("다리", "橋")), favorite = true, type = MediaType.VIDEO,
        )
        MediaViewer(listOf(item), 0, onClose = {}, onFavorite = {}, onDelete = {}, onPlay = {})
    }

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
