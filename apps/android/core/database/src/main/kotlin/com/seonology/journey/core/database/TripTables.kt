package com.seonology.journey.core.database

import androidx.room3.Dao
import androidx.room3.Entity
import androidx.room3.Index
import androidx.room3.PrimaryKey
import androidx.room3.Query
import androidx.room3.Upsert
import com.seonology.journey.core.model.CardInfo
import com.seonology.journey.core.model.DayInfo
import com.seonology.journey.core.model.TripInfo
import kotlinx.coroutines.flow.Flow

/*
 * 2단계의 항목 테이블. 이름은 서버의 동기화 종류와 같다.
 * 목록, 정렬, 검색에 쓰는 칸만 열로 두고 `payload`에 서버가 보낸 JSON 전체를 보관한다. 서버가 칸을 추가해도 테이블을 바꾸지 않는다.
 * `...Ms`는 비교와 정렬에 쓰는 UTC 밀리초이다.
 */

@Entity(tableName = "trip", indices = [Index("startDate")])
data class TripRow(
    @PrimaryKey override val id: String,
    val title: String,
    override val status: String,
    override val startDate: String,
    override val endDate: String,
    val timezone: String,
    val payload: String,
) : TripInfo

@Entity(tableName = "trip_day", indices = [Index("tripId", "dayNumber")])
data class TripDayRow(
    @PrimaryKey override val id: String,
    val tripId: String,
    val dayNumber: Int,
    override val travelDate: String,
    val payload: String,
) : DayInfo

@Entity(tableName = "plan_card", indices = [Index("tripId", "sortOrder"), Index("startAtMs")])
data class PlanCardRow(
    @PrimaryKey override val id: String,
    val tripId: String,
    override val dayId: String?,
    override val category: String,
    override val status: String,
    val title: String,
    override val startAt: String?,
    val startAtMs: Long?,
    val timezone: String,
    val sortOrder: Double,
    override val lat: Double?,
    override val lng: Double?,
    override val geofenceRadiusM: Int,
    override val bookingRef: String?,
    val payload: String,
    override val externalProvider: String? = null, // 좌표의 출처. `PlaceZones.coordinateSource`의 값
) : CardInfo

@Entity(tableName = "checklist", indices = [Index("tripId", "groupName", "sortOrder")])
data class ChecklistRow(
    @PrimaryKey val id: String,
    val tripId: String,
    val groupName: String,
    val title: String,
    val isChecked: Boolean,
    val sortOrder: Double,
    val payload: String,
)

/** 준비물 틀. 서버의 저장 주소가 아직 없어 읽기만 한다. */
@Entity(tableName = "checklist_template")
data class ChecklistTemplateRow(@PrimaryKey val id: String, val name: String, val season: String?, val payload: String)

/** 사진과 동영상. `payload`의 서명 주소는 15분 뒤 만료되므로 목록 API로 갱신한다. */
@Entity(tableName = "media", indices = [Index("tripId", "takenAtMs"), Index("takenAtMs"), Index("cardId")])
data class MediaRow(
    @PrimaryKey val id: String,
    val tripId: String?,
    val dayId: String?,
    val cardId: String?,
    val mediaType: String,
    val takenAtMs: Long, // 찍은 시각이 없으면 올린 시각
    val isFavorite: Boolean,
    val burstGroupId: String?,
    val isGroupPrimary: Boolean,
    val scene: String?,
    val payload: String,
)

/** 내 설정. `id`는 사용자 식별자이며 UUID가 아닐 수 있다. */
@Entity(tableName = "user_settings")
data class UserSettingsRow(@PrimaryKey val id: String, val locale: String, val theme: String, val payload: String)

/** 알림함. 서버의 읽음 처리 주소가 아직 없어 읽기만 한다. */
@Entity(tableName = "notification", indices = [Index("createdAtMs")])
data class NotificationRow(@PrimaryKey val id: String, val kind: String, val createdAtMs: Long, val readAtMs: Long?, val payload: String)

@Dao
interface TripDao {
    @Upsert
    suspend fun save(row: TripRow)

    @Query("SELECT * FROM trip WHERE id = :id")
    suspend fun find(id: String): TripRow?

    @Query("DELETE FROM trip WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM trip ORDER BY startDate, id")
    fun observeAll(): Flow<List<TripRow>>

    @Query("SELECT * FROM trip WHERE id = :id")
    fun observe(id: String): Flow<TripRow?>
}

@Dao
interface TripDayDao {
    @Upsert
    suspend fun save(row: TripDayRow)

    @Query("SELECT * FROM trip_day WHERE id = :id")
    suspend fun find(id: String): TripDayRow?

    @Query("DELETE FROM trip_day WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM trip_day WHERE tripId = :tripId ORDER BY dayNumber")
    fun observe(tripId: String): Flow<List<TripDayRow>>
}

@Dao
interface PlanCardDao {
    @Upsert
    suspend fun save(row: PlanCardRow)

    @Query("SELECT * FROM plan_card WHERE id = :id")
    suspend fun find(id: String): PlanCardRow?

    @Query("DELETE FROM plan_card WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM plan_card WHERE tripId = :tripId ORDER BY sortOrder, id")
    fun observe(tripId: String): Flow<List<PlanCardRow>>

    @Query("SELECT * FROM plan_card WHERE id = :id")
    fun observeOne(id: String): Flow<PlanCardRow?>

    /** 모든 여행에서 [now]부터 시작하는 일정. 끝냈거나 건너뛴 것은 뺀다. */
    @Query(
        """
        SELECT c.* FROM plan_card c JOIN trip t ON t.id = c.tripId
        WHERE c.startAtMs >= :now AND c.status NOT IN ('completed', 'skipped') ORDER BY c.startAtMs, c.sortOrder LIMIT :limit
        """,
    )
    fun observeUpcoming(now: Long, limit: Int): Flow<List<PlanCardRow>>
}

@Dao
interface ChecklistDao {
    @Upsert
    suspend fun save(row: ChecklistRow)

    @Query("SELECT * FROM checklist WHERE id = :id")
    suspend fun find(id: String): ChecklistRow?

    @Query("DELETE FROM checklist WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM checklist WHERE tripId = :tripId ORDER BY groupName, sortOrder, id")
    fun observe(tripId: String): Flow<List<ChecklistRow>>
}

@Dao
interface ChecklistTemplateDao {
    @Upsert
    suspend fun save(row: ChecklistTemplateRow)

    @Query("SELECT * FROM checklist_template WHERE id = :id")
    suspend fun find(id: String): ChecklistTemplateRow?

    @Query("DELETE FROM checklist_template WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM checklist_template ORDER BY name, id")
    fun observeAll(): Flow<List<ChecklistTemplateRow>>
}

@Dao
interface MediaDao {
    @Upsert
    suspend fun save(row: MediaRow)

    @Query("SELECT * FROM media WHERE id = :id")
    suspend fun find(id: String): MediaRow?

    @Query("DELETE FROM media WHERE id = :id")
    suspend fun delete(id: String)

    /** 여행 하나의 사진. 최근에 찍은 것부터 */
    @Query("SELECT * FROM media WHERE tripId = :tripId ORDER BY takenAtMs DESC, id DESC")
    fun observe(tripId: String): Flow<List<MediaRow>>

    @Query("SELECT * FROM media WHERE id = :id")
    fun observeOne(id: String): Flow<MediaRow?>
}

@Dao
interface UserSettingsDao {
    @Upsert
    suspend fun save(row: UserSettingsRow)

    @Query("SELECT * FROM user_settings WHERE id = :id")
    suspend fun find(id: String): UserSettingsRow?

    @Query("DELETE FROM user_settings WHERE id = :id")
    suspend fun delete(id: String)

    /** 서버는 로그인한 사람의 설정만 보내므로 한 줄이다. 처음 받기 전에는 null이다. */
    @Query("SELECT * FROM user_settings LIMIT 1")
    fun observe(): Flow<UserSettingsRow?>
}

@Dao
interface NotificationDao {
    @Upsert
    suspend fun save(row: NotificationRow)

    @Query("SELECT * FROM notification WHERE id = :id")
    suspend fun find(id: String): NotificationRow?

    @Query("DELETE FROM notification WHERE id = :id")
    suspend fun delete(id: String)

    @Query("SELECT * FROM notification ORDER BY createdAtMs DESC, id DESC")
    fun observeAll(): Flow<List<NotificationRow>>
}
