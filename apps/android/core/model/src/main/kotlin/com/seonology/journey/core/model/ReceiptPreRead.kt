package com.seonology.journey.core.model

import java.text.Normalizer
import java.time.DateTimeException
import java.time.LocalDate

/** 서버의 결과가 오기 전에 화면에 보여 줄 임시 값. [regNo]는 `T1234567890123` 또는 `123-45-67890`이다. */
data class ReceiptDraft(val totalMinor: Long?, val issuedOn: LocalDate?, val regNo: String?)

/** 휴대폰의 글자 인식 결과에서 합계, 날짜, 등록번호를 찾는다. */
object ReceiptPreRead {
    private val TOTAL = Regex("""(?:合\s*計|お?会計|ご請求|総合計|합\s*계|결제\s*금액|받을\s*금액)\D{0,8}([\d,]+)""")

    /** 합계와 모양이 비슷하지만 합계가 아닌 줄. 「合計点数」는 품목 수이다. */
    private val NOT_TOTAL = Regex("""小\s*計|소\s*계|お預か?り|받은\s*금액|合\s*計\s*点\s*数""")
    private val DATE = Regex("""(20\d{2})[年/.\-]\s*(\d{1,2})[月/.\-]\s*(\d{1,2})""")
    private val REIWA = Regex("""令和\s*(\d{1,2}|元)\s*[年/.\-]\s*(\d{1,2})[月/.\-]\s*(\d{1,2})""")
    private val JP_REG_NO = Regex("""T\s?(\d{13})(?!\d)""")
    private val KR_REG_NO = Regex("""(?<!\d)\d{3}-\d{2}-\d{5}(?!\d)""")

    private val SPACES = Regex("""[ \t]+""")

    fun read(text: String): ReceiptDraft {
        // 전각 숫자와 「㋿」도 같은 정규식으로 읽는다. 줄을 맞추려고 넣은 여러 칸의 공백은 한 칸으로 줄인다.
        val lines = Normalizer.normalize(text, Normalizer.Form.NFKC).replace(SPACES, " ").lines()
        val all = lines.joinToString("\n")
        return ReceiptDraft(
            totalMinor = total(lines.filterNot { NOT_TOTAL.containsMatchIn(it) }.joinToString("\n")),
            issuedOn = date(all),
            regNo = JP_REG_NO.find(all)?.let { "T" + it.groupValues[1] } ?: KR_REG_NO.find(all)?.value,
        )
    }

    /** 세율별 합계도 함께 인쇄되므로 가장 큰 값을 고른다. */
    private fun total(text: String): Long? =
        TOTAL.findAll(text).mapNotNull { it.groupValues[1].replace(",", "").toLongOrNull() }.maxOrNull()

    private fun date(text: String): LocalDate? {
        val western = DATE.findAll(text).map { it.range.first to it.groupValues.drop(1).map(String::toInt) }
        val reiwa = REIWA.findAll(text).map { match ->
            val (year, month, day) = match.destructured
            match.range.first to listOf(REIWA_BASE + if (year == "元") 1 else year.toInt(), month.toInt(), day.toInt())
        }
        return (western + reiwa).sortedBy { it.first }.firstNotNullOfOrNull { (_, parts) ->
            try {
                LocalDate.of(parts[0], parts[1], parts[2])
            } catch (_: DateTimeException) {
                null // 전화번호처럼 날짜가 아닌 숫자
            }
        }
    }

    private const val REIWA_BASE = 2018
}
