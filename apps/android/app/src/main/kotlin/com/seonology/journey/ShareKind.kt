package com.seonology.journey

import com.seonology.journey.core.model.ReceiptPreRead
import com.seonology.journey.feature.ledger.receipt.RecognizedText
import java.text.Normalizer

/** 공유받은 자료의 종류 */
enum class ShareKind {
    RECEIPT,
    PHOTO,

    /** 예약 문서. 저장은 6단계에서 추가하므로 지금은 영수증으로 바꿔야 저장할 수 있다. */
    BOOKING,
    ;

    val savable: Boolean get() = this != BOOKING

    companion object {
        const val PDF = "application/pdf"

        // 「박영수」, 「수영 수업」, 「통합 계정」처럼 낱말의 일부가 겹치는 글은 영수증으로 보지 않는다.
        private val WORDS = Regex("""領\s*収|合\s*計|영수증|영수함|합계|(?<![가-힣])(영\s*수|영\s+수\s+증|합\s+계)(?![가-힣])""")

        /** [text]는 휴대폰에서 읽은 글. 합계 금액이나 「領収」, 「영수」가 있으면 영수증이다. */
        fun of(mimeType: String, text: RecognizedText): ShareKind = when {
            mimeType.startsWith("video/") -> PHOTO
            isReceipt(text) -> RECEIPT
            mimeType == PDF -> BOOKING
            else -> PHOTO
        }

        /** 사람이 바꿀 수 있는 종류. 하나뿐이면 고르게 하지 않는다. */
        fun choices(mimeType: String): List<ShareKind> = when {
            mimeType == PDF -> listOf(RECEIPT, BOOKING)
            mimeType.startsWith("video/") -> listOf(PHOTO)
            else -> listOf(RECEIPT, PHOTO)
        }

        private fun isReceipt(text: RecognizedText): Boolean {
            // 두 인식기가 읽은 글을 이어 붙인 것이라 전각 글자를 먼저 맞춘다.
            val all = Normalizer.normalize(text.all, Normalizer.Form.NFKC)
            return WORDS.containsMatchIn(all) || ReceiptPreRead.read(all).totalMinor != null
        }
    }
}
