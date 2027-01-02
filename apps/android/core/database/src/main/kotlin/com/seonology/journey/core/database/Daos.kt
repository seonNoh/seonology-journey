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

    /** 아직 서버에 없는 새 항목의 번호. 동작 요청은 `resource`가 `path`와 다르다. */
    @Query("SELECT DISTINCT entityId FROM outbox WHERE method = 'POST' AND (resource IS NULL OR resource = path)")
    suspend fun unsentCreates(): List<String>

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

/** 남은 파일이 기다리는 조건. 조건마다 전송 작업을 하나씩 등록한다. */
data class UploadLane(val wifi: Boolean, val charging: Boolean)

/** 지금 보낼 수 있는 상태인지. 아직 서버에 없는 여행의 사진은 여행을 보낸 뒤에 올린다. */
private const val UPLOAD_READY = """
    u.state = 'queued' AND NOT u.paused AND u.nextAttemptAt <= :now
      AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.entity = 'trip' AND o.entityId = u.tripId AND o.method = 'POST' AND o.path = 'trips')
"""

@Dao
interface UploadDao {
    @Upsert
    suspend fun save(item: UploadItem)

    /** 동영상 하나의 포스터, 재생본, 미리보기, 원본처럼 함께 넣을 파일 */
    @Upsert
    suspend fun saveAll(items: List<UploadItem>)

    @Query("SELECT * FROM upload_items WHERE id = :id")
    suspend fun find(id: String): UploadItem?

    /** 사진 하나에 딸린 모든 파일 */
    @Query("SELECT * FROM upload_items WHERE mediaId = :mediaId ORDER BY priority, createdAt, id")
    suspend fun ofMedia(mediaId: String): List<UploadItem>

    /** [uris] 가운데 이미 대기열에 넣은 적이 있는 것. 보낸 파일도 센다. 한 번에 500개까지 넘긴다. */
    @Query("SELECT uri FROM upload_items WHERE uri IN (:uris)")
    suspend fun knownUris(uris: List<String>): List<String>

    /** 휴대폰의 조건으로 보낼 수 있는 파일 하나. 「지금 올리기」는 두 조건을 모두 true로 넘긴다. */
    @Query(
        """
        SELECT * FROM upload_items u WHERE $UPLOAD_READY AND (NOT needsWifi OR allowMetered OR :wifi) AND (NOT needsCharging OR :charging)
        ORDER BY priority, createdAt, id LIMIT 1
        """,
    )
    suspend fun next(wifi: Boolean, charging: Boolean, now: Long = System.currentTimeMillis()): UploadItem?

    /** 기다리는 조건이 [wifi], [charging]과 정확히 같은 파일 하나. 작업마다 자기 조건의 파일만 보내 큰 동영상이 사진을 막지 않는다. */
    @Query(
        """
        SELECT * FROM upload_items u WHERE $UPLOAD_READY AND (needsWifi AND NOT allowMetered) = :wifi AND needsCharging = :charging
        ORDER BY priority, createdAt, id LIMIT 1
        """,
    )
    suspend fun nextInLane(wifi: Boolean, charging: Boolean, now: Long): UploadItem?

    /** 대기 중인 파일의 조건. 앱을 시작할 때와 다시 시도할 때 이 목록대로 작업을 등록한다. */
    @Query(
        """
        SELECT DISTINCT (needsWifi AND NOT allowMetered) AS wifi, needsCharging AS charging FROM upload_items
        WHERE state = 'queued' AND NOT paused ORDER BY wifi, charging
        """,
    )
    suspend fun lanes(): List<UploadLane>

    @Query("SELECT min(nextAttemptAt) FROM upload_items WHERE state = 'queued' AND NOT paused AND nextAttemptAt > :now")
    suspend fun nextAttemptAt(now: Long): Long?

    /** 여행의 임시 ID를 서버가 발급한 ID로 바꾼다. 여행을 보내기 전에는 올리지 않으므로 본문을 바꿔도 된다. */
    @Query("UPDATE upload_items SET tripId = :id, request = replace(request, :temporary, :id) WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)

    @Query("UPDATE upload_items SET sentBytes = :sent WHERE id = :id")
    suspend fun progress(id: String, sent: Long)

    @Query("UPDATE upload_items SET state = 'done', sentBytes = byteSize, lastError = NULL WHERE id = :id")
    suspend fun markDone(id: String)

    /** 다시 보내도 결과가 같은 오류 */
    @Query("UPDATE upload_items SET state = 'failed', sentBytes = 0, lastError = :error WHERE id = :id")
    suspend fun markFailed(id: String, error: String)

    /** [nextAttemptAt]까지 기다린다. 그사이 사람이 바꾼 「이번만 허용」과 멈춤은 그대로 남는다. */
    @Query("UPDATE upload_items SET attempts = attempts + 1, nextAttemptAt = :nextAttemptAt, lastError = :error WHERE id = :id")
    suspend fun retryLater(id: String, nextAttemptAt: Long, error: String)

    /** 실패한 파일을 모두 다시 보낸다. */
    @Query("UPDATE upload_items SET state = 'queued', attempts = 0, sentBytes = 0, nextAttemptAt = 0, lastError = NULL WHERE state = 'failed'")
    suspend fun retryFailed()

    @Query("UPDATE upload_items SET state = 'queued', attempts = 0, sentBytes = 0, nextAttemptAt = 0, lastError = NULL, paused = 0 WHERE id = :id AND state <> 'done'")
    suspend fun retry(id: String)

    /** 기다리던 시각을 없애고 바로 보낸다. 「지금 올리기」와 다시 연결됐을 때 쓴다. */
    @Query("UPDATE upload_items SET nextAttemptAt = 0 WHERE state = 'queued'")
    suspend fun wake()

    /** 「이번만 허용」. 조건이 바뀌므로 부른 뒤에 [lanes]대로 작업을 다시 등록한다. */
    @Query("UPDATE upload_items SET allowMetered = :allow WHERE id IN (:ids) AND state <> 'done'")
    suspend fun setAllowMetered(ids: List<String>, allow: Boolean)

    @Query("UPDATE upload_items SET paused = :paused WHERE id = :id")
    suspend fun setPaused(id: String, paused: Boolean)

    @Query("UPDATE upload_items SET paused = :paused WHERE state = 'queued'")
    suspend fun setAllPaused(paused: Boolean)

    /** 설정에서 사진의 와이파이 조건을 바꿨을 때. 동영상의 조건은 바꾸지 않는다. */
    @Query("UPDATE upload_items SET needsWifi = :wifi WHERE state = 'queued' AND role = 'original' AND json_extract(request, '$.mime_type') LIKE 'image/%'")
    suspend fun setPhotosNeedWifi(wifi: Boolean)

    @Query("UPDATE OR IGNORE upload_items SET mediaId = :to, request = replace(request, :from, :to) WHERE mediaId = :from")
    suspend fun renameMedia(from: String, to: String)

    @Query("DELETE FROM upload_items WHERE mediaId = :mediaId")
    suspend fun deleteMedia(mediaId: String)

    /**
     * 서버에 같은 사진이 이미 있어 그 번호([to])를 받았을 때, 함께 준비한 파일의 번호도 바꾼다.
     * 그 사진에 같은 종류의 파일이 이미 등록되어 있으면 옮기지 않고 지우며, 임시 파일을 지울 수 있게 돌려준다.
     */
    @Transaction
    suspend fun moveMedia(from: String, to: String): List<UploadItem> {
        if (from == to) return emptyList()
        renameMedia(from, to)
        return ofMedia(from).also { deleteMedia(from) }
    }

    @Query("DELETE FROM upload_items WHERE id = :id")
    suspend fun delete(id: String)

    /** [mediaIds] 가운데 이 휴대폰에서 원본을 끝까지 올린 것. 휴대폰의 원본을 지울 수 있는지 볼 때 쓴다. 한 번에 500개까지 넘긴다. */
    @Query("SELECT * FROM upload_items WHERE mediaId IN (:mediaIds) AND role = 'original' AND state = 'done' ORDER BY createdAt, id")
    suspend fun sentOriginals(mediaIds: List<String>): List<UploadItem>

    @Query("SELECT * FROM upload_items WHERE state <> 'done' ORDER BY createdAt")
    fun observeActive(): Flow<List<UploadItem>>

    @Query("SELECT * FROM upload_items WHERE mediaId = :mediaId ORDER BY priority, createdAt, id")
    fun observeMedia(mediaId: String): Flow<List<UploadItem>>
}
