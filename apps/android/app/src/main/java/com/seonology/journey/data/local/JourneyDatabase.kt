package com.seonology.journey.data.local

import android.content.Context
import androidx.room.Dao
import androidx.room.Database
import androidx.room.Query
import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.room.Transaction
import androidx.room.Upsert
import kotlinx.coroutines.flow.Flow

@Dao
interface TripDao {
    @Query("SELECT * FROM trips ORDER BY startDate DESC")
    fun observeTrips(): Flow<List<TripEntity>>

    @Query("SELECT * FROM trips")
    suspend fun trips(): List<TripEntity>

    @Query("SELECT * FROM trips WHERE id = :id")
    suspend fun trip(id: String): TripEntity?

    @Upsert
    suspend fun upsertTrips(items: List<TripEntity>)

    @Query("SELECT * FROM trip_days WHERE tripId = :tripId ORDER BY dayNumber")
    fun observeDays(tripId: String): Flow<List<TripDayEntity>>

    @Query("SELECT * FROM trip_days WHERE tripId = :tripId ORDER BY dayNumber")
    suspend fun days(tripId: String): List<TripDayEntity>

    @Query("SELECT * FROM plan_cards WHERE tripId = :tripId ORDER BY sortOrder")
    fun observeCards(tripId: String): Flow<List<PlanCardEntity>>

    @Query("SELECT * FROM plan_cards WHERE tripId = :tripId ORDER BY sortOrder")
    suspend fun cards(tripId: String): List<PlanCardEntity>

    @Upsert
    suspend fun upsertCards(items: List<PlanCardEntity>)

    @Query("DELETE FROM plan_cards WHERE id = :id")
    suspend fun deleteCard(id: String)

    @Query("DELETE FROM trips")
    suspend fun clearTrips()

    @Query("DELETE FROM trip_days")
    suspend fun clearDays()

    @Query("DELETE FROM plan_cards")
    suspend fun clearCards()

    @Query("DELETE FROM trip_days WHERE tripId = :tripId")
    suspend fun deleteDays(tripId: String)

    @Query("DELETE FROM plan_cards WHERE tripId = :tripId")
    suspend fun deleteCards(tripId: String)

    @Upsert
    suspend fun upsertDays(items: List<TripDayEntity>)

    @Query("UPDATE trips SET mirroredAt = :at WHERE id = :tripId")
    suspend fun markMirrored(tripId: String, at: Long)

    /** 한 여정의 일차·카드를 통째로 바꾼다. 서버에서 지워진 카드가 남지 않게 한다. */
    @Transaction
    suspend fun replaceTripContents(tripId: String, days: List<TripDayEntity>, cards: List<PlanCardEntity>, at: Long) {
        deleteDays(tripId)
        deleteCards(tripId)
        upsertDays(days)
        upsertCards(cards)
        markMirrored(tripId, at)
    }
}

@Dao
interface MediaDao {
    @Query("SELECT * FROM media WHERE tripId = :tripId AND mediaType = :type ORDER BY takenAt DESC")
    fun observe(tripId: String, type: String): Flow<List<MediaEntity>>

    @Query("SELECT * FROM media WHERE mediaType != 'voucher' ORDER BY takenAt DESC")
    fun observeGallery(): Flow<List<MediaEntity>>

    @Query("SELECT * FROM media WHERE id = :id")
    suspend fun get(id: String): MediaEntity?

    @Upsert
    suspend fun upsert(items: List<MediaEntity>)

    @Query("DELETE FROM media WHERE tripId = :tripId AND mediaType = :type")
    suspend fun deleteByTrip(tripId: String, type: String)

    @Query("DELETE FROM media WHERE mediaType != 'voucher'")
    suspend fun clearGallery()

    @Query("DELETE FROM media")
    suspend fun clearAll()

    @Query("DELETE FROM map_thumbnails")
    suspend fun clearThumbnails()

    @Query("SELECT * FROM map_thumbnails WHERE tripId = :tripId")
    fun observeThumbnails(tripId: String): Flow<List<MapThumbnailEntity>>

    @Upsert
    suspend fun upsertThumbnail(item: MapThumbnailEntity)
}

@Dao
interface UploadDao {
    @Query("SELECT * FROM upload_queue ORDER BY createdAt DESC")
    fun observeAll(): Flow<List<UploadEntity>>

    @Query("SELECT * FROM upload_queue WHERE state = 'queued' ORDER BY createdAt")
    suspend fun queued(): List<UploadEntity>

    @Query("SELECT * FROM upload_queue WHERE id = :id")
    suspend fun get(id: String): UploadEntity?

    @Query(
        "SELECT * FROM upload_queue WHERE tripId = :tripId AND sha256 = :sha256 " +
            "AND state IN ('done', 'duplicate') AND id != :exceptId LIMIT 1",
    )
    suspend fun findFinished(tripId: String, sha256: String, exceptId: String): UploadEntity?

    @Upsert
    suspend fun upsert(item: UploadEntity)

    @Query("UPDATE upload_queue SET state = 'queued', lastError = NULL WHERE state = 'failed'")
    suspend fun requeueFailed(): Int
}

@Dao
interface KeyValueDao {
    @Query("SELECT value FROM kv WHERE `key` = :key")
    suspend fun get(key: String): String?

    @Query("SELECT value FROM kv WHERE `key` = :key")
    fun observe(key: String): Flow<String?>

    @Upsert
    suspend fun put(item: KeyValueEntity)

    @Query("DELETE FROM kv")
    suspend fun clear()
}

@Database(
    entities = [
        TripEntity::class,
        TripDayEntity::class,
        PlanCardEntity::class,
        MediaEntity::class,
        MapThumbnailEntity::class,
        UploadEntity::class,
        KeyValueEntity::class,
    ],
    version = 1,
    exportSchema = true,
)
abstract class JourneyDatabase : RoomDatabase() {
    abstract fun trips(): TripDao
    abstract fun media(): MediaDao
    abstract fun uploads(): UploadDao
    abstract fun kv(): KeyValueDao

    companion object {
        fun create(context: Context): JourneyDatabase =
            Room.databaseBuilder(context, JourneyDatabase::class.java, "journey.db").build()
    }
}
