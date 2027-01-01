package com.seonology.journey.feature.ledger

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import com.seonology.journey.api.model.Budget
import com.seonology.journey.api.model.BudgetInput
import com.seonology.journey.api.model.BudgetReplaceRequest
import com.seonology.journey.api.model.LedgerSummary
import com.seonology.journey.core.database.AccountDao
import com.seonology.journey.core.database.BudgetDao
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.database.CategoryDao
import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.FxRateDao
import com.seonology.journey.core.database.FxRateRow
import com.seonology.journey.core.database.HouseholdSettingsDao
import com.seonology.journey.core.database.LedgerSnapshotDao
import com.seonology.journey.core.database.LedgerSnapshotRow
import com.seonology.journey.core.database.Spending
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.YearMonth
import javax.inject.Inject
import javax.inject.Singleton

/** 화면을 떠나 작업이 취소된 것은 실패로 보지 않는다. */
internal suspend fun <T> attempt(block: suspend () -> T): Result<T> = try {
    Result.success(block())
} catch (e: CancellationException) {
    throw e
} catch (e: Exception) {
    Result.failure(e)
}

/** 인터넷에 연결되어 있는지. 화면이 보이는 동안만 확인한다. */
class LedgerConnection @Inject constructor(@ApplicationContext private val context: Context) {
    val online: Flow<Boolean> = callbackFlow {
        val manager = context.getSystemService(ConnectivityManager::class.java)
        fun now() = manager.getNetworkCapabilities(manager.activeNetwork)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) == true
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                trySend(true)
            }

            override fun onLost(network: Network) {
                trySend(now())
            }
        }
        trySend(now())
        manager.registerDefaultNetworkCallback(callback)
        awaitClose { manager.unregisterNetworkCallback(callback) }
    }.distinctUntilChanged()
}

/** 오늘 날짜. 자정이 지나면 바뀐다. */
internal fun today(): Flow<LocalDate> = flow {
    while (true) {
        emit(LocalDate.now())
        delay(60_000)
    }
}.distinctUntilChanged()

/** 서버가 계산한 한 달의 요약과 받은 시각 */
data class MonthSnapshot(val summary: LedgerSummary, val fetchedAt: Long)

/** 한 달의 합계. 서버의 요약을 뺀 모든 값을 휴대폰에서 더한다. */
data class MonthFigures(
    val spent: Long = 0,
    val income: Long = 0,
    val spentToday: Long = 0,
    val spending: Spending = Spending(0, 0),
    val categories: List<CategoryTotal> = emptyList(),
    val budgets: List<BudgetRow> = emptyList(),
    val pace: PastSpendingPace = PastSpendingPace(),
    val snapshot: MonthSnapshot? = null,
)

/** 가계부의 여러 화면이 함께 쓰는 읽기와 저장. 합계는 Room에서 구하고, 서버의 요약과 환율은 받아서 Room에 넣는다. */
class LedgerData @Inject constructor(
    settings: UserSettingsDao,
    categories: CategoryDao,
    accounts: AccountDao,
    household: HouseholdSettingsDao,
    trips: TripDao,
    private val transactions: TransactionDao,
    private val snapshots: LedgerSnapshotDao,
    private val rates: FxRateDao,
    private val budgets: BudgetDao,
    private val api: LedgerApi,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
) {
    val book: Flow<LedgerBook> = combine(
        settings.observe(), categories.observeAll(), accounts.observeAll(), household.observe(), trips.observeAll(),
    ) { me, categoryRows, accountRows, settingsRow, tripRows -> LedgerBook(me?.id, categoryRows, accountRows, settingsRow, tripRows) }
        .distinctUntilChanged()

    /** 화면 자료와 보낼 요청을 함께 저장한다. 인터넷이 없어도 합계가 바로 바뀐다. */
    suspend fun save(vararg changes: LocalChange) {
        changes.forEach { engine.save(it) }
        trigger.request()
    }

    suspend fun choose(opId: String, id: String, keepMine: Boolean) {
        engine.choose(opId, id, keepMine)
        trigger.request()
    }

    suspend fun discard(opId: String, id: String) {
        engine.discard(opId, id)
        trigger.request()
    }

    fun requestSync() = trigger.request()

    fun month(month: YearMonth, book: LedgerBook, today: LocalDate): Flow<MonthFigures> {
        val period = LedgerPeriods.month(month, book.startDay)
        val (from, to) = "${period.from}" to "${period.to}"
        val past = (3L downTo 1L).map { LedgerPeriods.month(month.minusMonths(it), book.startDay) }
        val sums = combine(
            transactions.observeSpent(from, to), transactions.observeIncome(from, to), transactions.observeDayTotals(from, to),
            transactions.observeSpending(from, to), transactions.observeCategoryTotals(from, to),
        ) { spent, income, days, spending, categories ->
            MonthFigures(spent, income, days.find { it.date == "$today" }?.spentMinorJpy ?: 0, spending, categories)
        }
        return combine(
            sums, budgets.observeMonth("${month.atDay(1)}"), snapshot(month),
            transactions.observe("${past.first().from}", "${past.last().to}").map { BudgetModel.pace(it, past, book) }.distinctUntilChanged(),
        ) { figures, rows, snapshot, pace -> figures.copy(budgets = rows, snapshot = snapshot, pace = pace) }
    }

    /** [month] 앞 세 달의 분류별 지출 */
    suspend fun pastCategories(month: YearMonth, startDay: Int): List<List<CategoryTotal>> = (1L..3L).map {
        val period = LedgerPeriods.month(month.minusMonths(it), startDay)
        transactions.observeCategoryTotals("${period.from}", "${period.to}").first()
    }

    suspend fun budgetRows(month: YearMonth): List<BudgetRow> = budgets.observeMonth("${month.atDay(1)}").first()

    /**
     * 그달의 예산을 통째로 바꾼다. 온라인에서만 된다. 응답을 바로 Room에 넣어, 이어서 고칠 때 지금의 예산을 기준으로 보낸다.
     * [following]이면 뒤의 11개월에도 저장하고, 그 달들은 변경 받기에서 들어온다.
     */
    suspend fun replaceBudgets(month: YearMonth, next: List<BudgetInput>, following: Boolean = false): Result<Unit> = attempt {
        val first = "${month.atDay(1)}"
        val page = api.replaceBudgets(BudgetReplaceRequest(next, month = first, copyToFollowing = true.takeIf { following }))
        val rows = page.items.filter { it.month == first }.map { it.row() }
        val kept = rows.map { it.id }.toSet()
        budgetRows(month).filter { it.id !in kept }.forEach { budgets.delete(it.id) }
        rows.forEach { budgets.save(it) }
        trigger.request()
    }

    private fun Budget.row() = BudgetRow(
        id = id, kind = kind.value, month = month, tripId = tripId, categoryId = categoryId, ownerSub = ownerSub, amountMinor = amount.minor,
        currency = amount.currency, rollover = rollover.value, carriedMinor = carriedMinor, payload = ApiJson.encodeToString(this),
    )

    fun snapshot(month: YearMonth): Flow<MonthSnapshot?> = snapshots.observe(LedgerSnapshotRow.MONTH, "$month")
        .map { row -> if (row == null) null else decode<LedgerSummary>(row.payload)?.let { MonthSnapshot(it, row.fetchedAt) } }

    /** 정기 지출, 예약금, 상대의 개인 거래 수는 휴대폰에 없어 서버의 요약을 받아 둔다. */
    suspend fun refreshMonth(month: YearMonth, startDay: Int): Boolean = attempt {
        val summary = api.summary("$month")
        val period = LedgerPeriods.month(month, startDay)
        val spent = transactions.observeSpent("${period.from}", "${period.to}").first()
        snapshots.save(LedgerSnapshotRow(LedgerSnapshotRow.MONTH, "$month", ApiJson.encodeToString(summary), spent, System.currentTimeMillis()))
    }.isSuccess

    /** 인터넷 없이 외화를 환산할 환율. 주말에는 직전 고시일의 값이 온다. */
    suspend fun refreshRates(today: LocalDate): Boolean = attempt {
        val received = api.fxRates("$today", Money.JPY, Currencies.QUOTED.joinToString(","))
        val now = System.currentTimeMillis()
        rates.save(received.rates.map { (quote, rate) -> FxRateRow(received.base, quote, received.date, rate, received.source, now) })
        rates.deleteBefore("${today.minusYears(1)}")
    }.isSuccess
}

/** 지우기를 기다리는 거래. [count]가 2 이상이면 여러 건이다. */
data class RemovedTransactions(val key: Long, val ids: Set<String>, val title: String?) {
    val count: Int get() = ids.size
}

/**
 * 5초 동안 되돌릴 수 있는 삭제. 상세 화면에서 지우고 목록으로 돌아와도 알림이 이어진다.
 * 그동안은 화면에서만 숨기고, 앱이 꺼지면 지우지 않은 것으로 남는다.
 */
@Singleton
class LedgerTrash internal constructor(private val data: LedgerData, private val scope: CoroutineScope) {
    @Inject
    constructor(data: LedgerData) : this(data, CoroutineScope(SupervisorJob() + Dispatchers.Default))

    private var timer: Job? = null
    private var lastKey = 0L

    private val _current = MutableStateFlow<RemovedTransactions?>(null)
    val current: StateFlow<RemovedTransactions?> = _current.asStateFlow()

    private val _hidden = MutableStateFlow<Set<String>>(emptySet())
    val hidden: StateFlow<Set<String>> = _hidden.asStateFlow()

    @Synchronized
    fun remove(ids: Set<String>, title: String?) {
        if (ids.isEmpty()) return
        _current.value?.let(::finish) // 새로 지우면 앞의 것은 바로 확정한다
        val item = RemovedTransactions(++lastKey, ids, title)
        _hidden.update { it + ids }
        _current.value = item
        timer = scope.launch {
            delay(UNDO_MILLIS)
            expire(item.key)
        }
    }

    @Synchronized
    fun undo(key: Long) {
        val item = _current.value?.takeIf { it.key == key } ?: return
        timer?.cancel()
        _current.value = null
        _hidden.update { it - item.ids }
    }

    @Synchronized
    private fun expire(key: Long) {
        _current.value?.takeIf { it.key == key }?.let(::finish)
    }

    private fun finish(item: RemovedTransactions) {
        _current.value = null
        // 이 함수를 부른 타이머가 취소돼도 삭제는 끝까지 한다.
        scope.launch {
            val _ = attempt { data.save(*item.ids.map(LedgerEdits::deleteTransaction).toTypedArray()) }
            _hidden.update { it - item.ids }
        }
    }
}
