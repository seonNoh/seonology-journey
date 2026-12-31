package com.seonology.journey.core.testing

import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.SemanticsNodeInteractionsProvider
import androidx.compose.ui.text.TextLayoutResult
import com.github.takahirom.roborazzi.RoborazziOptions
import com.github.takahirom.roborazzi.captureRoboImage
import org.junit.Assert.assertEquals

/** `src/test/screenshots/[name].png`와 비교한다. 여러 조합을 저장소에 두므로 가로와 세로를 절반으로 줄인다. */
fun SemanticsNodeInteraction.captureScreen(name: String) = captureRoboImage(
    "src/test/screenshots/$name.png",
    RoborazziOptions(recordOptions = RoborazziOptions.RecordOptions(resizeScale = 0.5)),
)

/** 화면에 있는 글자가 잘리거나 말줄임으로 끝나지 않았는지 확인한다. 글자 200% 시험에 쓴다. */
fun SemanticsNodeInteractionsProvider.assertNoClippedText() {
    val clipped = onAllNodes(SemanticsMatcher.keyIsDefined(SemanticsActions.GetTextLayoutResult), useUnmergedTree = true)
        .fetchSemanticsNodes()
        .filter { node ->
            val layouts = mutableListOf<TextLayoutResult>()
            val _ = node.config[SemanticsActions.GetTextLayoutResult].action?.invoke(layouts)
            layouts.any(TextLayoutResult::clipped)
        }
        .map { node -> node.config.getOrNull(SemanticsProperties.Text)?.joinToString { it.text }.orEmpty() }
    assertEquals("잘린 글자", emptyList<String>(), clipped)
}

/**
 * `hasVisualOverflow`는 자리보다 짧은 글자도 잘린 것으로 본다. 시맨틱스가 돌려주는 문단은 배치할 수 있는 최대 폭으로 다시 계산되기 때문이다.
 * 그래서 높이가 넘쳤는지와, 줄마다 말줄임으로 끝났는지와 실제 글자의 폭이 자리보다 넓은지를 본다.
 * 가로로 스크롤하는 자리는 폭에 제한이 없어 옆이 잘리지 않는다. 가운데로 정렬한 글자의 좌표가 10억을 넘어 폭을 정확하게 계산할 수도 없으므로 비교하지 않는다.
 */
private fun TextLayoutResult.clipped(): Boolean =
    didOverflowHeight || (0 until lineCount).any {
        isLineEllipsized(it) || layoutInput.constraints.hasBoundedWidth && getLineRight(it) - getLineLeft(it) > size.width + 1
    }
