package com.seonology.journey.core.model

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.LocalDate

/** 영수증은 모두 지어낸 것이다. */
class ReceiptPreReadTest {
    private fun total(text: String) = ReceiptPreRead.read(text).totalMinor
    private fun date(text: String) = ReceiptPreRead.read(text).issuedOn

    @Test
    fun `일본 영수증에서 소계와 받은 돈을 빼고 합계를 읽는다`() {
        val draft = ReceiptPreRead.read(
            """
            テストストア 南店
            登録番号 T8700110005901
            2027年 1月 5日 12:34
            小計          ¥3,224
            合　計        ￥3,482
            (10%対象     ¥1,100)
            お預り        ¥5,000
            お預かり合計  ¥9,000
            お釣り        ¥1,518
            """.trimIndent(),
        )
        assertEquals(ReceiptDraft(3_482, LocalDate.of(2027, 1, 5), "T8700110005901"), draft)
    }

    @Test
    fun `한국 영수증에서 소계와 받은금액을 빼고 합계를 읽는다`() {
        val draft = ReceiptPreRead.read("시험 상점\n124-81-00998\n2027-01-05 18:20\n소 계 43,636\n합 계 : 48,000원\n받은금액 50,000\n")
        assertEquals(ReceiptDraft(48_000, LocalDate.of(2027, 1, 5), "124-81-00998"), draft)
    }

    @Test
    fun `여러 이름의 합계를 읽고 여러 번 나오면 가장 큰 값을 고른다`() {
        assertEquals(1_200, total("お会計 1,200円"))
        assertEquals(980, total("ご請求額 ¥980"))
        assertEquals(15_000, total("결제 금액\n15,000"))
        assertEquals(7_700, total("받을금액: 7,700"))
        assertEquals(3_000, total("8%合計 1,080\n10%合計 1,920\n総合計 3,000"))
        assertEquals(500, total("合計点数 3点\n合計 ５００円"))
        assertNull(total("小計 900\n小 計 900\n소계 900\n받은 금액 1,000"))
        assertNull(total("合計 ,"))
    }

    @Test
    fun `서기와 레이와 날짜를 읽고 날짜가 아닌 숫자는 건너뛴다`() {
        assertEquals(LocalDate.of(2027, 1, 5), date("2027/01/05"))
        assertEquals(LocalDate.of(2027, 1, 5), date("2027. 1. 5"))
        assertEquals(LocalDate.of(2027, 1, 5), date("令和9年1月5日"))
        assertEquals(LocalDate.of(2019, 12, 31), date("令和元年12月31日"))
        assertEquals(LocalDate.of(2027, 1, 5), date("㋿９年１月５日"))
        assertEquals(LocalDate.of(2027, 1, 5), date("TEL 2011-99-99\n2027-01-05"))
        assertNull(date("2027-13-40"))
    }

    @Test
    fun `등록번호는 자릿수가 맞을 때만 읽는다`() {
        assertEquals("T7000012050002", ReceiptPreRead.read("登録番号:T 7000012050002").regNo)
        assertNull(ReceiptPreRead.read("T87001100059011").regNo)
        assertNull(ReceiptPreRead.read("1124-81-00998").regNo)
    }
}
