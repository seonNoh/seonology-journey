package com.seonology.journey.core.sync

import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.FxRateRow
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.model.FieldMerge
import com.seonology.journey.core.model.Money
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** 고친 거래의 계정별, 분류별 금액. 모든 결과에서 엔 금액의 합이 0인지 함께 확인한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class TransactionAmountsTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val store = TransactionStore(db.transactions(), db.accounts(), JpyConverter(db.fxRates()))

    @Before
    fun start() = runBlocking {
        val accounts = LedgerAccountStore(db.accounts())
        accounts.put("card", parse("""{"name":"카드","kind":"credit_card","currency":"JPY","owner_sub":"a","fx_fee_bps":363}"""))
        accounts.put("cash", parse("""{"name":"현금","kind":"cash","currency":"JPY","owner_sub":"b"}"""))
        accounts.put("won", parse("""{"name":"원화 지갑","kind":"cash","currency":"KRW","owner_sub":"a"}"""))
        accounts.put("point", parse("""{"name":"포인트","kind":"points","currency":"JPY"}"""))
        db.fxRates().save(listOf(FxRateRow("KRW", "JPY", "2027-01-05", "0.12137837", "ecb", 1), FxRateRow("JPY", "USD", "2027-01-05", "0.00615110", "ecb", 1)))
    }

    @After
    fun close() = db.close()

    private suspend fun create(type: String, minor: Long, currency: String, account: String, category: String = "food"): JsonObject {
        val change = LedgerEdits.createTransaction(
            parse("""{"type":"$type","occurred_at":"2027-01-10T12:00:00+09:00","occurred_tz":"Asia/Tokyo","total":{"minor":$minor,"currency":"$currency"},"account_id":"$account","category_id":"$category"}"""),
            "tx",
        )
        store.put("tx", FieldMerge.overlay(change.shown, change.body))
        return saved()
    }

    private suspend fun edit(fields: String): JsonObject {
        store.put("tx", FieldMerge.overlay(store.get("tx")!!, parse(fields)))
        return saved()
    }

    private suspend fun server(payload: String): JsonObject {
        store.put("tx", store.normalize(parse(payload)))
        return saved()
    }

    private suspend fun saved(): JsonObject {
        val sum = db.transactions().entries("tx").sumOf { it.baseMinorJpy } + db.transactions().splits("tx").sumOf { it.baseMinorJpy }
        assertEquals("계정 쪽과 분류 쪽의 합", 0L, sum)
        return store.get("tx")!!
    }

    private suspend fun entries() = db.transactions().entries("tx").map { Triple(it.accountId, it.amountMinor, it.baseMinorJpy) }
    private suspend fun splits() = db.transactions().splits("tx").map { Triple(it.categoryId, it.amountMinor, it.baseMinorJpy) }

    @Test
    fun `엔 카드로 낸 원화 지출은 해외 수수료를 더해 추정한다`() = runBlocking {
        val saved = create("expense", 48_000, "KRW", "card")
        assertEquals(6_038L, saved.long("base_minor_jpy"))
        assertEquals(listOf(Triple("card", -6_038L, -6_038L)), entries())
        assertEquals(listOf(Triple("food", 48_000L, 6_038L)), splits())
        val row = db.transactions().find("tx")!!
        assertEquals(listOf(48_000L, "KRW", true), listOf(row.originalMinor, row.originalCurrency, row.estimated))
    }

    @Test
    fun `원화 지갑으로 내면 수수료 없이 원화로 빠진다`() = runBlocking {
        create("expense", 48_000, "KRW", "won")
        assertEquals(listOf(Triple("won", -48_000L, -5_826L)), entries())
        val row = db.transactions().find("tx")!!
        assertEquals(null to false, row.originalMinor to row.estimated)
        edit("""{"account_id":"card"}""")
        assertEquals(listOf(Triple("card", -6_038L, -6_038L)), entries())
        assertEquals(listOf(Triple("food", 48_000L, 6_038L)), splits())
    }

    @Test
    fun `서버가 확정한 외화 거래는 금액만 고치면 그 환율을 유지하고 분류만 고치면 엔 금액을 바꾸지 않는다`() = runBlocking {
        val payload = """{"type":"expense","total":{"minor":48000,"currency":"KRW"},"base_minor_jpy":6000,"booked_on":"2027-01-10",
            "entries":[{"id":"e","account_id":"card","amount_minor":-6000,"original":{"minor":-48000,"currency":"KRW"},"base_minor_jpy":-6000,"fx_rate":"0.125","fx_date":"2027-01-10","amount_state":"final"}],
            "splits":[{"id":"s","category_id":"food","amount_minor":48000,"currency":"KRW","base_minor_jpy":6000}]}"""
        val received = server(payload)
        assertEquals(parse(payload)["entries"], received["entries"])
        assertEquals("0.125", edit("""{"category_id":"home"}""").children("entries").single().text("fx_rate"))
        assertEquals(listOf(Triple("home", 48_000L, 6_000L)), splits())
        edit("""{"total":{"minor":24000,"currency":"KRW"}}""")
        assertEquals(listOf(Triple("card", -3_000L, -3_000L)), entries())
        // 1원만 달라 엔 금액이 같아도 원화 금액은 바뀐다.
        edit("""{"total":{"minor":24001,"currency":"KRW"}}""")
        assertEquals(listOf(Triple("home", 24_001L, 3_000L)), splits())
        edit("""{"total":{"minor":3000,"currency":"JPY"}}""")
        assertEquals(listOf(Triple("card", -3_000L, -3_000L)) to listOf(Triple("home", 3_000L, 3_000L)), entries() to splits())
        assertNull(db.transactions().find("tx")?.originalMinor)
    }

    @Test
    fun `환불과 수입은 부호가 반대이고 종류를 바꾸면 부호도 바뀐다`() = runBlocking {
        create("refund", 1_000, "JPY", "card")
        assertEquals(listOf(Triple("card", 1_000L, 1_000L)) to listOf(Triple("food", -1_000L, -1_000L)), entries() to splits())
        edit("""{"type":"expense"}""")
        assertEquals(listOf(Triple("card", -1_000L, -1_000L)) to listOf(Triple("food", 1_000L, 1_000L)), entries() to splits())
        create("income", 300_000, "JPY", "cash", "salary")
        assertEquals(listOf(Triple("cash", 300_000L, 300_000L)) to listOf(Triple("salary", -300_000L, -300_000L)), entries() to splits())
    }

    @Test
    fun `나눈 분류와 여러 계정은 금액을 고치면 비율을 유지하고 남는 1엔은 큰 쪽에 넣는다`() = runBlocking {
        server(
            """{"type":"expense","total":{"minor":1000,"currency":"JPY"},"base_minor_jpy":1000,
            "entries":[{"id":"1","account_id":"card","amount_minor":-900,"base_minor_jpy":-900,"amount_state":"final"},{"id":"2","account_id":"point","amount_minor":-100,"base_minor_jpy":-100,"amount_state":"final"}],
            "splits":[{"id":"3","category_id":"food","amount_minor":700,"currency":"JPY","base_minor_jpy":700},{"id":"4","category_id":"home","amount_minor":300,"currency":"JPY","base_minor_jpy":300}],
            "shares":[{"user_sub":"a","share_bps":5000,"owed_minor_jpy":500},{"user_sub":"b","share_bps":5000,"owed_minor_jpy":500}]}""",
        )
        val saved = edit("""{"total":{"minor":1001,"currency":"JPY"}}""")
        assertEquals(listOf(Triple("card", -901L, -901L), Triple("point", -100L, -100L)), entries())
        assertEquals(listOf(Triple("food", 701L, 701L), Triple("home", 300L, 300L)), splits())
        assertEquals(1_001L, saved.children("shares").sumOf { it.long("owed_minor_jpy")!! })
        // 계정 하나로 바꾸면 한 줄이 된다. 나머지 1엔은 낸 사람이 부담한다.
        val single = edit("""{"account_id":"cash"}""")
        assertEquals(listOf(Triple("cash", -1_001L, -1_001L)), entries())
        assertEquals(1_001L, single.children("shares").sumOf { it.long("owed_minor_jpy")!! })
        assertEquals(listOf(501L, 500L), edit("""{"account_id":"card","shares":[{"user_sub":"a","share_bps":5000},{"user_sub":"b","share_bps":5000}]}""").children("shares").map { it.long("owed_minor_jpy") })
    }

    @Test
    fun `분류를 나눠 입력하면 원화 거래의 엔 금액도 빠짐없이 나눈다`() = runBlocking {
        create("expense", 48_000, "KRW", "card")
        edit("""{"splits":[{"category_id":"food","amount_minor":16000},{"category_id":"home","amount_minor":32000}]}""")
        assertEquals(listOf(Triple("food", 16_000L, 2_012L), Triple("home", 32_000L, 4_026L)), splits())
    }

    @Test
    fun `환전은 실제로 바꾼 엔 금액을 쓰고 카드 대금은 두 계정 사이의 이체이다`() = runBlocking {
        val transfer = LedgerEdits.createTransaction(
            parse("""{"type":"transfer","occurred_at":"2027-01-10T12:00:00+09:00","occurred_tz":"Asia/Tokyo","total":{"minor":5000,"currency":"JPY"},"entries":[{"account_id":"cash","amount_minor":-5000},{"account_id":"won","amount_minor":41000}]}"""),
            "tx",
        )
        store.put("tx", FieldMerge.overlay(transfer.shown, transfer.body))
        assertEquals(5_000L, saved().long("base_minor_jpy"))
        assertEquals(listOf(Triple("cash", -5_000L, -5_000L), Triple("won", 41_000L, 5_000L)), entries())
        edit("""{"entries":[{"account_id":"cash","amount_minor":-5110},{"account_id":"won","amount_minor":41000}],"splits":[{"category_id":"fee","amount_minor":110}]}""")
        assertEquals(listOf(Triple("cash", -5_110L, -5_110L), Triple("won", 41_000L, 5_000L)), entries())
        assertEquals(listOf(Triple("fee", 110L, 110L)), splits())
    }

    @Test
    fun `시각을 고치면 거래한 곳의 날짜로 월 합계의 기준이 바뀐다`() = runBlocking {
        create("expense", 100, "JPY", "cash")
        assertEquals("2027-02-01", edit("""{"occurred_at":"2027-01-31T15:10:00Z"}""").text("booked_on"))
        assertEquals("2027-01-31", edit("""{"occurred_tz":"Europe/Paris"}""").text("booked_on"))
        assertEquals("2027-01-31", db.transactions().find("tx")?.bookedOn)
    }

    @Test
    fun `환율이 없어도 저장하고 있으면 양쪽 방향의 환율을 모두 쓴다`() = runBlocking {
        val converter = JpyConverter(db.fxRates())
        assertNull(converter.toJpy(Money(1_000, "TWD"), "2027-01-10"))
        assertEquals(2_106L, converter.toJpy(Money(1_250, "USD"), "2027-01-10", 363)) // 12.50 / 0.00615110 × 1.0363
        assertEquals(500L, converter.toJpy(Money(500, "JPY"), "2027-01-10", 363))
        create("expense", 1_000, "TWD", "card")
        val row = db.transactions().find("tx")!!
        assertEquals(listOf(0L, 1_000L, "TWD", true), listOf(row.baseMinorJpy, row.totalMinor, row.currency, row.estimated))
        assertEquals(1_000L, splits().single().second)
        // 환율을 받은 뒤에 금액을 고치면 엔 금액도 구한다.
        db.fxRates().save(listOf(FxRateRow("JPY", "TWD", "2027-01-08", "0.2", "ecb", 1)))
        edit("""{"total":{"minor":2000,"currency":"TWD"}}""")
        assertEquals(listOf(Triple("card", -104L, -104L)) to listOf(Triple("food", 2_000L, 104L)), entries() to splits()) // 20 / 0.2 × 1.0363 = 103.63
    }
}
