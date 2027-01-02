package com.seonology.journey.feature.media

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onChildren
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.media.album.AlbumActions
import com.seonology.journey.feature.media.album.AlbumDraft
import com.seonology.journey.feature.media.album.AlbumScreen
import com.seonology.journey.feature.media.album.AlbumState
import com.seonology.journey.feature.media.album.AlbumTile
import com.seonology.journey.feature.media.album.AlbumsScreen
import com.seonology.journey.feature.media.album.AlbumsState
import com.seonology.journey.feature.media.cleanup.CleanupState
import com.seonology.journey.feature.media.cleanup.OrganizeSamples
import com.seonology.journey.feature.media.cleanup.PendingGroup
import com.seonology.journey.feature.media.cleanup.PendingScreen
import com.seonology.journey.feature.media.cleanup.PendingState
import com.seonology.journey.feature.media.cleanup.group
import com.seonology.journey.feature.media.cleanup.key
import com.seonology.journey.feature.media.cleanup.upload
import com.seonology.journey.feature.media.map.MediaMapScreen
import com.seonology.journey.feature.media.share.ShareLinksScreen
import com.seonology.journey.feature.media.share.ShareState
import com.seonology.journey.feature.media.uploads.DeviceConditions
import com.seonology.journey.feature.media.uploads.UploadRows
import com.seonology.journey.feature.media.uploads.UploadSpeed
import com.seonology.journey.feature.media.uploads.UploadsState
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Instant

/** 접은 화면에서는 떠 있는 메뉴가 화면의 아래를 가린다. 목록의 끝과 아래에 붙은 버튼은 그 위에 놓여야 한다. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class FloatingSpaceTest {
    @get:Rule
    val compose = createComposeRule()

    private val menu = 160.dp
    private var space by mutableStateOf(0.dp)
    private val limit get() = compose.onRoot().fetchSemanticsNode().boundsInWindow.bottom - with(Density(2.625f)) { menu.toPx() }

    private fun show(content: @Composable () -> Unit) = compose.setContent {
        JourneyTestContent { CompositionLocalProvider(LocalFloatingSpace provides space) { content() } }
    }

    private fun listEnd(): Float {
        val list = compose.onNode(hasScrollToIndexAction())
        repeat(15) { list.performTouchInput { swipeUp() } }
        return list.onChildren().fetchSemanticsNodes().maxOf { it.boundsInWindow.bottom }
    }

    /** 메뉴가 없을 때는 화면 끝까지 쓰고, 있으면 그 위에서 끝나는지 본다. */
    private fun listStaysAboveMenu(content: @Composable () -> Unit) {
        show(content)
        assertTrue("목록이 짧아 확인할 수 없음", listEnd() > limit)
        space = menu
        assertTrue("목록의 끝이 메뉴에 가려짐", listEnd() <= limit + 1)
    }

    private fun buttonStaysAboveMenu(tag: String, content: @Composable () -> Unit) {
        fun bottom() = compose.onNodeWithTag(tag).fetchSemanticsNode().boundsInWindow.bottom
        show(content)
        assertTrue(bottom() > limit)
        space = menu
        assertTrue("버튼이 메뉴에 가려짐", bottom() <= limit + 1)
    }

    private val photos = List(90) { photo("p$it") }
    private val album = AlbumState(false, id = "album", title = "겨울 여행 모음", cover = photos[0], items = photos)

    @Test
    fun `앨범 목록`() = listStaysAboveMenu { AlbumsScreen(AlbumsState(false, tiles = List(20) { AlbumTile("a$it", "앨범 $it", it, null) }), {}, { _, _ -> }, {}, {}) }

    @Test
    fun `앨범의 사진`() = listStaysAboveMenu { AlbumScreen(album, AlbumActions(), JourneyFold()) }

    @Test
    fun `앨범을 편집하는 버튼`() = buttonStaysAboveMenu("edit-bar") {
        AlbumScreen(album.copy(draft = AlbumDraft(photos.map { it.id }, selected = setOf("p1"))), AlbumActions(), JourneyFold())
    }

    @Test
    fun `공유 링크`() = listStaysAboveMenu {
        val links = List(20) {
            ShareLink(
                "l$it", ShareLink.Kind.TRIP, "여행 $it", includePlan = false, allowOriginal = false, expiresAt = "2027-01-19T00:00:00Z", viewCount = 0,
                createdAt = "2027-01-01T00:00:00Z", tripId = "t",
            )
        }
        ShareLinksScreen(ShareState(links = links), {}, {}, {}, Instant.parse("2027-01-05T00:00:00Z"))
    }

    private val burst = group(CleanupGroup.Kind.BURST, photos, keep = listOf("p0"))

    @Test
    fun `정리할 사진`() = listStaysAboveMenu { OrganizeSamples.Cleanup(CleanupState(groups = listOf(burst), picks = mapOf(burst.key to emptySet()), loading = false)) }

    @Test
    fun `정리하는 버튼`() = buttonStaysAboveMenu("cleanup-all") { OrganizeSamples.Cleanup(CleanupState(groups = listOf(burst), loading = false)) }

    private val pending = PendingState(
        listOf(PendingGroup(null, List(60) { ScanItemRow("u$it", 1_799_550_000_000, "image/jpeg", 1, null, null, null, ScanItemRow.ASK) })), emptyList(), emptySet(), loading = false,
    )

    @Test
    fun `확인할 사진`() = listStaysAboveMenu { PendingScreen(pending, {}, {}, {}, {}, {}) }

    @Test
    fun `확인할 사진을 올리는 버튼`() = buttonStaysAboveMenu("upload") { PendingScreen(pending.copy(picked = setOf("u1")), {}, {}, {}, {}, {}) }

    @Test
    fun `올리는 중`() = listStaysAboveMenu {
        val device = DeviceConditions()
        val rows = UploadRows.build(List(30) { upload("u$it", state = UploadItem.QUEUED, name = "PXL_$it.jpg") }, device, UploadSpeed(), 0)
        OrganizeSamples.Uploads(state = UploadsState(rows, device, loading = false))
    }

    @Test
    fun `지도에서 고른 사진`() = listStaysAboveMenu {
        MediaMapScreen(OrganizeSamples.map.copy(picked = OrganizeSamples.map.picked!!.copy(items = photos)), available = true, {}, {}, {}, {}) {}
    }
}
