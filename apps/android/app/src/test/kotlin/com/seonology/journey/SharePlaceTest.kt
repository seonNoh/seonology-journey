package com.seonology.journey

import android.app.Application
import android.content.Intent
import com.seonology.journey.feature.ledger.receipt.RecognizedText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], application = Application::class)
class SharePlaceTest {
    private val link = "https://maps.app.goo.gl/AbC"

    private fun send(text: CharSequence?, title: String? = null, action: String = Intent.ACTION_SEND) =
        Intent(action).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text).putExtra(Intent.EXTRA_SUBJECT, title)

    @Test
    fun `공유한 글과 제목을 읽고 같은 이름은 한 번만 넣는다`() {
        assertEquals(link, SharePlace.caption(send(link)))
        assertEquals("파도 카페\n$link", SharePlace.caption(send(link, title = "파도 카페")))
        assertEquals("파도 카페 $link", SharePlace.caption(send(StringBuilder("파도 카페 $link"), title = "파도 카페")))
    }

    @Test
    fun `글이 없거나 공유가 아닌 Intent는 무시한다`() {
        assertNull(SharePlace.caption(send(null)))
        assertNull(SharePlace.caption(send("  ")))
        assertNull(SharePlace.caption(send(link, action = Intent.ACTION_VIEW)))
        assertNull(SharePlace.caption(null))
    }

    @Test
    fun `여러 장과 함께 보낸 글의 목록도 읽는다`() {
        val intent = Intent(Intent.ACTION_SEND_MULTIPLE).putCharSequenceArrayListExtra(Intent.EXTRA_TEXT, arrayListOf<CharSequence>("파도 카페", link))
        assertEquals("파도 카페\n$link", SharePlace.caption(intent))
    }

    @Test
    fun `지도 주소가 있는 글을 먼저 쓰고 없으면 사진에서 읽은 글을 더한다`() {
        val text = RecognizedText(japanese = "波カフェ\n〒000-0000", korean = "파 7페\n000-0000")
        assertEquals(link, SharePlace.query(link, listOf(text)))
        assertEquals("여기 어때\n波カフェ\n〒000-0000", SharePlace.query("여기 어때", listOf(text)))
        assertEquals("파도 카페 파도로 1", SharePlace.query(null, listOf(RecognizedText(japanese = "II도 カ페", korean = "파도 카페 파도로 1"))))
        assertEquals("", SharePlace.query(null, listOf(RecognizedText())))
    }
}
