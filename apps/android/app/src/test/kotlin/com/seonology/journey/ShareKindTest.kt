package com.seonology.journey

import com.seonology.journey.feature.ledger.receipt.RecognizedText
import org.junit.Assert.assertEquals
import org.junit.Test

class ShareKindTest {
    private fun image(japanese: String = "", korean: String = "") = ShareKind.of("image/jpeg", RecognizedText(japanese, korean))
    private fun pdf(text: String) = ShareKind.of("application/pdf", RecognizedText(japanese = text))

    @Test
    fun `합계, 領収, 영수가 나온 사진은 영수증이다`() {
        for (text in listOf("合計 ¥1,280", "合 計", "領収書", "領 収 証", "お会計 980", "総合計 3,400")) assertEquals(text, ShareKind.RECEIPT, image(japanese = text))
        for (text in listOf("영수증", "간이영수증", "영 수 증", "영수", "위 금액을 영수함", "합 계 12,000", "총합계 9,500", "결제금액 4,500")) {
            assertEquals(text, ShareKind.RECEIPT, image(korean = text))
        }
    }

    @Test
    fun `그 밖의 사진과 동영상은 여행 사진이다`() {
        for (text in listOf("", "東京駅", "수영 수업 안내", "박영수", "통합 계정", "2027-01-01")) assertEquals(text, ShareKind.PHOTO, image(korean = text))
        assertEquals(ShareKind.PHOTO, ShareKind.of("video/mp4", RecognizedText("合計 100", "")))
    }

    @Test
    fun `PDF는 영수증의 글이 있으면 영수증, 없으면 예약이다`() {
        assertEquals(ShareKind.RECEIPT, pdf("領収書\n合計 12,000円"))
        assertEquals(ShareKind.BOOKING, pdf("ご予約の確認 予約番号 ABC123"))
        assertEquals("읽지 못한 문서", ShareKind.BOOKING, pdf(""))
    }

    @Test
    fun `종류는 저장할 수 있는 곳 안에서 바꾼다`() {
        assertEquals(listOf(ShareKind.RECEIPT, ShareKind.PHOTO), ShareKind.choices("image/heic"))
        assertEquals(listOf(ShareKind.RECEIPT, ShareKind.BOOKING), ShareKind.choices("application/pdf"))
        assertEquals(listOf(ShareKind.PHOTO), ShareKind.choices("video/mp4"))
    }
}
