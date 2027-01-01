package com.seonology.journey.feature.ledger

import com.seonology.journey.api.model.PriceHistory
import com.seonology.journey.api.model.PricePoint
import com.seonology.journey.api.model.Settlement
import com.seonology.journey.api.model.SettlementPerson
import com.seonology.journey.api.model.SettlementPreview
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.Spending
import com.seonology.journey.core.sync.Entities
import kotlinx.serialization.json.JsonPrimitive
import java.time.Instant
import java.time.LocalDate
import java.time.YearMonth
import com.seonology.journey.api.model.Money as ApiMoney

/** 화면 시험의 지어낸 자료. 날짜가 지나도 그림이 바뀌지 않도록 지난 해의 날짜를 쓴다. */
internal class LedgerSamples(ja: Boolean = false) {
    private val f = LedgerFixtures(ja)
    private val today: LocalDate = LocalDate.of(2020, 12, 14)
    private val fetchedAt = Instant.parse("2020-12-14T03:00:00Z").toEpochMilli()
    val book = f.book

    private val lunch = f.row("1", f.t("골목 식당", "路地裏の食堂"), 3_400, trip = "t1", shares = SHARES)
    private val market = f.row(
        "2", f.t("역앞 시장", "駅前市場"), 5_200, "grocery", "2020-12-13",
        splits = """[{"id":"s1","category_id":"grocery","amount_minor":4000,"currency":"JPY","base_minor_jpy":4000},
            {"id":"s2","category_id":"move","amount_minor":1200,"currency":"JPY","base_minor_jpy":1200}]""",
    )
    private val hotel = f.row("3", f.t("바다 숙소", "海の宿"), 123_000, on = "2020-12-13", currency = "KRW", jpy = 12_947, account = "bank")
    private val refund = f.row("4", f.t("골목 서점", "路地裏の書店"), 1_800, on = "2020-12-12", type = "refund")
    private val secret = f.row("5", f.t("선물 가게", "ギフト店"), 9_000, on = "2020-12-12", private = true)
    private val rows = listOf(lunch, market, hotel, refund, secret)

    private val conflict = LedgerProblem("o1", Entities.TRANSACTION, "1", conflict = true, diffs = listOf(LedgerDiff("category_id", JsonPrimitive("food"), JsonPrimitive("move"))))
    private val budgets: List<BudgetRow> = listOf(
        LedgerFixtures.budget(null, 300_000, carried = 12_000), LedgerFixtures.budget("food", 60_000), LedgerFixtures.budget("move", 10_000), LedgerFixtures.budget("food", 20_000, owner = "a"),
    )
    private val figures = MonthFigures(
        spent = 152_600, income = 420_000, spentToday = 3_400, spending = Spending(72_600, 80_000),
        categories = listOf(CategoryTotal("rent", 80_000, 1), CategoryTotal("food", 41_000, 12), CategoryTotal("grocery", 17_600, 6), CategoryTotal("move", 14_000, 9)),
        budgets = budgets, pace = PastSpendingPace(4_800, 3), snapshot = MonthSnapshot(LedgerFixtures.summary(expense = 152_600), fetchedAt),
    )

    val home = LedgerHomeState(book, today, YearMonth.of(2020, 12), figures, rows, reviews = 2, problems = listOf(conflict))
    val transactions = TransactionsState(
        book, TransactionFilter(), LedgerPeriods.month(YearMonth.of(2020, 12), 1), TransactionList.days(rows, TransactionFilter()), today, hiddenCount = 3,
    )
    val detail = TransactionDetailState(book, lunch, f.transaction(lunch), problems = listOf(conflict))
    val foreignDetail = f.row(
        "6", f.t("시장 분식", "市場の軽食"), 12_300, currency = "KRW", jpy = 1_295, account = "gone",
        more = ""","original":{"minor":-12300,"currency":"KRW"},"fx_rate":"0.105263157894","fx_date":"2020-12-11"""",
    ).let { TransactionDetailState(book, it, f.transaction(it)) }
    val entry = ExpenseEntryState(
        book, EntryForm(amount = "12300", currency = "KRW", merchant = f.t("골목 식당", "路地裏の食堂"), categoryId = "food"), openedAt = Instant.parse("2020-12-14T03:10:00Z"),
        deviceZone = "Asia/Tokyo", estimate = 1_323,
    )
    val budget = BudgetsState(book, today, YearMonth.of(2020, 12), figures)
    val settlement = SettlementState(
        book, today, LedgerPeriod(LocalDate.of(2020, 12, 1), today),
        Loadable.Loaded(
            SettlementPreview(
                "2020-12-01", "2020-12-14", 18_300, listOf(SettlementPerson("a", 72_600, 54_300, 0), SettlementPerson("b", 36_000, 54_300, -5_000)), 2, fromSub = "b", toSub = "a",
            ),
        ),
        listOf(Settlement("s1", "2020-11-01", "2020-11-30", "a", "b", 7_200, "2020-12-01T00:00:00Z")),
    )
    val accounts = AccountsState(book)
    val rules = RulesState(
        book, listOf(LedgerFixtures.rule("r1", f.t("골목", "路地裏"), "food"), LedgerFixtures.rule("r2", f.t("역앞", "駅前"), "move", "prefix", "learned", enabled = false)),
    )
    val prices = PriceHistoryState(
        f.t("우유", "牛乳"),
        Loadable.Loaded(
            listOf(
                PricePoint("2020-12-13", ApiMoney(238, "JPY"), "p1", f.t("역앞 시장", "駅前市場"), "24 JPY/100ml"),
                PricePoint("2020-11-28", ApiMoney(218, "JPY"), "p2", f.t("동네 가게", "近所の店"), "22 JPY/100ml"),
            ).let { listOf(PriceHistory(f.t("우유 1L", "牛乳 1L"), it, it.last())) },
        ),
    )
    val household = HouseholdState(book.copy(household = f.household("custom", 6_050)))

    private companion object {
        const val SHARES = """[{"user_sub":"a","share_bps":5000,"owed_minor_jpy":1700},{"user_sub":"b","share_bps":5000,"owed_minor_jpy":1700}]"""
    }
}
