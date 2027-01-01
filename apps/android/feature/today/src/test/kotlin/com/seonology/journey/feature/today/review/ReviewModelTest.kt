package com.seonology.journey.feature.today.review

import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.today.review.ReviewFixtures.EATOUT
import com.seonology.journey.feature.today.review.ReviewFixtures.GROCERY
import com.seonology.journey.feature.today.review.ReviewFixtures.LIVING
import com.seonology.journey.feature.today.review.ReviewFixtures.ME
import com.seonology.journey.feature.today.review.ReviewFixtures.PAID
import com.seonology.journey.feature.today.review.ReviewFixtures.PARTNER
import com.seonology.journey.feature.today.review.ReviewFixtures.SALARY
import com.seonology.journey.feature.today.review.ReviewFixtures.TRANSPORT
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.Base64

class ReviewModelTest {
    private val fixtures = ReviewFixtures

    private fun entry(payload: String, total: Long? = 1200, issuedOn: String? = "2027-01-05") = ReviewModel.entries(
        ReviewSource(
            receipts = listOf(fixtures.receiptRow(payload, total, issuedOn = issuedOn)), categories = fixtures.categories,
            frequent = listOf(SALARY, TRANSPORT, GROCERY, EATOUT),
        ),
    ).single()

    private fun confirm(payload: String, choice: ReviewChoice = ReviewChoice(), byItem: Boolean = true): JsonObject =
        ReviewModel.confirmation(checkNotNull(ReviewModel.decode(payload)), choice, byItem)

    private fun json(value: String) = JsonPrimitive(value)

    @Test
    fun `영수증과 거래와 실패한 인식을 오래된 것부터 모은다`() {
        val entries = ReviewModel.entries(
            ReviewSource(
                receipts = listOf(fixtures.receiptRow()), scans = listOf(fixtures.scanRow(), fixtures.scanRow("reading").copy(id = "reading")),
                transactions = listOf(fixtures.transactionRow()), categories = fixtures.categories, me = ME,
            ),
        )
        assertEquals(listOf(ReviewType.RECEIPT, ReviewType.FAILED, ReviewType.TRANSACTION), entries.map { it.type })
        assertEquals(Money(1200, "JPY"), entries[0].amount)
        assertEquals("https://files.example/1", entries[0].image?.data)
        assertEquals("IMAGE_UNREADABLE", entries[1].failureCode)
        assertEquals(Money(800, "JPY"), entries[2].amount)
    }

    @Test
    fun `영수증이 붙은 거래는 영수증으로만 보여 준다`() {
        val entries = ReviewModel.entries(
            ReviewSource(
                receipts = listOf(fixtures.receiptRow(fixtures.receipt(transactionId = PAID), transactionId = PAID)),
                transactions = listOf(fixtures.transactionRow()), categories = fixtures.categories,
            ),
        )
        assertEquals(listOf(ReviewType.RECEIPT), entries.map { it.type })
    }

    @Test
    fun `서버가 오래 걸린다고 알려 준 인식도 실패로 보여 준다`() {
        val source = ReviewSource(scans = listOf(fixtures.scanRow("reading")), failures = mapOf(fixtures.SCAN to "https://files.example/scan"))
        assertEquals("https://files.example/scan", ReviewModel.entries(source).single().image?.data)
    }

    @Test
    fun `분류 후보는 읽은 분류가 먼저이고 자주 쓴 지출 분류로 세 개를 채운다`() {
        val entry = entry(fixtures.receipt())
        assertEquals(listOf(GROCERY, LIVING, TRANSPORT), entry.categories)
        assertTrue(entry.splitByItem)
        assertNull(entry.defaultCategory)
        val single = entry(fixtures.receipt(items = listOf(fixtures.item(1, 1200, LIVING))))
        assertEquals(LIVING, single.defaultCategory)
    }

    @Test
    fun `거래는 지금의 분류 다음에 가게의 분류를 보여 준다`() {
        val payload = fixtures.transaction().replace("\"merchant_name\"", "\"merchant_id\":\"shop\",\"merchant_name\"")
        val entry = ReviewModel.entries(
            ReviewSource(
                transactions = listOf(fixtures.transactionRow(payload)), categories = fixtures.categories,
                merchants = listOf(MerchantRow("shop", "ハルカ食堂", null, "", null, GROCERY, "{}")),
            ),
        ).single()
        assertEquals(listOf(EATOUT, GROCERY), entry.categories)
        assertEquals(EATOUT, entry.defaultCategory)
    }

    @Test
    fun `내세와 외세는 하나만 맞으면 의심하지 않는다`() {
        val passed = """[{"code":"included","passed":true,"expected_minor":1200,"actual_minor":1200},
            {"code":"excluded","passed":false,"expected_minor":1300,"actual_minor":1200}]"""
        assertTrue(entry(fixtures.receipt(checks = passed)).suspects.isEmpty())
        val failed = """[{"code":"included","passed":false,"expected_minor":1197,"actual_minor":1200}]"""
        val entry = entry(fixtures.receipt(checks = failed))
        assertEquals(setOf(Suspect.TOTAL), entry.suspects)
        assertEquals(Money(3, "JPY"), entry.gap)
        assertTrue(entry(fixtures.receipt(checks = failed, taxMode = "mixed")).suspects.isEmpty())
    }

    @Test
    fun `읽기 어려운 칸의 경로를 화면의 칸으로 바꾼다`() {
        val unsure = """["receipts[0].issued_date","items[3].amount","merchant","phone"]"""
        assertEquals(setOf(Suspect.MERCHANT, Suspect.DATE, Suspect.ITEMS), entry(fixtures.receipt(unsure = unsure)).suspects)
    }

    @Test
    fun `합계를 읽지 못하면 확정할 수 없다`() {
        val entry = entry(fixtures.receipt(total = null, issuedOn = null), total = null, issuedOn = null)
        assertFalse(entry.canConfirm)
        assertEquals(setOf(Suspect.DATE, Suspect.TOTAL), entry.suspects)
    }

    @Test
    fun `상대에게 물어본 거래는 빼고 상대가 물어본 거래는 표시한다`() {
        fun list(reviewer: String?, me: String? = ME, private: Boolean = false) = ReviewModel.entries(
            ReviewSource(transactions = listOf(fixtures.transactionRow(fixtures.transaction(reviewer = reviewer), private)), me = me),
        )
        assertTrue(list(PARTNER).isEmpty())
        assertTrue(list(ME).single().askedMe)
        assertEquals(PARTNER, list(null).single().partner)
        assertNull(list(null, private = true).single().partner) // 개인 거래는 상대에게 보이지 않는다
        assertNull(list(PARTNER, me = null).single().partner) // 내가 누구인지 모르면 묻지 않는다
    }

    @Test
    fun `확정은 품목마다 나누고 합계만 저장하면 나누지 않는다`() {
        val split = confirm(fixtures.receipt())
        assertEquals(JsonPrimitive(true), split["split_by_item"])
        assertNull(split["category_id"])
        assertEquals(json(fixtures.ACCOUNT), split["account_id"])
        assertNull(split["transaction_id"])

        val total = confirm(fixtures.receipt(), byItem = false)
        assertEquals(JsonPrimitive(false), total["split_by_item"])
        assertEquals(json(GROCERY), total["category_id"])
    }

    @Test
    fun `분류를 고르면 그 분류 하나로 저장한다`() {
        val body = confirm(fixtures.receipt(), ReviewChoice(categoryId = EATOUT))
        assertEquals(JsonPrimitive(false), body["split_by_item"])
        assertEquals(json(EATOUT), body["category_id"])
    }

    @Test
    fun `분류가 없는 품목이 있으면 제안한 분류를 함께 보낸다`() {
        val body = confirm(fixtures.receipt(items = listOf(fixtures.item(1, 700, LIVING), fixtures.item(2, 500, null))))
        assertEquals(JsonPrimitive(true), body["split_by_item"])
        assertEquals(json(GROCERY), body["category_id"])
    }

    @Test
    fun `이미 연결된 거래의 번호는 항상 보낸다`() {
        val linked = confirm(fixtures.receipt(state = "total_only", transactionId = PAID), ReviewChoice(link = false))
        assertEquals(json(PAID), linked["transaction_id"])
        assertNull(linked["account_id"])
    }

    @Test
    fun `같은 결제로 보이는 거래에 연결하거나 새 거래로 저장한다`() {
        val matches = """[{"transaction_id":"$PAID","score":72,"booked_on":"2027-01-05","total":{"minor":1200,"currency":"JPY"}}]"""
        val payload = fixtures.receipt(matches = matches)
        assertEquals(PAID, entry(payload).match?.transactionId)
        assertEquals(json(PAID), confirm(payload)["transaction_id"])
        assertNull(confirm(payload, ReviewChoice(link = false))["transaction_id"])
    }

    @Test
    fun `나만 보는 영수증은 개인 지출로 저장한다`() {
        assertEquals(json("personal"), confirm(fixtures.receipt(visibility = "private"))["scope"])
    }

    @Test
    fun `토큰에서 식별자를 읽고 읽을 수 없는 토큰은 무시한다`() {
        val claims = Base64.getUrlEncoder().withoutPadding().encodeToString("""{"sub":"$ME"}""".toByteArray())
        assertEquals(ME, subjectOf("header.$claims.signature"))
        assertNull(subjectOf("opaque"))
        assertNull(subjectOf(null))
        assertNotNull(ReviewModel.decode(fixtures.receipt()))
    }

    @Test
    fun `방문은 저장할 수 있는 후보만 세 곳까지 보여 주고 첫 후보를 고른다`() {
        val entry = ReviewModel.entries(ReviewSource(visits = listOf(fixtures.visitRow()))).single()
        assertEquals(listOf(fixtures.PLACE, fixtures.OTHER_PLACE), entry.visit?.places?.map { it.id }) // Google에만 있는 곳은 뺀다
        assertEquals("12:30" to "2027-01-05", entry.visit?.time to entry.date)
        assertEquals(fixtures.PLACE, entry.place(ReviewChoice())?.id)
        assertNull(entry.title)
        val known = ReviewModel.entries(ReviewSource(visits = listOf(fixtures.visitRow(fixtures.visit(placeId = "known", placeName = "단골집"), "known", "단골집")))).single()
        assertEquals("known", known.place(ReviewChoice())?.id)
        assertEquals(3, known.visit?.places?.size)
        val empty = ReviewModel.entries(ReviewSource(visits = listOf(fixtures.visitRow(fixtures.visit(candidates = false))))).single()
        assertNull(empty.place(ReviewChoice()))
    }

    @Test
    fun `장소를 못 찾은 일정은 현지 날짜로 보여 주고 장소를 정하면 뺀다`() {
        val entry = ReviewModel.entries(ReviewSource(cards = listOf(fixtures.cardPlace()))).single()
        assertEquals(listOf(ReviewType.CARD_PLACE, "바닷가 점심", "2027-01-11", "trip"), listOf(entry.type, entry.title, entry.date, entry.tripId))
        assertFalse(entry.canConfirm)
        assertTrue(ReviewModel.entries(ReviewSource(cards = listOf(fixtures.cardPlace(lat = 30.0)))).isEmpty())
    }
}
