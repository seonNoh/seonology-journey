package com.seonology.journey

import android.app.Application
import android.net.Uri
import com.seonology.journey.feature.ledger.receipt.RecognizedText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], application = Application::class)
class ShareStateTest {
    private val a = Uri.parse("content://share/a")
    private val b = Uri.parse("content://share/b")

    @Test
    fun `한 번 눌러 바꾼 종류가 나중에 읽은 결과보다 앞선다`() {
        val reading = ShareState(listOf(ShareItem(a, "image/jpeg"), ShareItem(b, "image/jpeg")))
        assertFalse("읽는 중", reading.ready)
        val chosen = reading.choose(a, ShareKind.PHOTO).recognized(a, ShareKind.RECEIPT).recognized(b, ShareKind.RECEIPT)
        assertEquals(listOf(a), chosen.uris(ShareKind.PHOTO))
        assertEquals(listOf(b), chosen.uris(ShareKind.RECEIPT))
        assertTrue(chosen.ready)
        val saving = chosen.copy(saving = true)
        assertFalse(saving.ready)
        assertEquals("저장하는 동안에는 바꾸지 않는다", saving, saving.choose(a, ShareKind.RECEIPT))
    }

    @Test
    fun `예약 문서만 있으면 저장할 수 없고 영수증으로 바꾸면 저장할 수 있다`() {
        val state = ShareState(listOf(ShareItem(a, "application/pdf", kind = ShareKind.BOOKING)))
        assertFalse(state.ready)
        assertTrue(state.choose(a, ShareKind.RECEIPT).ready)
    }

    @Test
    fun `읽은 글은 사람이 먼저 종류를 골라도 남는다`() {
        val text = RecognizedText(japanese = "波カフェ")
        val state = ShareState(listOf(ShareItem(a, "image/png"))).choose(a, ShareKind.PLACE).recognized(a, ShareKind.PHOTO, text)
        assertEquals(ShareKind.PLACE to text, state.items.single().let { it.kind to it.text })
        assertTrue(state.ready)
    }
}
