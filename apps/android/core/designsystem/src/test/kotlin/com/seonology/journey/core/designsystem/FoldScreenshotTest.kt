package com.seonology.journey.core.designsystem

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.FoldCase
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertHingeIsClear
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 반쯤 접은 화면의 두 배치를 [FoldCase.ALL]로 찍는다. 자료는 모두 지어낸 값이다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class FoldScreenshotTest(private val case: FoldCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(case)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private fun say(korean: String, japanese: String) = if (case.japanese) japanese else korean

    @Test
    fun panes() {
        compose.setContent {
            JourneyTestContent {
                if (case.posture == FoldPosture.BOOK) BookPanes(case.fold, { Album() }, { Picture() }) else TabletopPanes(case.fold, { Picture() }, { Controls() })
            }
        }
        compose.onRoot().captureScreen("fold-$case")
        compose.assertNoClippedText()
        compose.assertHingeIsClear(case.fold)
    }

    /** 사진 대신 칸을 가득 채운 바탕 */
    @Composable
    private fun Picture() = Box(Modifier.fillMaxSize().background(JourneyTheme.colors.bgWeak), contentAlignment = Alignment.Center) {
        JourneyIcon(JourneyIcons.Image, contentDescription = null, tint = JourneyTheme.colors.iconSoft)
    }

    @Composable
    private fun Album() = Column(Modifier.fillMaxSize().padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        SectionHeader(say("겨울 온천 여행", "冬の温泉旅行"), actionLabel = say("모두 보기", "すべて見る"), onAction = {})
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            ListRow(say("첫째 날", "1日目"), subtitle = say("사진 12장", "写真12枚"), icon = JourneyIcons.Image, selected = true, onClick = {})
            ListRow(say("둘째 날", "2日目"), subtitle = say("사진 8장", "写真8枚"), icon = JourneyIcons.Image, onClick = {})
        }
    }

    @Composable
    private fun Controls() = Column(Modifier.fillMaxSize().padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        SectionHeader(say("둘째 날 아침", "2日目の朝"))
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            JourneyButton(stringResource(R.string.action_save), onClick = {})
            JourneyButton(stringResource(R.string.action_delete), onClick = {}, style = JourneyButtonStyle.Danger)
        }
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases(): List<Array<Any>> = FoldCase.ALL.map { arrayOf<Any>(it) }
    }
}
