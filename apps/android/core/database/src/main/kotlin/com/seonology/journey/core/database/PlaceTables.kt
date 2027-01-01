package com.seonology.journey.core.database

import androidx.room3.Dao
import androidx.room3.Embedded
import androidx.room3.Entity
import androidx.room3.Index
import androidx.room3.Insert
import androidx.room3.PrimaryKey
import androidx.room3.Query
import androidx.room3.Transaction
import androidx.room3.Upsert
import com.seonology.journey.core.model.ZoneInfo
import kotlinx.coroutines.flow.Flow

/*
 * 4단계의 장소와 방문 테이블. `TripTables.kt`와 같이 목록, 정렬, 검색에 쓰는 칸만 열로 두고 `payload`에 서버의 JSON 전체를 보관한다.
 * 변경은 상위 항목보다 먼저 올 수 있고 한 쪽씩 저장되므로 외래키를 두지 않는다. 읽을 때 JOIN으로 맞춘다.
 */

/** 두 사람이 쓰는 장소. 별칭과 메모는 [PlaceProfileRow]에 있다. [searchText]는 이름을 `PlaceText.searchable`로 바꿔 줄마다 하나씩 담는다. */
@Entity(tableName = "place", indices = [Index("category"), Index("areaCode")])
data class PlaceRow(
    @PrimaryKey val id: String,
    val source: String,
    val name: String,
    val nameKo: String?,
    val nameJa: String?,
    val searchText: String,
    val category: String,
    val countryCode: String,
    val areaCode: String?,
    val lat: Double,
    val lng: Double,
    val openingHours: String?, // OSM opening_hours 문법
    val googlePlaceId: String?,
    val payload: String,
)

/** 두 사람이 적은 별칭과 메모. [id]는 장소의 번호와 같다. */
@Entity(tableName = "place_profile")
data class PlaceProfileRow(
    @PrimaryKey val id: String,
    val alias: String?,
    val memo: String?,
    val hidden: Boolean,
    val payload: String,
)

/** 방문. 확인 전(`suggested`)과 제외한 것(`rejected`)도 들어 있다. */
@Entity(
    tableName = "visit",
    indices = [Index("placeId", "arrivedAtMs"), Index("visitedOn"), Index("state", "arrivedAtMs"), Index("tripId")],
)
data class VisitRow(
    @PrimaryKey val id: String,
    val placeId: String?, // 장소를 정하지 않은 방문은 null
    val placeName: String,
    val tripId: String?,
    val cardId: String?,
    val state: String,
    val source: String,
    val arrivedAtMs: Long,
    val visitedOn: String, // 현지 날짜
    val areaCode: String?,
    val lat: Double?,
    val lng: Double?,
    val spentMinorJpy: Long?, // 동기화에서는 비어 있다. 쓴 돈은 [VisitDao.observeSpent]로 구한다
    val payload: String,
)

@Entity(tableName = "visit_dish", indices = [Index("visitId")])
data class VisitDishRow(
    @PrimaryKey val id: String,
    val visitId: String,
    val name: String,
    val nameKo: String?,
    val priceMinor: Long?,
    val currency: String?,
    val payload: String,
)

@Entity(tableName = "wish_place", indices = [Index("placeId")])
data class WishPlaceRow(
    @PrimaryKey val id: String,
    val placeId: String,
    val tripId: String?,
    val notifyNearby: Boolean,
    val archived: Boolean,
    val createdAtMs: Long,
    val payload: String,
)

/** 내 기록 제외 구역. 집이나 직장의 좌표이므로 로그와 오류 보고에 남기지 않는다. */
@Entity(tableName = "private_zone")
data class PrivateZoneRow(
    @PrimaryKey val id: String,
    val label: String,
    override val lat: Double,
    override val lng: Double,
    override val radiusM: Int,
    val payload: String,
) : ZoneInfo {
    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "PrivateZoneRow($id)"
}

/** 이 휴대폰에 등록한 알림 구역. 재부팅한 뒤 인터넷이 없어도 다시 등록할 수 있게 둔다. */
@Entity(tableName = "geofence_item", indices = [Index("kind")])
data class GeofenceItemRow(
    @PrimaryKey val id: String, // 지오펜스의 requestId
    val kind: String,
    val refId: String, // 일정은 카드의 번호, 나머지는 장소의 번호
    val name: String,
    val lat: Double,
    val lng: Double,
    val radiusM: Int,
    val transition: String,
    val dwellMinutes: Int?,
    val expiresAtMs: Long,
) {
    companion object {
        const val TODAY = "today"
        const val WISH = "wish"
        const val REVISIT = "revisit"
        const val ROAD_STATION = "road_station"
    }
}

/** 마지막으로 받은 추천. Google과 Hot Pepper의 값은 `DiscoverSnapshots`가 지우고 저장한다. */
@Entity(tableName = "discover_snapshot", primaryKeys = ["kind", "key"])
data class DiscoverSnapshotRow(val kind: String, val key: String, val payload: String, val fetchedAt: Long) {
    companion object {
        const val NEARBY = "nearby"
        const val WEEKEND = "weekend"
        const val REVISIT = "revisit"
        const val AREAS = "areas"
    }
}

/** 한 번에 보낼 지난 방문 묶음. [id]가 그대로 Idempotency-Key이고 [body]는 `/visits:batch`의 본문이다. */
@Entity(tableName = "visit_batch", indices = [Index("state", "createdAt")])
data class VisitBatchRow(
    @PrimaryKey val id: String,
    val body: String,
    val count: Int,
    val state: String = QUEUED,
    val attempts: Int = 0,
    val nextAttemptAt: Long = 0,
    val createdAt: Long,
) {
    companion object {
        const val QUEUED = "queued"
        const val DONE = "done"
        const val FAILED = "failed"
    }
}

/** 목록과 지도에 쓰는 장소 한 곳. 방문은 확정한 것만 센다. */
data class PlaceSummary(
    @Embedded val place: PlaceRow,
    val alias: String?,
    val memo: String?,
    val visitCount: Int,
    val lastVisitedOn: String?,
    val wishId: String?, // 찜한 곳이면 그 번호
)

/** 시·군·구 하나의 방문 수 */
data class AreaVisits(val areaCode: String, val visitCount: Int, val firstOn: String, val lastOn: String)

/** 방문 하나에 쓴 돈. 내가 볼 수 있는 거래만 더한다. */
data class VisitSpent(val visitId: String, val spentMinorJpy: Long)

data class VisitBatchCounts(val waiting: Int, val failed: Int)

private const val SUMMARY = """
    SELECT p.*, f.alias AS alias, f.memo AS memo, coalesce(v.visits, 0) AS visitCount, v.lastOn AS lastVisitedOn, w.wishId AS wishId
    FROM place p LEFT JOIN place_profile f ON f.id = p.id
      LEFT JOIN (SELECT placeId, count(*) AS visits, max(visitedOn) AS lastOn FROM visit WHERE state = 'confirmed' GROUP BY placeId) v ON v.placeId = p.id
      LEFT JOIN (SELECT placeId, min(id) AS wishId FROM wish_place WHERE NOT archived GROUP BY placeId) w ON w.placeId = p.id
"""

@Dao
interface PlaceDao {
    @Upsert
    suspend fun save(row: PlaceRow)

    @Query("SELECT * FROM place WHERE id = :id")
    suspend fun find(id: String): PlaceRow?

    @Query("DELETE FROM place WHERE id = :id")
    suspend fun delete(id: String)

    @Query("$SUMMARY WHERE p.id = :id")
    fun observe(id: String): Flow<PlaceSummary?>

    /** 다녀온 곳. 최근에 다녀온 곳부터 */
    @Query("$SUMMARY WHERE v.visits > 0 AND NOT coalesce(f.hidden, 0) ORDER BY v.lastOn DESC, p.id")
    fun observeVisited(): Flow<List<PlaceSummary>>

    /** 찜한 곳. 최근에 찜한 곳부터. 번호는 UUIDv7이라 시간순이다. */
    @Query("$SUMMARY WHERE w.wishId IS NOT NULL AND NOT coalesce(f.hidden, 0) ORDER BY w.wishId DESC")
    fun observeWished(): Flow<List<PlaceSummary>>

    /**
     * 다녀왔거나 찜한 곳에서 이름, 별칭, 메모, 먹은 메뉴로 찾는다.
     * [name]은 `PlaceText.searchable`로 바꾼 글, [text]는 입력한 글이다. [text]가 비어 있으면 모두 나온다.
     */
    @Query(
        """
        $SUMMARY WHERE (v.visits > 0 OR w.wishId IS NOT NULL) AND NOT coalesce(f.hidden, 0) AND (
          (:name <> '' AND instr(p.searchText, :name)) OR instr(lower(f.alias), lower(:text)) OR instr(lower(f.memo), lower(:text))
          OR EXISTS (
            SELECT 1 FROM visit s JOIN visit_dish d ON d.visitId = s.id WHERE s.placeId = p.id AND s.state = 'confirmed'
              AND (instr(lower(d.name), lower(:text)) OR instr(lower(d.nameKo), lower(:text)))))
        ORDER BY v.lastOn DESC, p.id LIMIT :limit
        """,
    )
    fun search(name: String, text: String, limit: Int): Flow<List<PlaceSummary>>

    /** 사각형 안의 다녀왔거나 찜한 곳. 거리로 거르고 정렬하는 일은 부르는 쪽이 한다. */
    @Query(
        """
        $SUMMARY WHERE (v.visits > 0 OR w.wishId IS NOT NULL) AND NOT coalesce(f.hidden, 0)
          AND p.lat BETWEEN :south AND :north AND p.lng BETWEEN :west AND :east
        """,
    )
    suspend fun within(south: Double, west: Double, north: Double, east: Double): List<PlaceSummary>
}

@Dao
interface PlaceProfileDao {
    @Upsert
    suspend fun save(row: PlaceProfileRow)

    @Query("SELECT * FROM place_profile WHERE id = :id")
    suspend fun find(id: String): PlaceProfileRow?

    @Query("DELETE FROM place_profile WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM place_profile WHERE id = :id")
    fun observe(id: String): Flow<PlaceProfileRow?>
}

@Dao
interface VisitDao {
    @Upsert
    suspend fun save(row: VisitRow)

    @Query("SELECT * FROM visit WHERE id = :id")
    suspend fun find(id: String): VisitRow?

    @Query("DELETE FROM visit WHERE id = :id")
    suspend fun deleteRow(id: String)

    @Query("DELETE FROM visit_dish WHERE visitId = :id")
    suspend fun deleteDishes(id: String)

    /** 서버는 방문을 지울 때 메뉴의 삭제를 따로 보내지 않는다. */
    @Transaction
    suspend fun delete(id: String) {
        deleteRow(id)
        deleteDishes(id)
    }

    @Query("SELECT * FROM visit WHERE id = :id")
    fun observeOne(id: String): Flow<VisitRow?>

    /** 장소 한 곳의 확정한 방문. 최근 것부터 */
    @Query("SELECT * FROM visit WHERE placeId = :placeId AND state = 'confirmed' ORDER BY arrivedAtMs DESC, id DESC")
    fun observePlace(placeId: String): Flow<List<VisitRow>>

    @Query("SELECT * FROM visit WHERE placeId = :placeId AND state = 'confirmed' ORDER BY arrivedAtMs DESC, id DESC LIMIT 1")
    suspend fun latest(placeId: String): VisitRow?

    /** 확인함에 넣을 방문. 오래된 것부터 */
    @Query("SELECT * FROM visit WHERE state = 'suggested' ORDER BY arrivedAtMs, id")
    fun observeSuggested(): Flow<List<VisitRow>>

    /** 날짜 범위의 확정한 방문. [from]과 [to]는 현지 날짜(`2027-01-05`)이다. */
    @Query("SELECT * FROM visit WHERE visitedOn BETWEEN :from AND :to AND state = 'confirmed' ORDER BY arrivedAtMs, id")
    fun observe(from: String, to: String): Flow<List<VisitRow>>

    @Query("SELECT * FROM visit WHERE tripId = :tripId AND state = 'confirmed' ORDER BY arrivedAtMs, id")
    fun observeTrip(tripId: String): Flow<List<VisitRow>>

    /** 다녀온 시·군·구. 일본은 5자리, 한국은 `KR-`로 시작하는 번호이다. */
    @Query(
        """
        SELECT areaCode, count(*) AS visitCount, min(visitedOn) AS firstOn, max(visitedOn) AS lastOn FROM visit
        WHERE state = 'confirmed' AND areaCode IS NOT NULL GROUP BY areaCode ORDER BY areaCode
        """,
    )
    fun observeAreas(): Flow<List<AreaVisits>>

    /** 장소 한 곳의 방문마다 쓴 돈. 방문과 연결된 거래를 휴대폰에서 더한다. */
    @Query(
        """
        SELECT v.id AS visitId, sum(CASE t.type WHEN 'refund' THEN -t.baseMinorJpy ELSE t.baseMinorJpy END) AS spentMinorJpy
        FROM visit v JOIN transactions t ON json_extract(t.payload, '$.visit_id') = v.id
        WHERE v.placeId = :placeId AND t.type IN ('expense', 'refund') AND t.status <> 'voided' AND NOT t.hidden GROUP BY v.id
        """,
    )
    fun observeSpent(placeId: String): Flow<List<VisitSpent>>
}

@Dao
interface VisitDishDao {
    @Upsert
    suspend fun save(row: VisitDishRow)

    @Query("SELECT * FROM visit_dish WHERE id = :id")
    suspend fun find(id: String): VisitDishRow?

    @Query("DELETE FROM visit_dish WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM visit_dish WHERE visitId = :visitId ORDER BY id")
    fun observe(visitId: String): Flow<List<VisitDishRow>>

    @Query("SELECT * FROM visit_dish WHERE visitId = :visitId ORDER BY id")
    suspend fun ofVisit(visitId: String): List<VisitDishRow>

    /** 장소 한 곳에서 먹은 모든 메뉴. 최근 방문부터 */
    @Query("SELECT d.* FROM visit_dish d JOIN visit v ON v.id = d.visitId WHERE v.placeId = :placeId AND v.state = 'confirmed' ORDER BY v.arrivedAtMs DESC, d.id")
    fun observePlace(placeId: String): Flow<List<VisitDishRow>>
}

@Dao
interface WishPlaceDao {
    @Upsert
    suspend fun save(row: WishPlaceRow)

    @Query("SELECT * FROM wish_place WHERE id = :id")
    suspend fun find(id: String): WishPlaceRow?

    @Query("DELETE FROM wish_place WHERE id = :id")
    suspend fun delete(id: String)

    /** 보관하지 않은 찜. 한 장소에 하나뿐이지만 두 휴대폰에서 동시에 만들면 잠시 둘일 수 있다. */
    @Query("SELECT * FROM wish_place WHERE placeId = :placeId AND NOT archived ORDER BY id LIMIT 1")
    fun observePlace(placeId: String): Flow<WishPlaceRow?>

    @Query("SELECT * FROM wish_place WHERE NOT archived ORDER BY createdAtMs DESC, id DESC")
    fun observeActive(): Flow<List<WishPlaceRow>>
}

@Dao
interface PrivateZoneDao {
    @Upsert
    suspend fun save(row: PrivateZoneRow)

    @Query("SELECT * FROM private_zone WHERE id = :id")
    suspend fun find(id: String): PrivateZoneRow?

    @Query("DELETE FROM private_zone WHERE id = :id")
    suspend fun delete(id: String)

    /** 방문과 위치를 남기거나 지오펜스를 등록하기 전에 `PlaceZones.isPrivate`에 넘긴다. */
    @Query("SELECT * FROM private_zone ORDER BY label, id")
    suspend fun all(): List<PrivateZoneRow>

    @Query("SELECT * FROM private_zone ORDER BY label, id")
    fun observeAll(): Flow<List<PrivateZoneRow>>
}

@Dao
interface GeofenceItemDao {
    @Insert
    suspend fun insert(rows: List<GeofenceItemRow>)

    @Query("DELETE FROM geofence_item")
    suspend fun clear()

    /** 등록한 목록을 통째로 바꾼다. */
    @Transaction
    suspend fun replace(rows: List<GeofenceItemRow>) {
        clear()
        insert(rows)
    }

    @Query("SELECT * FROM geofence_item WHERE id = :id")
    suspend fun find(id: String): GeofenceItemRow?

    @Query("SELECT * FROM geofence_item WHERE expiresAtMs > :now ORDER BY kind, id")
    suspend fun active(now: Long): List<GeofenceItemRow>
}

@Dao
interface DiscoverSnapshotDao {
    @Upsert
    suspend fun save(row: DiscoverSnapshotRow)

    @Query("SELECT * FROM discover_snapshot WHERE kind = :kind AND key = :key")
    fun observe(kind: String, key: String): Flow<DiscoverSnapshotRow?>
}

@Dao
interface VisitBatchDao {
    @Insert
    suspend fun add(rows: List<VisitBatchRow>)

    @Upsert
    suspend fun save(row: VisitBatchRow)

    /** 지금 보낼 묶음. 아직 서버에 없는 여행이 들어 있으면 그 여행을 보낸 뒤에 보낸다. */
    @Query(
        """
        SELECT * FROM visit_batch b WHERE state = 'queued' AND nextAttemptAt <= :now
          AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.entity = 'trip' AND o.method = 'POST' AND o.path = 'trips' AND instr(b.body, o.entityId))
        ORDER BY createdAt, id LIMIT 1
        """,
    )
    suspend fun next(now: Long): VisitBatchRow?

    @Query("SELECT min(nextAttemptAt) FROM visit_batch WHERE state = 'queued' AND nextAttemptAt > :now")
    suspend fun nextAttemptAt(now: Long): Long?

    /** 여행의 임시 ID를 서버가 발급한 ID로 바꾼다. 아직 보내지 않은 묶음이므로 키는 그대로 쓴다. */
    @Query("UPDATE visit_batch SET body = replace(body, :temporary, :id) WHERE state = 'queued' AND instr(body, :temporary)")
    suspend fun moveTrip(temporary: String, id: String)

    @Query("SELECT coalesce(sum(CASE state WHEN 'queued' THEN count ELSE 0 END), 0) AS waiting, coalesce(sum(CASE state WHEN 'failed' THEN count ELSE 0 END), 0) AS failed FROM visit_batch")
    fun observeCounts(): Flow<VisitBatchCounts>

    @Query("DELETE FROM visit_batch WHERE state = :state")
    suspend fun delete(state: String)
}
