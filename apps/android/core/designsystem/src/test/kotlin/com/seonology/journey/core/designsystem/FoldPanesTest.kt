package com.seonology.journey.core.designsystem

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.test.click
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.FoldCase
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertHingeIsClear
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 접히는 부분에 누르는 부품이 놓이지 않는지 실제 배치로 확인한다. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.UNFOLDED)
class FoldPanesTest {
    @get:Rule
    val compose = createComposeRule()

    private val book = FoldCase(FoldPosture.BOOK).fold
    private val tabletop = FoldCase(FoldPosture.TABLETOP).fold

    private fun bounds(tag: String): Rect = compose.onNodeWithTag(tag).fetchSemanticsNode().boundsInWindow

    /** 칸을 가득 채우는 버튼. 칸이 접히는 부분을 침범하면 바로 드러난다. */
    @Composable
    private fun Filled(tag: String, onClick: () -> Unit = {}) = JourneyButton(tag, onClick, Modifier.fillMaxSize().testTag(tag))

    @Test
    fun `책 자세는 접히는 부분의 너비만큼 비우고 좌우로 나눈다`() {
        compose.setContent { JourneyTestContent { BookPanes(book, { Filled("start") }, { Filled("end") }) } }
        compose.assertHingeIsClear(book)
        val root = compose.onRoot().fetchSemanticsNode().boundsInWindow
        assertEquals(Rect(0f, 0f, 1071f, root.bottom), bounds("start"))
        assertEquals(Rect(1134f, 0f, root.right, root.bottom), bounds("end"))
    }

    @Test
    fun `세움 자세는 접히는 부분의 높이만큼 비우고 위아래로 나눈다`() {
        compose.setContent { JourneyTestContent { TabletopPanes(tabletop, { Filled("top") }, { Filled("bottom") }) } }
        compose.assertHingeIsClear(tabletop)
        val root = compose.onRoot().fetchSemanticsNode().boundsInWindow
        assertEquals(Rect(0f, 0f, root.right, 1071f), bounds("top"))
        assertEquals(Rect(0f, 1134f, root.right, root.bottom), bounds("bottom"))
    }

    @Test
    fun `왼쪽 메뉴와 위 여백만큼 밀려 있어도 창의 접힘선에 맞춘다`() {
        var left by mutableStateOf(80.dp)
        var top by mutableStateOf(0.dp)
        var fold by mutableStateOf(book)
        compose.setContent {
            JourneyTestContent {
                Box(Modifier.padding(start = left, top = top)) {
                    if (fold.posture == FoldPosture.BOOK) BookPanes(fold, { Filled("one") }, { Filled("two") }) else TabletopPanes(fold, { Filled("one") }, { Filled("two") })
                }
            }
        }
        fun check() {
            compose.waitForIdle()
            compose.assertHingeIsClear(fold)
        }
        check()
        assertEquals(listOf(210f, 1071f, 1134f), listOf(bounds("one").left, bounds("one").right, bounds("two").left))
        left = 200.dp // 자리만 옮겨도 다시 맞춘다
        check()
        assertEquals(listOf(525f, 1071f, 1134f), listOf(bounds("one").left, bounds("one").right, bounds("two").left))
        top = 40.dp
        fold = tabletop
        check()
        assertEquals(listOf(105f, 1071f, 1134f), listOf(bounds("one").top, bounds("one").bottom, bounds("two").top))
    }

    @Test
    fun `크기는 그대로이고 위치만 바뀌어도 다시 맞춘다`() {
        var end by mutableStateOf(false)
        compose.setContent {
            JourneyTestContent {
                Box(Modifier.fillMaxSize(), contentAlignment = if (end) Alignment.TopEnd else Alignment.TopStart) {
                    BookPanes(book, { Filled("one") }, { Filled("two") }, Modifier.requiredWidth(700.dp))
                }
            }
        }
        compose.assertHingeIsClear(book)
        val before = bounds("one")
        end = true
        compose.waitForIdle()
        compose.assertHingeIsClear(book)
        assertEquals(1071f, bounds("one").right)
        assertEquals(1134f, bounds("two").left)
        assertTrue(before.width != bounds("one").width)
    }

    @Test
    fun `칸보다 큰 부품은 잘려서 접히는 부분에 나오지 않고 눌리지도 않는다`() {
        var taps by mutableIntStateOf(0)
        compose.setContent {
            JourneyTestContent {
                BookPanes(book, { Wide(600.dp) { taps++ } }, { Filled("end") })
            }
        }
        compose.assertHingeIsClear(book)
        compose.onRoot().performTouchInput { click(Offset(1102f, 60f)) }
        assertEquals("접히는 부분", 0, taps)
        compose.onRoot().performTouchInput { click(Offset(900f, 60f)) }
        assertEquals("왼쪽 칸", 1, taps)
    }

    @Composable
    private fun Wide(width: Dp, onClick: () -> Unit) = Box(Modifier.fillMaxSize()) {
        JourneyButton("넓은 버튼", onClick, Modifier.requiredWidth(width))
    }

    @Test
    fun `자세가 바뀌어도 칸의 내용은 유지된다`() {
        var fold by mutableStateOf(JourneyFold())
        compose.setContent {
            JourneyTestContent {
                BookPanes(
                    fold,
                    start = {
                        var count by remember { mutableIntStateOf(0) }
                        JourneyButton("고른 사진 $count", { count++ })
                    },
                    end = { Filled("end") },
                )
            }
        }
        compose.onNodeWithText("고른 사진 0").performClick()
        assertEquals("평평하면 반씩", bounds("end").left, compose.onRoot().fetchSemanticsNode().boundsInWindow.right / 2, 1f)
        fold = book
        compose.waitForIdle()
        compose.onNodeWithText("고른 사진 1").assertExists()
        assertEquals(1134f, bounds("end").left)
    }

    @Test
    fun `확인 함수는 접히는 부분에 걸친 부품을 찾는다`() {
        var line by mutableStateOf(book)
        compose.setContent {
            JourneyTestContent {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.Center) { JourneyButton("가운데", {}, Modifier.testTag("middle")) }
            }
        }
        val wide = assertThrows(AssertionError::class.java) { compose.assertHingeIsClear(line) }
        assertTrue(wide.message, "middle" in wide.message.orEmpty())
        line = JourneyFold(FoldPosture.BOOK, Rect(1102f, 0f, 1102f, 2362f)) // 너비가 0인 접힘선
        assertThrows(AssertionError::class.java) { compose.assertHingeIsClear(line) }
    }

    @Test
    fun `확인 함수는 끄는 부품도 찾고, 부품이 없으면 실패한다`() {
        var slider by mutableStateOf(true)
        compose.setContent { JourneyTestContent { Box { if (slider) Box(Modifier.fillMaxWidth().height(48.dp).semantics { setProgress { true } }) } } }
        assertThrows(AssertionError::class.java) { compose.assertHingeIsClear(book) }
        slider = false
        compose.waitForIdle()
        val empty = assertThrows(AssertionError::class.java) { compose.assertHingeIsClear(book) }
        assertTrue(empty.message, "없음" in empty.message.orEmpty())
    }

    @Test
    fun `접히지 않는 기기에서는 평평한 자세를 읽는다`() {
        var fold: JourneyFold? = null
        compose.setContent { fold = rememberFold() }
        compose.waitForIdle()
        assertEquals(JourneyFold(), fold)
    }
}
