package com.seonology.journey.feature.ledger

import androidx.activity.compose.BackHandler
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey

/** `:app`이 넘기는 화면 이동과 다른 모듈의 기능 */
class LedgerNavigation(
    /** 가계부의 화면을 연다. 주소는 `LedgerKeys.kt`에 있다. */
    val navigate: (NavKey) -> Unit,
    val back: () -> Unit,
    val openTrip: (tripId: String) -> Unit,
    /** 확인함(`:feature:today`) */
    val openReview: () -> Unit,
    /** 「금액 숨기기」 설정을 저장한다. 바뀐 값은 `LocalAmountsHidden`으로 돌아온다. */
    val onHideAmountsChange: (hidden: Boolean) -> Unit,
)

/** 영수증의 두 화면([ReceiptCaptureKey], [ReceiptKey])은 `receipt` 패키지가 따로 넣는다. */
fun EntryProviderScope<NavKey>.ledgerEntries(nav: LedgerNavigation) {
    entry<LedgerKey> { LedgerRoute(nav) }
    entry<TransactionKey> { key -> TransactionDetailRoute(key.id, nav, onBack = nav.back, onRemoved = nav.back) }
    entry<ExpenseEntryKey> { key -> ExpenseEntryRoute(key.tripId, onBack = nav.back) }
    entry<BudgetsKey> { BudgetsRoute(onBack = nav.back) }
    entry<SettlementKey> { SettlementRoute(onBack = nav.back) }
    entry<AccountsKey> { AccountsRoute(onBack = nav.back) }
    entry<RulesKey> { RulesRoute(onBack = nav.back) }
    entry<PriceHistoryKey> { PriceHistoryRoute(onBack = nav.back, onOpenReceipt = { nav.navigate(ReceiptKey(it)) }) }
    entry<HouseholdSettingsKey> { HouseholdSettingsRoute(onBack = nav.back) }
}

/** 첫 화면과 거래 목록. 목록은 주소를 따로 만들지 않아 가계부 잠금의 대상에서 빠지지 않는다. */
@Composable
private fun LedgerRoute(nav: LedgerNavigation) {
    var list by rememberSaveable { mutableStateOf(false) }
    var search by rememberSaveable { mutableStateOf(false) }
    BackHandler(list) { list = false }
    if (list) {
        TransactionsRoute(nav, search, onBack = { list = false })
    } else {
        LedgerHomeRoute(nav, onOpenList = {
            search = it
            list = true
        })
    }
}
