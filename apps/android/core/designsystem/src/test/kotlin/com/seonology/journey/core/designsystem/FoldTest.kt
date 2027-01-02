package com.seonology.journey.core.designsystem

import androidx.compose.material3.adaptive.HingeInfo
import androidx.compose.material3.adaptive.Posture
import androidx.compose.ui.geometry.Rect
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.FoldCase
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/** 자세 판정과 칸을 나누는 계산의 경계값 */
class FoldTest {
    private val upright = Rect(1071f, 0f, 1134f, 2362f)
    private val level = Rect(0f, 1071f, 2362f, 1134f)

    private fun hinge(bounds: Rect, flat: Boolean, vertical: Boolean, separating: Boolean = !flat, occluding: Boolean = false) =
        HingeInfo(bounds, isFlat = flat, isVertical = vertical, isSeparating = separating, isOccluding = occluding)

    @Test
    fun `접힘선이 없으면 평평하다`() = assertEquals(JourneyFold(), foldOf(Posture()))

    @Test
    fun `완전히 펼치면 접힘선이 있어도 평평하다`() {
        assertEquals(JourneyFold(), foldOf(Posture(hingeList = listOf(hinge(upright, flat = true, vertical = true)))))
        assertEquals(JourneyFold(), foldOf(Posture(hingeList = listOf(hinge(level, flat = true, vertical = false)))))
        // 화면 두 개를 이은 휴대폰은 펼쳐도 나뉜 것으로 알려 준다.
        assertEquals(JourneyFold(), foldOf(Posture(hingeList = listOf(hinge(upright, flat = true, vertical = true, separating = true, occluding = true)))))
    }

    @Test
    fun `세로 접힘선이 반쯤 접히면 책이다`() {
        assertEquals(JourneyFold(FoldPosture.BOOK, upright), foldOf(Posture(hingeList = listOf(hinge(upright, flat = false, vertical = true)))))
        val line = Rect(1102f, 0f, 1102f, 2362f)
        assertEquals(JourneyFold(FoldPosture.BOOK, line), foldOf(Posture(hingeList = listOf(hinge(line, flat = false, vertical = true)))))
    }

    @Test
    fun `가로 접힘선이 반쯤 접히면 세움이다`() {
        assertEquals(JourneyFold(FoldPosture.TABLETOP, level), foldOf(Posture(isTabletop = true, hingeList = listOf(hinge(level, flat = false, vertical = false)))))
        assertEquals(JourneyFold(FoldPosture.TABLETOP), foldOf(Posture(isTabletop = true)))
    }

    @Test
    fun `평평한 접힘선은 건너뛰고 접힌 것을 고른다`() {
        val other = Rect(500f, 0f, 500f, 2362f)
        val both = listOf(hinge(other, flat = true, vertical = true), hinge(upright, flat = false, vertical = true))
        assertEquals(JourneyFold(FoldPosture.BOOK, upright), foldOf(Posture(hingeList = both)))
        val mixed = listOf(hinge(other, flat = true, vertical = true), hinge(level, flat = false, vertical = false))
        assertEquals(JourneyFold(FoldPosture.TABLETOP, level), foldOf(Posture(isTabletop = true, hingeList = mixed)))
    }

    @Test
    fun `접히는 부분을 뺀 양쪽을 쓴다`() {
        assertEquals(PaneSpan(0, 1071) to PaneSpan(1134, 2205), splitAround(2205, 1071f, 1134f))
        assertEquals(PaneSpan(0, 1102) to PaneSpan(1102, 2205), splitAround(2205, 1102f, 1102f))
        assertEquals("소수는 접히는 부분을 넓히는 쪽으로 맞춘다", PaneSpan(0, 10) to PaneSpan(13, 20), splitAround(20, 10.9f, 12.1f))
        assertEquals(PaneSpan(0, 1) to PaneSpan(99, 100), splitAround(100, 1f, 99f))
    }

    @Test
    fun `한쪽에 자리가 없으면 남은 쪽을 나눈다`() {
        assertEquals("왼쪽 밖", PaneSpan(0, 50) to PaneSpan(50, 100), splitAround(100, -30f, -10f))
        assertEquals("오른쪽 밖", PaneSpan(0, 50) to PaneSpan(50, 100), splitAround(100, 110f, 130f))
        assertEquals("왼쪽 끝에 걸침", PaneSpan(20, 60) to PaneSpan(60, 100), splitAround(100, -5f, 20f))
        assertEquals("오른쪽 끝에 걸침", PaneSpan(0, 40) to PaneSpan(40, 80), splitAround(100, 80f, 105f))
        assertEquals("전부 덮음", PaneSpan(0, 50) to PaneSpan(50, 100), splitAround(100, 0f, 100f))
    }

    @Test
    fun `접은 화면의 비교 조건은 기존 그림과 이름이 겹치지 않는다`() {
        assertEquals(16, Devices.ALL.size)
        assertEquals(
            listOf("book-ko-light", "book-ko-dark", "book-ja-light", "book-ja-dark", "tabletop-ko-light", "tabletop-ko-dark", "tabletop-ja-light", "tabletop-ja-dark"),
            FoldCase.ALL.map(FoldCase::toString),
        )
        assertTrue(FoldCase.ALL.map(FoldCase::toString).intersect(Devices.ALL.map(DeviceCase::toString).toSet()).isEmpty())
        for (case in FoldCase.ALL) assertEquals(case.posture, case.fold.posture)
        assertThrows(IllegalArgumentException::class.java) { FoldCase(FoldPosture.FLAT) }
    }
}
