package com.seonology.journey.core.database

import androidx.room3.Dao
import androidx.room3.Query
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

@Dao
interface TransactionDao {
    @Upsert
    suspend fun save(row: TransactionRow)

    @Query("SELECT * FROM transactions WHERE id = :id")
    suspend fun find(id: String): TransactionRow?

    @Query("DELETE FROM transactions WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM transactions WHERE bookedOn BETWEEN :from AND :to ORDER BY bookedOn DESC, id DESC")
    fun observe(from: String, to: String): Flow<List<TransactionRow>>

    @Query(
        """
        SELECT coalesce(sum(CASE type WHEN 'refund' THEN -baseMinorJpy ELSE baseMinorJpy END), 0) FROM transactions
        WHERE type IN ('expense', 'refund') AND status <> 'voided' AND bookedOn BETWEEN :from AND :to
        """,
    )
    fun observeSpent(from: String, to: String): Flow<Long>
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
