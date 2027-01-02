package com.seonology.journey.feature.media.album

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.media.download.DownloadBody
import com.seonology.journey.feature.media.download.DownloadPlan
import com.seonology.journey.feature.media.download.DownloadFile
import com.seonology.journey.feature.media.download.DownloadState
import com.seonology.journey.feature.media.photo
import com.seonology.journey.feature.media.share.ShareBody
import com.seonology.journey.feature.media.share.ShareLinksScreen
import com.seonology.journey.feature.media.share.ShareState
import com.seonology.journey.feature.media.share.ShareTarget
import com.seonology.journey.feature.media.share.ShareUrl
import org.junit.After
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.Instant
import java.util.TimeZone

/** 앨범, 공유 링크, 내려받기의 화면을 모든 조합으로 찍는다. 시트는 내용만 그린다. 그림 파일은 받지 않으므로 사진 자리에는 아이콘이 나온다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class AlbumScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    // 공유 링크의 종료 시각은 휴대폰의 시간대로 표시한다.
    @Before
    fun fixZone() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    private fun say(korean: String, japanese: String) = if (device.japanese) japanese else korean

    private fun shoot(name: String, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(device.fontScale, content) }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    private val items = List(8) { photo("p$it", type = if (it == 2) MediaType.VIDEO else MediaType.PHOTO, caption = say("눈 덮인 강과 다리", "雪に覆われた川と橋")) }
    private val title = say("겨울 여행 모음", "冬の旅行アルバム")
    private val state = AlbumState(false, id = "album", title = title, tripTitle = say("겨울 여행", "冬の旅行"), cover = items[0], items = items)

    @Test
    fun albums() = shoot("albums") {
        AlbumsScreen(
            AlbumsState(false, tiles = listOf(AlbumTile("a", title, 128, items[0]), AlbumTile("b", say("벚꽃", "桜"), 0, null), AlbumTile("c", say("음식", "料理"), 12, items[1]))),
            {}, { _, _ -> }, {}, {},
        )
    }

    @Test
    fun album() = shoot("album") { AlbumScreen(state, AlbumActions(), JourneyFold()) }

    @Test
    fun albumEdit() = shoot("album-edit") {
        val ids = items.map { it.id }
        AlbumScreen(
            state.copy(draft = AlbumDraft(ids, selected = setOf("p1", "p4")), problem = AlbumProblem("op", "album", AlbumProblem.Kind.CHANGED)), AlbumActions(), JourneyFold(),
        )
    }

    /** 펼친 휴대폰만 책처럼 접을 수 있다. */
    @Test
    fun albumBook() {
        assumeTrue(device.unfolded)
        shoot("album-book") { AlbumScreen(state, AlbumActions(), JourneyFold(FoldPosture.BOOK, Rect(1_100f, 0f, 1_105f, 2_362f))) }
    }

    @Test
    fun share() = shoot("share-trip") {
        Sheet { ShareBody(ShareTarget.Trip("t", say("겨울 여행", "冬の旅行")), ShareState(links = listOf(link("a"))), {}, {}, {}) }
    }

    @Test
    fun shareMade() = shoot("share-made") {
        Sheet { ShareBody(ShareTarget.Album("a", title), ShareState(links = emptyList(), made = ShareUrl("https://share.invalid/s/x")), {}, {}, {}) }
    }

    @Test
    fun shares() = shoot("shares") {
        ShareLinksScreen(
            ShareState(links = listOf(link("a"), link("b").copy(revokedAt = "2027-01-02T00:00:00Z"))), {}, {}, {}, Instant.parse("2027-01-05T00:00:00Z"),
        )
    }

    @Test
    fun download() = shoot("download") {
        val file = DownloadFile("a", "Pictures/Journey/x/", "a.jpg", "image/jpeg", 48_000_000)
        Sheet { DownloadBody(DownloadState(DownloadPlan(List(12) { file }, pending = 2, skipped = 1)), {}, {}, {}) }
    }

    private fun link(id: String) = ShareLink(
        id, ShareLink.Kind.TRIP, say("겨울 여행", "冬の旅行"), includePlan = true, allowOriginal = true, expiresAt = "2027-01-19T00:00:00Z", viewCount = 3, createdAt = "2027-01-01T00:00:00Z", tripId = "t",
    )

    @Composable
    private fun Sheet(content: @Composable () -> Unit) = Box(Modifier.padding(16.dp)) { content() }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}
