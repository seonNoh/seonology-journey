package com.seonology.journey.data.local

import androidx.room.Entity
import androidx.room.Index
import androidx.room.PrimaryKey

/*
 * 오프라인 열람용 Room 미러(설계서 8.4).
 * 서버 응답 본문(JSON)을 그대로 두고, 조회·정렬에 쓰는 열만 따로 뽑아 둔다.
 */

@Entity(tableName = "trips")
data class TripEntity(
    @PrimaryKey val id: String,
    val status: String,
    val startDate: String,
    val endDate: String,
    val json: String,
    /** 일차·카드·바우처까지 미러링한 시각(ms). 목록만 받은 여정은 null. */
    val mirroredAt: Long?,
)

@Entity(tableName = "trip_days", indices = [Index("tripId")])
data class TripDayEntity(
    @PrimaryKey val id: String,
    val tripId: String,
    val dayNumber: Int,
    val travelDate: String,
    val json: String,
)

@Entity(tableName = "plan_cards", indices = [Index("tripId"), Index("dayId")])
data class PlanCardEntity(
    @PrimaryKey val id: String,
    val tripId: String,
    val dayId: String?,
    val category: String,
    val sortOrder: Double,
    val startAt: String?,
    val json: String,
)

/** 미디어 메타데이터. 바우처는 원본 파일을 기기에 내려받아 localPath 에 둔다. */
@Entity(tableName = "media", indices = [Index("tripId"), Index("mediaType")])
data class MediaEntity(
    @PrimaryKey val id: String,
    val tripId: String?,
    val cardId: String?,
    val mediaType: String,
    val takenAt: String?,
    val json: String,
    val localPath: String?,
)

/** 지도 화면에서 저장한 정적 이미지. 키는 `tripId` 또는 `tripId:dayId`. */
@Entity(tableName = "map_thumbnails")
data class MapThumbnailEntity(
    @PrimaryKey val key: String,
    val tripId: String,
    val path: String,
    val createdAt: Long,
)

/** 촬영·공유로 들어온 업로드 대기열(설계서 6.6). */
@Entity(tableName = "upload_queue", indices = [Index("state"), Index(value = ["tripId", "sha256"])])
data class UploadEntity(
    @PrimaryKey val id: String,
    val tripId: String,
    val localPath: String,
    val mimeType: String,
    val mediaType: String,
    val byteSize: Long,
    val sha256: String?,
    val state: String,
    val attempts: Int,
    val lastError: String?,
    val mediaId: String?,
    val createdAt: Long,
)

object UploadState {
    const val QUEUED = "queued"
    const val DONE = "done"
    const val DUPLICATE = "duplicate"
    const val FAILED = "failed"
}

@Entity(tableName = "kv")
data class KeyValueEntity(
    @PrimaryKey val key: String,
    val value: String,
)
