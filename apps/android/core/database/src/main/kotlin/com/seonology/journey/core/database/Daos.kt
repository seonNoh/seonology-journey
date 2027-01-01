package com.seonology.journey.core.database

import androidx.room3.Dao
import androidx.room3.Query
import androidx.room3.Transaction
import androidx.room3.Upsert
import kotlinx.coroutines.flow.Flow

@Dao
interface OutboxDao {
    /** 만든 순서대로 1건. 같은 항목이나 상위 항목의 앞선 변경이 남아 있으면 건너뛴다. */
    @Query(
        """
        SELECT * FROM outbox o WHERE o.state = 'pending' AND o.nextAttemptAt <= :now
          AND NOT EXISTS (
            SELECT 1 FROM outbox p WHERE p.createdAt < o.createdAt AND (p.entityId = o.entityId OR p.entityId = o.parentId))
        ORDER BY o.createdAt, o.opId LIMIT 1
        """,
    )
    suspend fun next(now: Long): OutboxEntry?

    @Query("SELECT * FROM outbox WHERE entityId = :id ORDER BY createdAt, opId")
    suspend fun forEntity(id: String): List<OutboxEntry>

    /** 항목 번호, 주소, 내용 가운데 어디든 [id]가 들어 있는 요청. 항목 번호는 UUID라서 다른 값과 겹치지 않는다. */
    @Query(
        """
        SELECT * FROM outbox WHERE entityId = :id OR parentId = :id OR instr(path, :id) OR instr(resource, :id)
          OR instr(body, :id) OR instr(base, :id) OR instr(theirs, :id)
        ORDER BY createdAt, opId
        """,
    )
    suspend fun mentioning(id: String): List<OutboxEntry>

    @Upsert
    suspend fun save(entry: OutboxEntry)

    @Query("DELETE FROM outbox WHERE opId = :opId")
    suspend fun delete(opId: String)

    /** 응답을 받기 전에 앱이 꺼진 요청. 같은 키로 다시 보내면 서버가 첫 응답을 돌려준다. */
    @Query("UPDATE outbox SET state = 'pending' WHERE state = 'sending'")
    suspend fun resetSending()

    /** 다시 보내기로 한 요청 가운데 가장 이른 시각 */
    @Query("SELECT min(nextAttemptAt) FROM outbox WHERE state = 'pending' AND nextAttemptAt > :now")
    suspend fun nextAttemptAt(now: Long): Long?

    @Query("SELECT max(createdAt) FROM outbox")
    suspend fun lastCreatedAt(): Long?

    @Query("SELECT count(*) FROM outbox WHERE state IN ('pending', 'sending')")
    fun observeWaiting(): Flow<Int>

    @Query("SELECT * FROM outbox WHERE state IN ('conflict', 'rejected') ORDER BY createdAt")
    fun observeProblems(): Flow<List<OutboxEntry>>
}

@Dao
interface SyncDao {
    @Query("SELECT * FROM sync_state WHERE id = 1")
    suspend fun state(): SyncState?

    @Upsert
    suspend fun saveState(state: SyncState)

    @Upsert
    suspend fun saveIndex(index: SyncIndex)

    @Query("DELETE FROM sync_index WHERE entity = :entity AND id = :id")
    suspend fun deleteIndex(entity: String, id: String)

    @Query("SELECT * FROM sync_index WHERE generation < :generation")
    suspend fun olderThan(generation: Int): List<SyncIndex>

    @Upsert
    suspend fun saveAlias(alias: IdAlias)

    @Query("SELECT * FROM id_alias WHERE temporary IN (:ids)")
    suspend fun aliases(ids: Collection<String>): List<IdAlias>

    @Query("SELECT * FROM id_alias ORDER BY createdAt")
    fun observeAliases(): Flow<List<IdAlias>>

    @Query("DELETE FROM id_alias WHERE createdAt < :before")
    suspend fun deleteAliases(before: Long)
}

/**
 * 합계는 지출과 환불만 더한다. 이체, 수입, 잔액 조정과 취소하거나 휴지통에 넣은 거래는 뺀다.
 * 분류별 금액(`transaction_splits`)은 환불이 이미 음수이므로 부호를 바꾸지 않는다.
 */
@Dao
interface TransactionDao {
    @Upsert
    suspend fun save(row: TransactionRow)

    @Upsert
    suspend fun saveEntries(rows: List<TransactionEntryRow>)

    @Upsert
    suspend fun saveSplits(rows: List<TransactionSplitRow>)

    /** 거래와 그 계정별, 분류별 금액을 함께 바꾼다. */
    @Transaction
    suspend fun replace(row: TransactionRow, entries: List<TransactionEntryRow>, splits: List<TransactionSplitRow>) {
        save(row)
        deleteEntries(row.id)
        deleteSplits(row.id)
        saveEntries(entries)
        saveSplits(splits)
    }

    @Query("SELECT * FROM transactions WHERE id = :id")
    suspend fun find(id: String): TransactionRow?

    @Query("SELECT * FROM transaction_entries WHERE transactionId = :id ORDER BY position")
    suspend fun entries(id: String): List<TransactionEntryRow>

    @Query("SELECT * FROM transaction_splits WHERE transactionId = :id ORDER BY position")
    suspend fun splits(id: String): List<TransactionSplitRow>

    @Query("DELETE FROM transactions WHERE id = :id")
    suspend fun deleteRow(id: String)

    @Query("DELETE FROM transaction_entries WHERE transactionId = :id")
    suspend fun deleteEntries(id: String)

    @Query("DELETE FROM transaction_splits WHERE transactionId = :id")
    suspend fun deleteSplits(id: String)

    @Transaction
    suspend fun delete(id: String) {
        deleteRow(id)
        deleteEntries(id)
        deleteSplits(id)
    }

    @Query("SELECT * FROM transactions WHERE id = :id")
    fun observeOne(id: String): Flow<TransactionRow?>

    @Query("SELECT * FROM transactions WHERE bookedOn BETWEEN :from AND :to AND NOT hidden ORDER BY bookedOn DESC, id DESC")
    fun observe(from: String, to: String): Flow<List<TransactionRow>>

    @Query("SELECT * FROM transactions WHERE tripId = :tripId AND NOT hidden ORDER BY bookedOn DESC, id DESC")
    fun observeTrip(tripId: String): Flow<List<TransactionRow>>

    /** 나눈 분류 가운데 하나라도 [categoryId]인 거래 */
    @Query(
        """
        SELECT * FROM transactions t WHERE t.bookedOn BETWEEN :from AND :to AND NOT t.hidden
          AND EXISTS (SELECT 1 FROM transaction_splits s WHERE s.transactionId = t.id AND s.categoryId = :categoryId)
        ORDER BY t.bookedOn DESC, t.id DESC
        """,
    )
    fun observeCategory(categoryId: String, from: String, to: String): Flow<List<TransactionRow>>

    @Query(
        """
        SELECT * FROM transactions t WHERE t.bookedOn BETWEEN :from AND :to AND NOT t.hidden
          AND EXISTS (SELECT 1 FROM transaction_entries e WHERE e.transactionId = t.id AND e.accountId = :accountId)
        ORDER BY t.bookedOn DESC, t.id DESC
        """,
    )
    fun observeAccount(accountId: String, from: String, to: String): Flow<List<TransactionRow>>

    /** 확인함에 넣을 거래. 오래된 것부터 */
    @Query("SELECT * FROM transactions WHERE reviewState = 'needs_review' AND status <> 'voided' AND NOT hidden ORDER BY bookedOn, id")
    fun observeNeedsReview(): Flow<List<TransactionRow>>

    /** 가게 이름과 메모에서 찾는다. */
    @Query(
        """
        SELECT * FROM transactions WHERE NOT hidden
          AND (instr(lower(merchant), lower(:text)) OR instr(lower(json_extract(payload, '$.note')), lower(:text))
            OR instr(lower(json_extract(payload, '$.merchant_name_ko')), lower(:text)))
        ORDER BY bookedOn DESC, id DESC LIMIT :limit
        """,
    )
    fun search(text: String, limit: Int): Flow<List<TransactionRow>>

    @Query(
        """
        SELECT coalesce(sum(CASE type WHEN 'refund' THEN -baseMinorJpy ELSE baseMinorJpy END), 0) FROM transactions
        WHERE type IN ('expense', 'refund') AND status <> 'voided' AND NOT hidden AND bookedOn BETWEEN :from AND :to
        """,
    )
    fun observeSpent(from: String, to: String): Flow<Long>

    @Query(
        """
        SELECT coalesce(sum(baseMinorJpy), 0) FROM transactions
        WHERE type = 'income' AND status <> 'voided' AND NOT hidden AND bookedOn BETWEEN :from AND :to
        """,
    )
    fun observeIncome(from: String, to: String): Flow<Long>

    @Query(
        """
        SELECT s.categoryId AS categoryId, sum(s.baseMinorJpy) AS spentMinorJpy, count(DISTINCT t.id) AS count
        FROM transaction_splits s JOIN transactions t ON t.id = s.transactionId
        WHERE t.type IN ('expense', 'refund') AND t.status <> 'voided' AND NOT t.hidden AND t.bookedOn BETWEEN :from AND :to
        GROUP BY s.categoryId ORDER BY spentMinorJpy DESC, s.categoryId
        """,
    )
    fun observeCategoryTotals(from: String, to: String): Flow<List<CategoryTotal>>

    @Query(
        """
        SELECT s.categoryId AS categoryId, sum(s.baseMinorJpy) AS spentMinorJpy, count(DISTINCT t.id) AS count
        FROM transaction_splits s JOIN transactions t ON t.id = s.transactionId
        WHERE t.type IN ('expense', 'refund') AND t.status <> 'voided' AND NOT t.hidden AND t.tripId = :tripId
        GROUP BY s.categoryId ORDER BY spentMinorJpy DESC, s.categoryId
        """,
    )
    fun observeTripCategoryTotals(tripId: String): Flow<List<CategoryTotal>>

    @Query(
        """
        SELECT bookedOn AS date, sum(CASE type WHEN 'refund' THEN -baseMinorJpy ELSE baseMinorJpy END) AS spentMinorJpy FROM transactions
        WHERE type IN ('expense', 'refund') AND status <> 'voided' AND NOT hidden AND bookedOn BETWEEN :from AND :to
        GROUP BY bookedOn ORDER BY bookedOn
        """,
    )
    fun observeDayTotals(from: String, to: String): Flow<List<DayTotal>>

    /** 여행에서 쓴 돈의 통화별 합계. 환불은 뺀다. */
    @Query(
        """
        SELECT currency, sum(CASE type WHEN 'refund' THEN -totalMinor ELSE totalMinor END) AS totalMinor,
          sum(CASE type WHEN 'refund' THEN -baseMinorJpy ELSE baseMinorJpy END) AS baseMinorJpy FROM transactions
        WHERE type IN ('expense', 'refund') AND status <> 'voided' AND NOT hidden AND tripId = :tripId
        GROUP BY currency ORDER BY baseMinorJpy DESC
        """,
    )
    fun observeTripTotals(tripId: String): Flow<List<CurrencyTotal>>

    /** `BudgetInput`의 `variable`과 `fixed`. 고정비 분류, 여행 지출, 일회성 큰 지출은 `fixed`에 들어간다. */
    @Query(
        """
        SELECT coalesce(sum(CASE WHEN NOT t.oneOff AND t.tripId IS NULL AND coalesce(c.costType, 'variable') = 'variable' THEN s.baseMinorJpy ELSE 0 END), 0) AS variable,
          coalesce(sum(CASE WHEN NOT t.oneOff AND t.tripId IS NULL AND coalesce(c.costType, 'variable') = 'variable' THEN 0 ELSE s.baseMinorJpy END), 0) AS fixed
        FROM transaction_splits s JOIN transactions t ON t.id = s.transactionId LEFT JOIN categories c ON c.id = s.categoryId
        WHERE t.type IN ('expense', 'refund') AND t.status <> 'voided' AND NOT t.hidden AND t.bookedOn BETWEEN :from AND :to
        """,
    )
    fun observeSpending(from: String, to: String): Flow<Spending>
}

@Dao
interface UploadDao {
    @Upsert
    suspend fun save(item: UploadItem)

    /** 지금 조건으로 보낼 수 있는 가장 오래된 파일. 아직 서버에 없는 여행의 사진은 여행을 보낸 뒤에 올린다. */
    @Query(
        """
        SELECT * FROM upload_items u WHERE state = 'queued' AND (NOT needsWifi OR :wifi) AND (NOT needsCharging OR :charging)
          AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.entity = 'trip' AND o.entityId = u.tripId AND o.method = 'POST' AND o.path = 'trips')
        ORDER BY createdAt, id LIMIT 1
        """,
    )
    suspend fun next(wifi: Boolean, charging: Boolean): UploadItem?

    /** 여행의 임시 ID를 서버가 발급한 ID로 바꾼다. */
    @Query("UPDATE upload_items SET tripId = :id WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)

    @Query("UPDATE upload_items SET sentBytes = :sent WHERE id = :id")
    suspend fun progress(id: String, sent: Long)

    @Query("SELECT * FROM upload_items WHERE state <> 'done' ORDER BY createdAt")
    fun observeActive(): Flow<List<UploadItem>>
}
