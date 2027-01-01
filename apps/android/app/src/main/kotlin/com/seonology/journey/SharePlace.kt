package com.seonology.journey

import android.content.Intent
import com.seonology.journey.feature.ledger.receipt.RecognizedText
import com.seonology.journey.feature.places.record.PlaceLinks

/** 공유받은 자료에서 장소를 찾을 때 쓰는 글. 사진은 서버로 보내지 않고 휴대폰에서 읽은 글만 보낸다. */
object SharePlace {
    /** 링크나 글을 공유한 Intent의 글. 지도 앱은 가게 이름을 제목에 넣기도 하므로 본문에 없으면 앞에 붙인다. */
    fun caption(intent: Intent?): String? {
        if (intent?.action != Intent.ACTION_SEND && intent?.action != Intent.ACTION_SEND_MULTIPLE) return null
        val body = text(intent, Intent.EXTRA_TEXT).orEmpty()
        val title = text(intent, Intent.EXTRA_SUBJECT).orEmpty()
        return listOfNotNull(title.takeIf { it !in body }, body).filter { it.isNotEmpty() }.joinToString("\n").ifEmpty { null }
    }

    /** 글은 CharSequence로, 여러 장을 공유하면 목록으로 오기도 한다. 다른 앱이 보낸 값이므로 읽지 못하면 없는 것으로 본다. */
    private fun text(intent: Intent, key: String): String? = runCatching {
        intent.getCharSequenceExtra(key)?.toString() ?: intent.getCharSequenceArrayListExtra(key)?.filterNotNull()?.joinToString("\n")
    }.getOrNull()?.trim()

    /** 지도 주소가 있는 글이 사진에서 읽은 글보다 정확하다. 둘 다 없으면 빈 글이고, 장소 화면은 검색부터 시작한다. */
    fun query(caption: String?, texts: List<RecognizedText>): String {
        if (caption != null && PlaceLinks.map(caption) != null) return caption
        return (listOfNotNull(caption) + texts.map(::readable)).filter { it.isNotBlank() }.joinToString("\n")
    }

    /** 두 인식기가 같은 사진을 읽은 결과 가운데 그 언어의 글자가 많은 쪽. 둘을 이어 보내면 같은 가게가 두 번 나온다. */
    private fun readable(text: RecognizedText): String {
        val hangul = text.korean.count { it in '가'..'힣' }
        val kana = text.japanese.count { it in 'ぁ'..'ヿ' }
        return (if (hangul > kana || text.japanese.isBlank()) text.korean else text.japanese).trim()
    }
}
