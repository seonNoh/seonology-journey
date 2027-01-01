package com.seonology.journey.core.database

import androidx.room3.Dao
import androidx.room3.Entity
import androidx.room3.Index
import androidx.room3.PrimaryKey
import androidx.room3.Query
import androidx.room3.Transaction
import androidx.room3.Upsert
import kotlinx.coroutines.flow.Flow

/*
 * 3단계의 가계부와 영수증 테이블. 거래(`transactions`)는 `Tables.kt`에 있다.
 * `TripTables.kt`와 같이 목록, 합계, 검색에 쓰는 칸만 열로 두고 `payload`에 서버의 JSON 전체를 보관한다.
 * 금액은 통화의 최소 단위 정수이고, 환율처럼 소수가 있는 값은 문자열로 둔다.
 */

/** 거래의 계정 쪽 금액. 나간 돈은 음수이다. 아직 보내지 않은 거래에는 서버의 번호가 없어 순서로 구분한다. */
@Entity(tableName = "transaction_entries", primaryKeys = ["transactionId", "position"], indices = [Index("accountId", "transactionId")])
data class TransactionEntryRow(
    val transactionId: String,
    val position: Int,
    val accountId: String,
    val amountMinor: Long, // 계정의 통화
    val baseMinorJpy: Long,
    val originalMinor: Long? = null,
    val originalCurrency: String? = null,
    val estimated: Boolean = false,
)

/** 거래의 분류 쪽 금액. 지출은 양수, 환불과 수입은 음수이다. 계정 쪽과 더한 엔 금액은 항상 0이다. */
@Entity(tableName = "transaction_splits", primaryKeys = ["transactionId", "position"], indices = [Index("categoryId", "transactionId")])
data class TransactionSplitRow(
    val transactionId: String,
    val position: Int,
    val categoryId: String,
    val amountMinor: Long,
    val currency: String,
    val baseMinorJpy: Long,
    val receiptItemId: String? = null,
    val memo: String? = null,
)

@Entity(tableName = "accounts", indices = [Index("sortOrder")])
data class AccountRow(
    @PrimaryKey val id: String,
    val name: String,
    val kind: String,
    val currency: String,
    val ownerSub: String?, // null이면 공동 계정
    val visibility: String,
    val inNetWorth: Boolean,
    val fxFeeBps: Int,
    val sortOrder: Int,
    val closedAt: String?,
    val balanceMinor: Long, // 서버가 계산한 balanceOn의 잔액
    val balanceOn: String,
    val payload: String,
)

@Entity(tableName = "categories", indices = [Index("sortOrder")])
data class CategoryRow(
    @PrimaryKey val id: String,
    val parentId: String?,
    val code: String,
    val nameKo: String,
    val nameJa: String,
    val flow: String,
    val costType: String,
    val icon: String,
    val sortOrder: Int,
    val archived: Boolean,
    val payload: String,
)

/** 가게. [searchText]는 이름, 한국어 이름, 별칭을 `LedgerCalc.normalizeMerchant`로 바꿔 줄마다 하나씩 담는다. */
@Entity(tableName = "merchants", indices = [Index("regNo")])
data class MerchantRow(
    @PrimaryKey val id: String,
    val name: String,
    val nameKo: String?,
    val searchText: String,
    val regNo: String?,
    val defaultCategoryId: String?,
    val payload: String,
)

@Entity(tableName = "category_rules", indices = [Index("priority")])
data class CategoryRuleRow(
    @PrimaryKey val id: String,
    val field: String,
    val operator: String,
    val value: String,
    val categoryId: String,
    val scope: String?,
    val priority: Int,
    val source: String,
    val enabled: Boolean,
    val payload: String,
)

/** 예산 한 줄. [categoryId]가 null이면 전체, [ownerSub]가 null이면 공동 예산이다. */
@Entity(tableName = "budgets", indices = [Index("month"), Index("tripId")])
data class BudgetRow(
    @PrimaryKey val id: String,
    val kind: String,
    val month: String?,
    val tripId: String?,
    val categoryId: String?,
    val ownerSub: String?,
    val amountMinor: Long,
    val currency: String,
    val rollover: String,
    val carriedMinor: Long,
    val payload: String,
)

/** 가구 설정. 응답의 JSON에는 번호가 없어 변경 목록의 `id`를 쓴다. */
@Entity(tableName = "household_settings")
data class HouseholdSettingsRow(
    @PrimaryKey val id: String,
    val baseCurrency: String,
    val monthStartDay: Int,
    val shareMode: String,
    val payload: String,
)

/** 올린 파일 묶음의 인식 상태 */
@Entity(tableName = "receipt_scans", indices = [Index("state", "createdAtMs")])
data class ReceiptScanRow(
    @PrimaryKey val id: String,
    val state: String,
    val tripId: String?,
    val private: Boolean,
    val failureCode: String?,
    val createdAtMs: Long,
    val payload: String,
)

/** 영수증 한 장의 인식 결과. 품목, 세금, 결제 수단은 [payload]에 있다. */
@Entity(tableName = "receipts", indices = [Index("scanId", "seq"), Index("transactionId"), Index("reviewState", "createdAtMs")])
data class ReceiptRow(
    @PrimaryKey val id: String,
    val scanId: String,
    val seq: Int,
    val transactionId: String?,
    val kind: String,
    val reviewState: String,
    val merchantName: String?,
    val issuedOn: String?,
    val totalMinor: Long?,
    val currency: String?,
    val private: Boolean,
    val createdAtMs: Long,
    val payload: String,
)

/**
 * 보낼 영수증. 등록(`POST /receipt-scans`), 쪽마다 PUT, 제출(`submit`) 순서로 보내고 어디서 끊겨도 이어서 보낸다.
 * 다시 보낼 때는 같은 [request]와 같은 키를 쓴다. 파일은 `files/receipts/{id}/`에 있다.
 */
@Entity(tableName = "receipt_uploads", indices = [Index("state", "createdAt"), Index("tripId")])
data class ReceiptUploadRow(
    @PrimaryKey val id: String, // 영수증 묶음의 번호(UUIDv7). 서버의 receipt_scans와 같다
    val request: String, // POST /receipt-scans 본문
    val createKey: String, // 등록의 Idempotency-Key
    val submitKey: String, // 제출의 Idempotency-Key
    val tripId: String? = null,
    val state: String = QUEUED,
    val attempts: Int = 0,
    val nextAttemptAt: Long = 0,
    val lastError: String? = null,
    val createdAt: Long,
) {
    companion object {
        const val QUEUED = "queued" // 등록 전
        const val REGISTERED = "registered" // 업로드 주소를 받음
        const val SUBMITTED = "submitted" // 서버가 인식하는 중. 끝날 때까지 파일을 남긴다
        const val FAILED = "failed" // 다시 보내도 결과가 같은 오류
    }
}

/** 보낼 영수증의 한 쪽. [url]은 만료되는 서명 주소이므로 로그에 남기지 않는다. */
@Entity(tableName = "receipt_upload_pages", primaryKeys = ["uploadId", "page"])
data class ReceiptUploadPageRow(
    val uploadId: String,
    val page: Int,
    val path: String,
    val mimeType: String,
    val byteSize: Long,
    val sha256Hex: String,
    val url: String? = null,
    val headers: String? = null, // PUT에 붙일 헤더(JSON)
    val expiresAt: Long? = null, // UTC 밀리초
    val sent: Boolean = false,
)

/**
 * 날짜별 기준 환율. [rate]는 [base] 1단위의 [quote] 가격이며 서버가 준 문자열 그대로이다.
 * 서버는 엔을 기준으로 저장한다(`base=JPY`, `quote=KRW`).
 */
@Entity(tableName = "fx_rates", primaryKeys = ["base", "quote", "date"])
data class FxRateRow(val base: String, val quote: String, val date: String, val rate: String, val source: String, val fetchedAt: Long)

/**
 * 마지막으로 받은 `/ledger/summary`와 `/trips/{id}/ledger`. 정기 지출과 예약금은 휴대폰에서 구할 수 없어 서버의 값을 쓴다.
 * 받은 뒤의 지출은 `지금의 로컬 지출 - localSpentMinorJpy`로 구해 더한다. 화면에는 [fetchedAt]을 기준 시각으로 표시한다.
 */
@Entity(tableName = "ledger_snapshots", primaryKeys = ["kind", "key"])
data class LedgerSnapshotRow(
    val kind: String,
    val key: String, // 달(`2027-01`) 또는 여행의 번호
    val payload: String,
    val localSpentMinorJpy: Long, // 받은 시점에 같은 기간을 휴대폰에서 더한 지출
    val fetchedAt: Long,
) {
    companion object {
        const val MONTH = "month"
        const val TRIP = "trip"
    }
}

data class CategoryTotal(val categoryId: String, val spentMinorJpy: Long, val count: Int)
data class DayTotal(val date: String, val spentMinorJpy: Long)
data class CurrencyTotal(val currency: String, val totalMinor: Long, val baseMinorJpy: Long)
data class Spending(val variable: Long, val fixed: Long)
data class ReceiptUploadCounts(val waiting: Int, val failed: Int)

@Dao
interface AccountDao {
    @Upsert
    suspend fun save(row: AccountRow)

    @Query("SELECT * FROM accounts WHERE id = :id")
    suspend fun find(id: String): AccountRow?

    @Query("DELETE FROM accounts WHERE id = :id")
    suspend fun delete(id: String)

    /** 닫은 계정도 지난 거래의 이름을 보여 주는 데 필요하므로 뒤에 붙인다. */
    @Query("SELECT * FROM accounts ORDER BY closedAt IS NOT NULL, sortOrder, id")
    fun observeAll(): Flow<List<AccountRow>>
}

@Dao
interface CategoryDao {
    @Upsert
    suspend fun save(row: CategoryRow)

    @Query("SELECT * FROM categories WHERE id = :id")
    suspend fun find(id: String): CategoryRow?

    @Query("DELETE FROM categories WHERE id = :id")
    suspend fun delete(id: String)

    /** 보관한 분류도 지난 거래의 이름을 보여 주는 데 필요하므로 뒤에 붙인다. */
    @Query("SELECT * FROM categories ORDER BY archived, sortOrder, id")
    fun observeAll(): Flow<List<CategoryRow>>
}

@Dao
interface MerchantDao {
    @Upsert
    suspend fun save(row: MerchantRow)

    @Query("SELECT * FROM merchants WHERE id = :id")
    suspend fun find(id: String): MerchantRow?

    @Query("DELETE FROM merchants WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM merchants ORDER BY name, id")
    fun observeAll(): Flow<List<MerchantRow>>

    /** [normalized]는 `LedgerCalc.normalizeMerchant`로 바꾼 검색어이다. */
    @Query("SELECT * FROM merchants WHERE instr(searchText, :normalized) ORDER BY length(name), name LIMIT :limit")
    suspend fun search(normalized: String, limit: Int): List<MerchantRow>
}

@Dao
interface CategoryRuleDao {
    @Upsert
    suspend fun save(row: CategoryRuleRow)

    @Query("SELECT * FROM category_rules WHERE id = :id")
    suspend fun find(id: String): CategoryRuleRow?

    @Query("DELETE FROM category_rules WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM category_rules ORDER BY priority, id")
    fun observeAll(): Flow<List<CategoryRuleRow>>
}

@Dao
interface BudgetDao {
    @Upsert
    suspend fun save(row: BudgetRow)

    @Query("SELECT * FROM budgets WHERE id = :id")
    suspend fun find(id: String): BudgetRow?

    @Query("DELETE FROM budgets WHERE id = :id")
    suspend fun delete(id: String)

    /** [month]는 서버의 형식 그대로 그달 첫날(`2027-01-01`)이다. */
    @Query("SELECT * FROM budgets WHERE kind = 'monthly' AND month = :month ORDER BY categoryId IS NOT NULL, categoryId, ownerSub")
    fun observeMonth(month: String): Flow<List<BudgetRow>>

    @Query("SELECT * FROM budgets WHERE kind = 'trip' AND tripId = :tripId ORDER BY categoryId IS NOT NULL, categoryId, currency")
    fun observeTrip(tripId: String): Flow<List<BudgetRow>>
}

@Dao
interface HouseholdSettingsDao {
    @Upsert
    suspend fun save(row: HouseholdSettingsRow)

    @Query("SELECT * FROM household_settings WHERE id = :id")
    suspend fun find(id: String): HouseholdSettingsRow?

    @Query("DELETE FROM household_settings WHERE id = :id")
    suspend fun delete(id: String)

    /** 가구는 하나이므로 한 줄이다. 처음 받기 전에는 null이다. */
    @Query("SELECT * FROM household_settings LIMIT 1")
    fun observe(): Flow<HouseholdSettingsRow?>
}

@Dao
interface ReceiptScanDao {
    @Upsert
    suspend fun save(row: ReceiptScanRow)

    @Query("SELECT * FROM receipt_scans WHERE id = :id")
    suspend fun find(id: String): ReceiptScanRow?

    @Query("DELETE FROM receipt_scans WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM receipt_scans WHERE id = :id")
    fun observeOne(id: String): Flow<ReceiptScanRow?>

    /** 인식 중이거나 실패한 묶음. 실패한 것은 확인함에 넣는다. */
    @Query("SELECT * FROM receipt_scans WHERE state <> 'done' ORDER BY createdAtMs, id")
    fun observeOpen(): Flow<List<ReceiptScanRow>>
}

@Dao
interface ReceiptDao {
    @Upsert
    suspend fun save(row: ReceiptRow)

    @Query("SELECT * FROM receipts WHERE id = :id")
    suspend fun find(id: String): ReceiptRow?

    @Query("DELETE FROM receipts WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM receipts WHERE id = :id")
    fun observeOne(id: String): Flow<ReceiptRow?>

    @Query("SELECT * FROM receipts WHERE scanId = :scanId ORDER BY seq, id")
    fun observeScan(scanId: String): Flow<List<ReceiptRow>>

    @Query("SELECT * FROM receipts WHERE transactionId = :transactionId ORDER BY createdAtMs, id")
    fun observeTransaction(transactionId: String): Flow<List<ReceiptRow>>

    /** 확인함에 넣을 영수증. 오래된 것부터 */
    @Query("SELECT * FROM receipts WHERE reviewState IN ('needs_review', 'total_only') ORDER BY createdAtMs, id")
    fun observeNeedsReview(): Flow<List<ReceiptRow>>
}

@Dao
interface ReceiptUploadDao {
    @Upsert
    suspend fun save(row: ReceiptUploadRow)

    @Upsert
    suspend fun savePages(rows: List<ReceiptUploadPageRow>)

    /** 파일을 복사한 뒤에 부른다. 저장이 끝나면 화면을 닫아도 전송이 이어진다. */
    @Transaction
    suspend fun enqueue(row: ReceiptUploadRow, pages: List<ReceiptUploadPageRow>) {
        save(row)
        savePages(pages)
    }

    /** 지금 보낼 수 있는 가장 오래된 영수증. 아직 서버에 없는 여행의 영수증은 여행을 보낸 뒤에 등록한다. */
    @Query(
        """
        SELECT * FROM receipt_uploads u WHERE state IN ('queued', 'registered') AND nextAttemptAt <= :now
          AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.entity = 'trip' AND o.entityId = u.tripId AND o.method = 'POST' AND o.path = 'trips')
        ORDER BY createdAt, id LIMIT 1
        """,
    )
    suspend fun next(now: Long): ReceiptUploadRow?

    /** 다시 보내기로 한 영수증 가운데 가장 이른 시각 */
    @Query("SELECT min(nextAttemptAt) FROM receipt_uploads WHERE state IN ('queued', 'registered') AND nextAttemptAt > :now")
    suspend fun nextAttemptAt(now: Long): Long?

    @Query("SELECT * FROM receipt_uploads WHERE id = :id")
    suspend fun find(id: String): ReceiptUploadRow?

    @Query("SELECT * FROM receipt_upload_pages WHERE uploadId = :id ORDER BY page")
    suspend fun pages(id: String): List<ReceiptUploadPageRow>

    @Query("UPDATE receipt_upload_pages SET url = :url, headers = :headers, expiresAt = :expiresAt WHERE uploadId = :id AND page = :page")
    suspend fun setTarget(id: String, page: Int, url: String, headers: String, expiresAt: Long)

    @Query("UPDATE receipt_upload_pages SET sent = 1 WHERE uploadId = :id AND page = :page")
    suspend fun markSent(id: String, page: Int)

    /** 여행의 임시 ID를 서버가 발급한 ID로 바꾼다. 여행을 보내기 전에는 등록하지 않으므로 본문을 바꿔도 키는 그대로 쓴다. */
    @Query("UPDATE receipt_uploads SET tripId = :id, request = replace(request, :temporary, :id) WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)

    @Query("SELECT * FROM receipt_uploads ORDER BY createdAt, id")
    fun observeAll(): Flow<List<ReceiptUploadRow>>

    /** 로그아웃 화면에 보여 줄, 아직 서버에 다 보내지 못한 영수증의 수 */
    @Query("SELECT coalesce(sum(state <> 'failed'), 0) AS waiting, coalesce(sum(state = 'failed'), 0) AS failed FROM receipt_uploads WHERE state <> 'submitted'")
    fun counts(): Flow<ReceiptUploadCounts>

    @Query("DELETE FROM receipt_uploads WHERE id = :id")
    suspend fun deleteRow(id: String)

    @Query("DELETE FROM receipt_upload_pages WHERE uploadId = :id")
    suspend fun deletePages(id: String)

    /** 서버의 인식이 끝났거나 사용자가 버린 영수증. 파일은 부른 쪽이 지운다. */
    @Transaction
    suspend fun delete(id: String) {
        deleteRow(id)
        deletePages(id)
    }

    @Query("DELETE FROM receipt_uploads")
    suspend fun clearRows()

    @Query("DELETE FROM receipt_upload_pages")
    suspend fun clearPages()

    @Transaction
    suspend fun clear() {
        clearRows()
        clearPages()
    }
}

@Dao
interface FxRateDao {
    @Upsert
    suspend fun save(rows: List<FxRateRow>)

    /** [date]에 쓸 환율. 주말이나 오프라인이라 그날 값이 없으면 직전 값을, 직전 값도 없으면 가장 이른 값을 쓴다. */
    @Query(
        """
        SELECT * FROM fx_rates WHERE base = :base AND quote = :quote
        ORDER BY date <= :date DESC, CASE WHEN date <= :date THEN date END DESC, date LIMIT 1
        """,
    )
    suspend fun find(base: String, quote: String, date: String): FxRateRow?

    @Query("SELECT max(date) FROM fx_rates")
    fun observeLatestDate(): Flow<String?>

    @Query("DELETE FROM fx_rates WHERE date < :before")
    suspend fun deleteBefore(before: String)
}

@Dao
interface LedgerSnapshotDao {
    @Upsert
    suspend fun save(row: LedgerSnapshotRow)

    @Query("SELECT * FROM ledger_snapshots WHERE kind = :kind AND key = :key")
    suspend fun find(kind: String, key: String): LedgerSnapshotRow?

    @Query("SELECT * FROM ledger_snapshots WHERE kind = :kind AND key = :key")
    fun observe(kind: String, key: String): Flow<LedgerSnapshotRow?>

    @Query("DELETE FROM ledger_snapshots WHERE kind = :kind AND key = :key")
    suspend fun delete(kind: String, key: String)
}
