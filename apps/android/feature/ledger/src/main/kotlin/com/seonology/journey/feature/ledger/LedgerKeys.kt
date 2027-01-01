package com.seonology.journey.feature.ledger

import androidx.navigation3.runtime.NavKey
import kotlinx.serialization.Serializable

/*
 * 가계부와 영수증의 화면 주소. 가계부 잠금은 `:app`이 이 주소로 판정한다.
 * [ReceiptCaptureKey]와 [ExpenseEntryKey]는 잠근 상태에서도 열린다. 두 화면에는 저장된 금액을 보여 주지 않는다.
 */

/** 가계부 첫 화면 */
@Serializable
data object LedgerKey : NavKey

/** 거래 상세 */
@Serializable
data class TransactionKey(val id: String) : NavKey

/** 지출 입력. [tripId]를 주면 그 여행의 지출로 시작한다. */
@Serializable
data class ExpenseEntryKey(val tripId: String? = null) : NavKey

/** 영수증 촬영 */
@Serializable
data class ReceiptCaptureKey(val tripId: String? = null) : NavKey

/** 영수증 확인. [id]는 `receipts`의 번호이다. */
@Serializable
data class ReceiptKey(val id: String) : NavKey

@Serializable
data object BudgetsKey : NavKey

@Serializable
data object SettlementKey : NavKey

@Serializable
data object AccountsKey : NavKey

/** 분류 규칙 */
@Serializable
data object RulesKey : NavKey

/** 품목별 가격 이력 */
@Serializable
data object PriceHistoryKey : NavKey

@Serializable
data object HouseholdSettingsKey : NavKey
