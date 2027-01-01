package com.seonology.journey

import android.os.SystemClock
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.feature.ledger.AccountsKey
import com.seonology.journey.feature.ledger.BudgetsKey
import com.seonology.journey.feature.ledger.ExpenseEntryKey
import com.seonology.journey.feature.ledger.HouseholdSettingsKey
import com.seonology.journey.feature.ledger.LedgerKey
import com.seonology.journey.feature.ledger.PriceHistoryKey
import com.seonology.journey.feature.ledger.ReceiptKey
import com.seonology.journey.feature.ledger.RulesKey
import com.seonology.journey.feature.ledger.SettlementKey
import com.seonology.journey.feature.ledger.TransactionKey
import com.seonology.journey.feature.settings.UserPreferences
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.review.ReviewKey
import com.seonology.journey.feature.trips.TripExpensesKey
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

/** 잠금을 풀기 전에는 내용을 보여 주지 않는 화면. 화면 캡처도 막는다. */
val NavKey.lockable: Boolean
    get() = when (this) {
        LedgerKey, BudgetsKey, SettlementKey, AccountsKey, RulesKey, PriceHistoryKey, HouseholdSettingsKey,
        is TransactionKey, is ReceiptKey, is TripExpensesKey,
        -> true
        else -> false
    }

/** 잠그지 않지만, 잠금을 풀기 전에는 저장된 금액을 가리는 화면 */
val NavKey.hidesAmountsWhileLocked: Boolean get() = this is TodayKey || this is ReviewKey || this is ExpenseEntryKey

/**
 * 가계부 잠금. 풀린 상태는 메모리에만 두므로 앱의 프로세스가 다시 시작되면 잠긴 채로 시작한다.
 * 시각은 기기의 시계를 바꿔도 영향을 받지 않는 `elapsedRealtime`으로 잰다.
 */
@Singleton
class LedgerLockController internal constructor(
    /** 사용자가 설정에서 켰는지 */
    val enabled: StateFlow<Boolean>,
    private val clock: () -> Long,
) {
    @Inject
    constructor(preferences: UserPreferences) : this(preferences.ledgerLock, SystemClock::elapsedRealtime)

    private val _unlocked = MutableStateFlow(false)
    val unlocked: StateFlow<Boolean> = _unlocked.asStateFlow()
    val locked: Boolean get() = enabled.value && !unlocked.value

    private var hiddenAt: Long? = null

    /** 본인 확인을 마쳤다. */
    fun unlock() {
        _unlocked.value = true
    }

    fun lock() {
        _unlocked.value = false
    }

    /** 앱이 화면에서 사라졌다. 화면을 돌리거나 접어서 다시 만들어질 때는 부르지 않는다. */
    fun hidden() {
        if (hiddenAt == null) hiddenAt = clock()
    }

    /** 앱이 다시 화면에 나온다. 그리기 전에 불러야 잠글 내용이 잠깐 보이지 않는다. */
    fun shown() {
        val since = hiddenAt ?: return
        hiddenAt = null
        if (clock() - since >= RELOCK_MS) lock()
    }

    companion object {
        val RELOCK_MS: Long = TimeUnit.MINUTES.toMillis(5)
    }
}
