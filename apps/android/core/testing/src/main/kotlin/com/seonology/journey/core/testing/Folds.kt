package com.seonology.journey.core.testing

import androidx.compose.material3.adaptive.HingeInfo
import androidx.compose.material3.adaptive.Posture
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteractionsProvider
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.designsystem.foldOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue

/**
 * 반쯤 접은 화면의 비교 조건 하나. 그림 이름이 `book`이나 `tabletop`으로 시작하므로 [Devices.ALL]의 그림과 겹치지 않는다.
 * 접힘 센서를 흉내 내지 않고 [fold]를 화면 함수의 인자로 넘긴다.
 */
data class FoldCase(val posture: FoldPosture, val japanese: Boolean = false, val dark: Boolean = false) {
    init {
        require(posture != FoldPosture.FLAT) { "평평한 화면은 Devices.ALL로 찍는다" }
    }

    private val book = posture == FoldPosture.BOOK

    /** 세워서 접으면 펼친 화면을 옆으로 돌린 크기가 된다. */
    val qualifiers: String = listOfNotNull(
        if (japanese) "ja" else "ko",
        if (book) "w840dp-h900dp" else "w900dp-h840dp",
        if (dark) "night" else null,
        "420dpi",
    ).joinToString("-")

    /** 시스템이 알려 주는 자세. 접히는 부분은 화면의 가운데를 지난다. */
    val windowPosture: Posture = Posture(isTabletop = !book, hingeList = listOf(HingeInfo(if (book) HINGE else HINGE.turned(), isFlat = false, isVertical = book, isSeparating = true, isOccluding = false)))

    /** 화면 함수에 넘기는 값 */
    val fold: JourneyFold = foldOf(windowPosture)

    /** 그림 파일 이름에 붙인다. 예: `book-ko-light`, `tabletop-ja-dark` */
    override fun toString(): String = listOf(if (book) "book" else "tabletop", if (japanese) "ja" else "ko", if (dark) "dark" else "light").joinToString("-")

    companion object {
        /** 너비 840dp의 가운데 24dp. 420dpi이므로 1dp는 2.625px이다. 비운 자리가 그림에 보이도록 실제 휴대폰보다 넓게 잡는다. */
        private val HINGE = Rect(1071f, 0f, 1134f, 2362f)

        private fun Rect.turned() = Rect(top, left, bottom, right)

        /** 두 자세, 한국어와 일본어, 밝은 화면과 어두운 화면의 모든 조합(8가지) */
        val ALL: List<FoldCase> = buildList {
            for (posture in listOf(FoldPosture.BOOK, FoldPosture.TABLETOP)) {
                for (japanese in listOf(false, true)) {
                    for (dark in listOf(false, true)) add(FoldCase(posture, japanese, dark))
                }
            }
        }
    }
}

/** 누르거나 글자를 넣거나 값을 끄는 부품이 접히는 부분에 걸치지 않았는지 확인한다. 부품이 하나도 없으면 확인한 것이 없으므로 실패한다. */
fun SemanticsNodeInteractionsProvider.assertHingeIsClear(fold: JourneyFold) {
    val hinge = requireNotNull(fold.hinge) { "접히는 부분이 없는 자세" }
    val controls = onAllNodes(CONTROL, useUnmergedTree = true).fetchSemanticsNodes()
    assertTrue("화면에 조작할 부품이 없음", controls.isNotEmpty())
    assertEquals("접히는 부분에 걸친 부품", emptyList<String>(), controls.filter { it.boundsInWindow.crosses(hinge) }.map { it.describe() })
}

private val CONTROL = listOf(SemanticsActions.OnClick, SemanticsActions.OnLongClick, SemanticsActions.SetText, SemanticsActions.SetProgress)
    .map { SemanticsMatcher.keyIsDefined(it) }.reduce(SemanticsMatcher::or)

/** 접힘선의 너비가 0인 휴대폰도 있으므로, 넓이가 없는 선을 가로지르는 것도 걸친 것으로 본다. 가려져 보이지 않는 부품은 넓이가 0이다. */
private fun Rect.crosses(hinge: Rect) = !isEmpty && left < hinge.right && right > hinge.left && top < hinge.bottom && bottom > hinge.top

private fun SemanticsNode.describe() = listOfNotNull(
    config.getOrNull(SemanticsProperties.TestTag), config.getOrNull(SemanticsProperties.ContentDescription)?.joinToString(), "$boundsInWindow",
).joinToString(" ")
