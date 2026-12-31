package com.seonology.journey.core.designsystem

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 화면 시험이 쓰는 `assertNoClippedText`가 정상 글자는 통과시키고 잘린 글자는 찾는지 확인한다. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class ClippedTextTest {
    @get:Rule
    val compose = createComposeRule()

    private fun show(content: @Composable () -> Unit) = compose.setContent { JourneyTestContent(2f) { Column { content() } } }

    private fun assertClipped(text: String, content: @Composable () -> Unit) {
        show(content)
        val error = assertThrows(AssertionError::class.java) { compose.assertNoClippedText() }
        assertTrue(error.message, text in error.message.orEmpty())
    }

    @Test
    fun `자리에 맞는 글자는 통과한다`() {
        show {
            Text("알림")
            Text("알림", Modifier.fillMaxWidth(), maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("여러 줄로 내려가는 긴 문장은 잘리지 않고 모두 보입니다", Modifier.width(120.dp))
            Row(Modifier.horizontalScroll(rememberScrollState())) { Text("キャンセル", textAlign = TextAlign.Center) }
        }
        compose.assertNoClippedText()
    }

    @Test
    fun `말줄임으로 끝난 글자를 찾는다`() =
        assertClipped("폭이 모자라는 제목") { Text("폭이 모자라는 제목", Modifier.width(60.dp), maxLines = 1, overflow = TextOverflow.Ellipsis) }

    @Test
    fun `옆이 잘린 글자를 찾는다`() =
        assertClipped("한 줄로 이어지는 제목") { Text("한 줄로 이어지는 제목", Modifier.width(60.dp), softWrap = false, maxLines = 1) }

    @Test
    fun `아래가 잘린 글자를 찾는다`() =
        assertClipped("높이가 모자라는 문장") { Text("높이가 모자라는 문장", Modifier.width(80.dp).height(20.dp)) }
}
