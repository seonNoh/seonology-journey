package com.seonology.journey

import com.seonology.journey.core.model.ReceiptPreRead
import com.seonology.journey.feature.ledger.receipt.RecognizedText
import com.seonology.journey.feature.places.record.PlaceLinks
import java.text.Normalizer

/** 공유받은 자료의 종류 */
enum class ShareKind {
    RECEIPT,
    PHOTO,

    /** 장소. 사진은 올리지 않고 함께 온 지도 주소나 사진에서 읽은 글로 찾는다. */
    PLACE,

    /** 예약 문서. 저장은 6단계에서 추가하므로 지금은 영수증으로 바꿔야 저장할 수 있다. */
    BOOKING,
    ;

    val savable: Boolean get() = this != BOOKING

    companion object {
        const val PDF = "application/pdf"

        // 「박영수」, 「수영 수업」, 「통합 계정」처럼 낱말의 일부가 겹치는 글은 영수증으로 보지 않는다.
        private val WORDS = Regex("""領\s*収|合\s*計|영수증|영수함|합계|(?<![가-힣])(영\s*수|영\s+수\s+증|합\s+계)(?![가-힣])""")

        // `Screenshot_20270101-120000.png`, 「스크린샷 …」, 「スクリーンショット …」
        private val SCREENSHOT = Regex("""screen[ _-]?shot|screen[ _-]?capture|스크린\s*샷|화면\s*캡[처쳐]|スクリーンショット|スクショ""", RegexOption.IGNORE_CASE)
        private val PHONE = Regex("""(?<![\d-])(?:0\d{1,4}|\+\d{1,3}[- ]\d{1,4})[- ]\d{3,4}[- ]\d{4}(?![\d-])|(?<![\d-])0\d{1,4}-\d{1,4}-\d{4}(?![\d-])""")
        private val ADDRESS = Regex(
            """〒\s*\d{3}-?\d{4}|[都道府県][^\n]{0,12}[市区町村郡][^\n]{0,20}\d|\p{IsHan}{1,6}[市区町村][^\n]{0,15}(?:丁目|\d-\d)|[가-힣]+(?:시|군|구)\s+(?:[가-힣]+(?:읍|면|동|구)\s+)?[가-힣\d]+(?:로|길|동|리|가)\s*\d""",
        )

        /**
         * [text]는 휴대폰에서 읽은 글. 합계 금액이나 「領収」, 「영수」가 있으면 영수증이다.
         * 영수증이 아니면 [caption](사진과 함께 온 글)에 지도 주소가 있거나, [name]이 화면 캡처이고 주소나 전화번호가 보일 때만 장소로 고른다.
         */
        fun of(mimeType: String, text: RecognizedText, name: String? = null, caption: String? = null): ShareKind = when {
            mimeType.startsWith("video/") -> PHOTO
            isReceipt(text) -> RECEIPT
            mimeType == PDF -> BOOKING
            caption != null && PlaceLinks.map(caption) != null -> PLACE
            name != null && SCREENSHOT.containsMatchIn(Normalizer.normalize(name, Normalizer.Form.NFC)) && isPlace(text) -> PLACE
            else -> PHOTO
        }

        /** 사람이 바꿀 수 있는 종류. 하나뿐이면 고르게 하지 않는다. */
        fun choices(mimeType: String): List<ShareKind> = when {
            mimeType == PDF -> listOf(RECEIPT, BOOKING)
            mimeType.startsWith("video/") -> listOf(PHOTO)
            else -> listOf(RECEIPT, PHOTO, PLACE)
        }

        private fun isPlace(text: RecognizedText): Boolean {
            val all = Normalizer.normalize(text.all, Normalizer.Form.NFKC)
            return PHONE.containsMatchIn(all) || ADDRESS.containsMatchIn(all)
        }

        private fun isReceipt(text: RecognizedText): Boolean {
            // 두 인식기가 읽은 글을 이어 붙인 것이라 전각 글자를 먼저 맞춘다.
            val all = Normalizer.normalize(text.all, Normalizer.Form.NFKC)
            return WORDS.containsMatchIn(all) || ReceiptPreRead.read(all).totalMinor != null
        }
    }
}
