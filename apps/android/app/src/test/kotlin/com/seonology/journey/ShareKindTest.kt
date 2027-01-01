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
        assertEquals(listOf(ShareKind.RECEIPT, ShareKind.PHOTO, ShareKind.PLACE), ShareKind.choices("image/heic"))
        assertEquals(listOf(ShareKind.RECEIPT, ShareKind.BOOKING), ShareKind.choices("application/pdf"))
        assertEquals(listOf(ShareKind.PHOTO), ShareKind.choices("video/mp4"))
    }

    private fun screenshot(text: String, name: String? = "Screenshot_20270101-120000.png", caption: String? = null) =
        ShareKind.of("image/png", RecognizedText(japanese = text), name, caption)

    @Test
    fun `화면 캡처에 주소나 전화번호가 있으면 장소이다`() {
        val places = listOf(
            "波カフェ\n〒000-0000", "東京都波区波町1-2-3", "波市波町3丁目4", "TEL 000-0000-0000", "０３-0000-0000", "파도 카페\n파도시 파도구 파도로 12", "전화 02-000-0000", "+81 90-0000-0000",
        )
        for (text in places) assertEquals(text, ShareKind.PLACE, screenshot(text))
        for (name in listOf("스크린샷 2027-01-01.png", "スクリーンショット 2027-01-01.png", "Screen Shot 1.png", java.text.Normalizer.normalize("スクリーンショット 1.png", java.text.Normalizer.Form.NFD))) {
            assertEquals(name, ShareKind.PLACE, screenshot(places.first(), name))
        }
    }

    @Test
    fun `화면 캡처가 아니거나 주소가 없으면 사진이고 합계가 있으면 영수증이다`() {
        assertEquals(ShareKind.PHOTO, screenshot("〒000-0000", name = "IMG_0001.jpg"))
        assertEquals(ShareKind.PHOTO, screenshot("〒000-0000", name = null))
        for (text in listOf("", "2027-01-01 12:00", "오늘 점심 뭐 먹지", "東京駅")) assertEquals(text, ShareKind.PHOTO, screenshot(text))
        assertEquals(ShareKind.RECEIPT, screenshot("波カフェ TEL 000-0000-0000\n合計 1,280"))
    }

    @Test
    fun `사진과 함께 온 글에 지도 주소가 있으면 장소이고 영수증과 PDF와 동영상은 그대로이다`() {
        val caption = "파도 카페 https://naver.me/AbC"
        assertEquals(ShareKind.PLACE, screenshot("", name = "IMG_0001.jpg", caption = caption))
        assertEquals(ShareKind.PHOTO, screenshot("", name = "IMG_0001.jpg", caption = "바다에서"))
        assertEquals(ShareKind.RECEIPT, screenshot("合計 1,280", caption = caption))
        assertEquals(ShareKind.BOOKING, ShareKind.of("application/pdf", RecognizedText("TEL 000-0000-0000"), "Screenshot.pdf", caption))
        assertEquals(ShareKind.PHOTO, ShareKind.of("video/mp4", RecognizedText(), "Screenshot.mp4", caption))
    }
}
