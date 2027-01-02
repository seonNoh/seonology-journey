package com.seonology.journey.feature.media

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.FoldCase
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertHingeIsClear
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.media.album.AlbumActions
import com.seonology.journey.feature.media.album.AlbumScreen
import com.seonology.journey.feature.media.album.AlbumState
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 반쯤 접은 화면의 크게 보기와 앨범. 접히는 부분에는 버튼이 없어야 한다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class FoldScreenshotTest(private val case: FoldCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(case)

    @get:Rule(order = 1)
    val drain = DrainRule()

    @get:Rule(order = 2)
    val compose = createComposeRule()

    private fun say(korean: String, japanese: String) = if (case.japanese) japanese else korean

    private fun shoot(name: String, tag: String, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(content = content) }
        assertTrue(compose.settle { compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty() })
        compose.onRoot().captureScreen("$name-$case")
        compose.assertNoClippedText()
        compose.assertHingeIsClear(case.fold)
    }

    @Test
    fun viewer() = shoot("viewer", "viewer-favorite") { SampleViewer(case.fold, case.japanese) }

    /** 세워서 접으면 앨범은 펼친 화면과 같은 배치를 쓴다. */
    @Test
    fun album() {
        assumeTrue(case.posture == FoldPosture.BOOK)
        val items = List(8) { photo("p$it", type = if (it == 2) MediaType.VIDEO else MediaType.PHOTO, caption = say("눈 덮인 강과 다리", "雪に覆われた川と橋")) }
        val state = AlbumState(
            false, id = "album", title = say("겨울 여행 모음", "冬の旅行アルバム"), tripTitle = say("겨울 여행", "冬の旅行"), cover = items[0], items = items,
        )
        shoot("album", "album") { AlbumScreen(state, AlbumActions(), case.fold) }
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases(): List<Array<Any>> = FoldCase.ALL.map { arrayOf<Any>(it) }
    }
}
