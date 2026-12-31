package com.seonology.journey.core.capture

import com.seonology.journey.core.model.Money
import kotlinx.serialization.json.Json
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.Instant
import java.time.LocalDate

class CaptureTest {
    private val json = Json { ignoreUnknownKeys = true }
    private val rules = json.decodeFromString<List<CaptureRule>>(
        checkNotNull(javaClass.getResource("/capture_rules.json")).readText().replace("<휴대폰에서 고른 Vpass 앱의 패키지 이름>", "card.app"),
    )
    private val posted = Instant.parse("2027-01-10T03:05:00Z")

    @Test
    fun `카드 알림에서 금액과 가게와 시각을 읽는다`() {
        val body = "ご利用カード：○○カード\n◇利用日：2027/01/10 12:03\n◇ご利用先店名：テストストア サッポロ\n◇利用取引：買物\n◇利用金額：1,980円"
        val result = CaptureParser.parse(rules, "card.app", "ご利用のお知らせ", body, posted)
        assertEquals(ParsedPayment(Money(1_980, "JPY"), Instant.parse("2027-01-10T03:03:00Z"), "テストストア サッポロ", null, "payment"), result)
    }

    @Test
    fun `다른 알림은 읽지 않는다`() {
        assertNull(CaptureParser.parse(rules, "card.app", "キャンペーンのお知らせ", "◇利用金額：1,980円", posted))
        assertNull(CaptureParser.parse(rules, "other.app", "ご利用のお知らせ", "◇利用金額：1,980円", posted))
    }

    @Test
    fun `보내기 전에 카드 번호와 이름을 가린다`() {
        assertEquals("[이름] カード [번호] で 1,980円", CaptureParser.mask("山田太郎様 カード 1234-5678-9012-3456 で 1,980円"))
    }

    private fun block(process: Int, date: LocalDate, balance: Int, serial: Int, from: Pair<Int, Int> = 0 to 0, to: Pair<Int, Int> = 0 to 0): ByteArray {
        val packed = (date.year - 2000 shl 9) or (date.monthValue shl 5) or date.dayOfMonth
        return intArrayOf(
            0x16, process, 0, 0, packed shr 8, packed and 0xFF, from.first, from.second, to.first, to.second,
            balance and 0xFF, balance shr 8, 0, serial shr 8, serial and 0xFF, 0,
        ).map { it.toByte() }.toByteArray()
    }

    @Test
    fun `잔액 차이로 교통카드 금액을 구한다`() {
        val day = LocalDate.of(2027, 1, 10)
        val records = listOf(
            block(0x46, day, 2_440, 304), // 물건 구매 560엔
            block(0x02, day, 3_000, 303), // 충전 2,000엔
            block(0x0F, day, 1_000, 302), // 버스 240엔
            block(0x01, day.minusDays(1), 1_240, 301, 1 to 7, 1 to 9), // 전철 210엔
            block(0x01, day.minusDays(1), 1_450, 300, 1 to 9, 1 to 7), // 비교할 앞 기록이 없음
        ).mapNotNull(TransitCard::parse)
        assertEquals(
            listOf(TransitKind.PURCHASE to 560, TransitKind.CHARGE to 2_000, TransitKind.BUS to 240, TransitKind.RIDE to 210),
            TransitCard.uses(records).map { it.kind to it.amount },
        )
        assertEquals(StationCode(0, 1, 7), records[3].from)
        assertNull(records[0].from)
        assertNull(TransitCard.parse(ByteArray(16)))
    }
}
