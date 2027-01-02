package com.seonology.journey.core.database

import androidx.paging.PagingSource
import androidx.room3.Dao
import androidx.room3.DaoReturnTypeConverters
import androidx.room3.Embedded
import androidx.room3.Entity
import androidx.room3.Index
import androidx.room3.Insert
import androidx.room3.OnConflictStrategy
import androidx.room3.PrimaryKey
import androidx.room3.Query
import androidx.room3.Transaction
import androidx.room3.Upsert
import androidx.room3.paging.PagingSourceDaoReturnTypeConverter
import kotlinx.coroutines.flow.Flow

/*
 * 5단계의 앨범, 이동 경로, 자동 올리기 테이블. 사진(`media`)은 `TripTables.kt`, 올릴 파일(`upload_items`)은 `Tables.kt`에 있다.
 * `album`과 `track`은 서버에서 받고, `track_point`, `track_batch`, `scan_item`은 이 휴대폰에만 있다.
 * 좌표가 든 행은 로그와 오류 보고에 좌표가 남지 않도록 문자열에서 뺀다.
 */

/** 앨범. 사진의 순서는 [AlbumItemRow]에 있다. */
@Entity(tableName = "album", indices = [Index("tripId"), Index("updatedAtMs")])
data class AlbumRow(
    @PrimaryKey val id: String,
    val title: String,
    val tripId: String?,
    val coverMediaId: String?, // null이면 첫 사진을 표지로 쓴다
    val itemCount: Int,
    val updatedAtMs: Long,
    val payload: String,
)

/** 앨범에 든 사진. 사진이 앨범보다 늦게 오거나 휴지통에 있을 수 있으므로 읽을 때 `media`와 JOIN한다. */
@Entity(tableName = "album_item", primaryKeys = ["albumId", "mediaId"], indices = [Index("albumId", "position"), Index("mediaId")])
data class AlbumItemRow(val albumId: String, val mediaId: String, val position: Int)

/** 서버에 저장된 이동 경로의 한 구간. 선은 [payload]의 `polyline`에 있다(Google Encoded Polyline, 소수점 다섯째 자리). */
@Entity(tableName = "track", indices = [Index("tripId", "startedAtMs")])
data class TrackRow(
    @PrimaryKey val id: String,
    val tripId: String,
    val dayId: String?,
    val userSub: String,
    val mode: String,
    val startedAtMs: Long,
    val endedAtMs: Long,
    val distanceM: Int,
    val payload: String,
) {
    override fun toString() = "TrackRow($id)"
}

/** 아직 선으로 바꾸지 않은 위치. 선으로 바꾸면 지운다. [segment]가 바뀌면 앞의 위치와 잇지 않는다. */
@Entity(tableName = "track_point", indices = [Index("tripId", "recordedAtMs")])
data class TrackPointRow(
    @PrimaryKey(autoGenerate = true) val id: Long = 0,
    val tripId: String,
    val recordedAtMs: Long,
    val lat: Double,
    val lng: Double,
    val accuracyM: Double,
    val segment: Int,
) {
    override fun toString() = "TrackPointRow($id, $segment)"
}

/** 보낼 이동 경로 묶음. [id]가 그대로 Idempotency-Key이고 [body]는 `/trips/{tripId}/tracks`의 본문이다. 보낸 묶음은 지운다. */
@Entity(tableName = "track_batch", indices = [Index("state", "createdAt"), Index("tripId")])
data class TrackBatchRow(
    @PrimaryKey val id: String,
    val tripId: String,
    val body: String,
    val state: String = QUEUED,
    val attempts: Int = 0,
    val nextAttemptAt: Long = 0,
    val createdAt: Long,
) {
    override fun toString() = "TrackBatchRow($id, $state)"

    companion object {
        const val QUEUED = "queued"
        const val FAILED = "failed"
    }
}

/**
 * 자동 올리기가 판정한 사진. 「확인할 사진」의 목록이고, 위치가 없는 사진을 앞뒤 60분의 사진과 비교할 때도 쓴다.
 * 제외한 사진의 정보도 들어 있으므로 서버에 보내지 않는다.
 */
@Entity(tableName = "scan_item", indices = [Index("state", "takenAtMs"), Index("takenAtMs"), Index("tripId")])
data class ScanItemRow(
    @PrimaryKey val uri: String, // `content://` 주소
    val takenAtMs: Long,
    val mimeType: String,
    val byteSize: Long,
    val lat: Double?,
    val lng: Double?,
    val tripId: String?, // 올릴 여행. 확인할 사진은 제안하는 여행
    val state: String,
) {
    override fun toString() = "ScanItemRow($uri, $state)"

    companion object {
        /** 사람이 고르기를 기다린다. */
        const val ASK = "ask"

        /** `upload_items`에 넣었다. */
        const val UPLOAD = "upload"

        /** 여행 사진이 아니거나 사람이 제외했다. */
        const val SKIP = "skip"
    }
}

/** 앨범 목록의 한 칸. [count]는 휴지통과 아직 받지 못한 사진을 뺀 수, [coverPayload]는 표지 사진의 `MediaItem` JSON이다. */
data class AlbumSummary(@Embedded val album: AlbumRow, val count: Int, val coverPayload: String?)

data class TrackBatchCounts(val waiting: Int, val failed: Int)

private const val ALBUM_SUMMARY = """
    SELECT a.*, (SELECT count(*) FROM album_item i JOIN media m ON m.id = i.mediaId WHERE i.albumId = a.id) AS count,
      coalesce(
        (SELECT payload FROM media WHERE id = a.coverMediaId),
        (SELECT m.payload FROM album_item i JOIN media m ON m.id = i.mediaId WHERE i.albumId = a.id ORDER BY i.position LIMIT 1)) AS coverPayload
    FROM album a
"""

private const val ALBUM_MEDIA = "SELECT m.* FROM album_item i JOIN media m ON m.id = i.mediaId WHERE i.albumId = :albumId ORDER BY i.position"

@Dao
@DaoReturnTypeConverters(PagingSourceDaoReturnTypeConverter::class)
interface AlbumDao {
    @Upsert
    suspend fun saveRow(row: AlbumRow)

    @Insert
    suspend fun insertItems(rows: List<AlbumItemRow>)

    @Query("DELETE FROM album_item WHERE albumId = :albumId")
    suspend fun deleteItems(albumId: String)

    /** 앨범과 사진의 순서를 함께 바꾼다. [mediaIds]가 null이면 순서는 그대로 둔다. 두 번 나온 사진은 앞의 것만 남긴다. */
    @Transaction
    suspend fun save(row: AlbumRow, mediaIds: List<String>?) {
        saveRow(row)
        if (mediaIds == null) return
        deleteItems(row.id)
        insertItems(mediaIds.distinct().mapIndexed { position, mediaId -> AlbumItemRow(row.id, mediaId, position) })
    }

    @Query("SELECT * FROM album WHERE id = :id")
    suspend fun find(id: String): AlbumRow?

    @Query("DELETE FROM album WHERE id = :id")
    suspend fun deleteRow(id: String)

    @Transaction
    suspend fun delete(id: String) {
        deleteRow(id)
        deleteItems(id)
    }

    /** 최근에 고친 앨범부터 */
    @Query("$ALBUM_SUMMARY ORDER BY a.updatedAtMs DESC, a.id DESC")
    fun observeAll(): Flow<List<AlbumSummary>>

    @Query("$ALBUM_SUMMARY WHERE a.tripId = :tripId ORDER BY a.updatedAtMs DESC, a.id DESC")
    fun observeTrip(tripId: String): Flow<List<AlbumSummary>>

    @Query("$ALBUM_SUMMARY WHERE a.id = :id")
    fun observe(id: String): Flow<AlbumSummary?>

    /** 사진 한 장이 들어 있는 앨범 */
    @Query("SELECT a.* FROM album a JOIN album_item i ON i.albumId = a.id WHERE i.mediaId = :mediaId ORDER BY a.title, a.id")
    fun observeContaining(mediaId: String): Flow<List<AlbumRow>>

    /** 앨범의 순서 전체. 아직 받지 못한 사진의 번호도 들어 있으므로, 사진을 더하거나 순서를 고치는 요청은 이 목록으로 만든다. */
    @Query("SELECT mediaId FROM album_item WHERE albumId = :albumId ORDER BY position")
    suspend fun mediaIds(albumId: String): List<String>

    /** 앨범의 사진을 앨범 순서로 */
    @Query(ALBUM_MEDIA)
    fun observeMedia(albumId: String): Flow<List<MediaRow>>

    @Query(ALBUM_MEDIA)
    fun pageMedia(albumId: String): PagingSource<Int, MediaRow>

    /** 여행의 임시 ID를 서버가 발급한 ID로 바꾼다. */
    @Query("UPDATE album SET tripId = :id, payload = replace(payload, :temporary, :id) WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)
}

@Dao
interface TrackDao {
    @Upsert
    suspend fun save(row: TrackRow)

    @Query("SELECT * FROM track WHERE id = :id")
    suspend fun find(id: String): TrackRow?

    @Query("DELETE FROM track WHERE id = :id")
    suspend fun delete(id: String)

    /** 여행 하나의 두 사람 이동 경로. 이른 것부터 */
    @Query("SELECT * FROM track WHERE tripId = :tripId ORDER BY startedAtMs, id")
    fun observe(tripId: String): Flow<List<TrackRow>>
}

@Dao
interface TrackPointDao {
    @Insert
    suspend fun add(rows: List<TrackPointRow>)

    /** 마지막 위치. 이 위치의 시각으로 10분 공백을, `segment`로 다음 구간의 번호를 정한다. */
    @Query("SELECT * FROM track_point WHERE tripId = :tripId ORDER BY recordedAtMs DESC, id DESC LIMIT 1")
    suspend fun last(tripId: String): TrackPointRow?

    /** 구간 순서, 시각 순서 */
    @Query("SELECT * FROM track_point WHERE tripId = :tripId ORDER BY segment, recordedAtMs, id")
    suspend fun ofTrip(tripId: String): List<TrackPointRow>

    /** 기록 중인 선을 지도에 그린다. */
    @Query("SELECT * FROM track_point WHERE tripId = :tripId ORDER BY segment, recordedAtMs, id")
    fun observe(tripId: String): Flow<List<TrackPointRow>>

    /** 선으로 바꾸지 않은 위치가 남은 여행 */
    @Query("SELECT DISTINCT tripId FROM track_point ORDER BY tripId")
    suspend fun trips(): List<String>

    @Query("DELETE FROM track_point WHERE tripId = :tripId")
    suspend fun delete(tripId: String)

    @Query("UPDATE track_point SET tripId = :id WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)
}

@Dao
interface TrackBatchDao {
    @Upsert
    suspend fun save(row: TrackBatchRow)

    @Query("DELETE FROM track_point WHERE tripId = :tripId AND segment <= :segment")
    suspend fun deletePoints(tripId: String, segment: Int)

    /** 선으로 바꾼 구간을 보낼 묶음에 넣고 그 위치를 지운다. [segment]까지의 구간이 [batch]에 들어 있어야 한다. 선이 되지 않는 구간만 지울 때는 null을 넘긴다. */
    @Transaction
    suspend fun pack(tripId: String, segment: Int, batch: TrackBatchRow?) {
        batch?.let { save(it) }
        deletePoints(tripId, segment)
    }

    /** 지금 보낼 묶음. 아직 서버에 없는 여행의 경로는 그 여행을 보낸 뒤에 보낸다. */
    @Query(
        """
        SELECT * FROM track_batch b WHERE state = 'queued' AND nextAttemptAt <= :now
          AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.entity = 'trip' AND o.entityId = b.tripId AND o.method = 'POST' AND o.path = 'trips')
        ORDER BY createdAt, id LIMIT 1
        """,
    )
    suspend fun next(now: Long): TrackBatchRow?

    @Query("SELECT min(nextAttemptAt) FROM track_batch WHERE state = 'queued' AND nextAttemptAt > :now")
    suspend fun nextAttemptAt(now: Long): Long?

    /** 보낸 묶음 */
    @Query("DELETE FROM track_batch WHERE id = :id")
    suspend fun delete(id: String)

    /** 여행을 지우면 보내지 않은 경로도 의미가 없다. */
    @Query("DELETE FROM track_batch WHERE tripId = :tripId")
    suspend fun deleteTrip(tripId: String)

    /** 멈춘 묶음을 다시 보낸다. */
    @Query("UPDATE track_batch SET state = 'queued', attempts = 0, nextAttemptAt = 0 WHERE state = 'failed'")
    suspend fun retryFailed()

    /** 로그아웃 화면에 보여 줄 수 */
    @Query("SELECT coalesce(sum(state = 'queued'), 0) AS waiting, coalesce(sum(state = 'failed'), 0) AS failed FROM track_batch")
    fun observeCounts(): Flow<TrackBatchCounts>

    /** 본문에는 여행의 번호가 없으므로 주소에 쓰는 칸만 바꾼다. */
    @Query("UPDATE track_batch SET tripId = :id WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)
}

/** 주소 목록을 넘기는 함수는 한 번에 500개까지 나눠 부른다. SQLite가 한 문장에서 받는 값의 수에 한도가 있다. */
@Dao
interface ScanItemDao {
    @Upsert
    suspend fun save(rows: List<ScanItemRow>)

    /** 이미 판정한 사진은 그대로 둔다. 사람이 제외한 사진이 다시 올라오지 않는다. */
    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun addNew(rows: List<ScanItemRow>)

    @Query("SELECT * FROM scan_item WHERE uri = :uri")
    suspend fun find(uri: String): ScanItemRow?

    @Query("SELECT * FROM scan_item WHERE uri IN (:uris)")
    suspend fun findAll(uris: List<String>): List<ScanItemRow>

    /** 확인할 사진. 최근에 찍은 것부터 */
    @Query("SELECT * FROM scan_item WHERE state = 'ask' ORDER BY takenAtMs DESC, uri")
    fun observeAsking(): Flow<List<ScanItemRow>>

    @Query("SELECT count(*) FROM scan_item WHERE state = 'ask'")
    fun observeAskingCount(): Flow<Int>

    /** 촬영 시각이 [from]~[to]이고 여행 사진으로 판정한 것. 위치가 없는 사진을 비교할 때 쓴다. */
    @Query("SELECT * FROM scan_item WHERE takenAtMs BETWEEN :from AND :to AND state = 'upload' ORDER BY takenAtMs, uri")
    suspend fun uploadedBetween(from: Long, to: Long): List<ScanItemRow>

    /** 촬영 시각이 [from]~[to]인 확인할 사진. 새로 올린 사진 덕분에 여행이 정해진 것을 찾는다. */
    @Query("SELECT * FROM scan_item WHERE takenAtMs BETWEEN :from AND :to AND state = 'ask' ORDER BY takenAtMs, uri")
    suspend fun askingBetween(from: Long, to: Long): List<ScanItemRow>

    @Query("UPDATE scan_item SET state = :state WHERE uri IN (:uris)")
    suspend fun setState(uris: List<String>, state: String)

    /** 올릴 여행을 정한다. 같은 트랜잭션에서 `upload_items`에 넣는다. */
    @Query("UPDATE scan_item SET state = 'upload', tripId = :tripId WHERE uri IN (:uris)")
    suspend fun assign(uris: List<String>, tripId: String)

    /** 갤러리에서 지운 사진 */
    @Query("DELETE FROM scan_item WHERE uri IN (:uris)")
    suspend fun delete(uris: List<String>)

    /** 판정이 끝난 오래된 기록을 지운다. 확인할 사진은 남긴다. */
    @Query("DELETE FROM scan_item WHERE takenAtMs < :before AND state <> 'ask'")
    suspend fun deleteBefore(before: Long)

    /** 판정 기록을 모두 지운다. */
    @Query("DELETE FROM scan_item")
    suspend fun clear()

    @Query("UPDATE scan_item SET tripId = :id WHERE tripId = :temporary")
    suspend fun moveTrip(temporary: String, id: String)
}
