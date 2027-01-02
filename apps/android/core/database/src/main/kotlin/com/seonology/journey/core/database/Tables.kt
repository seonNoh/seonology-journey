package com.seonology.journey.core.database

import androidx.room3.ColumnInfo
import androidx.room3.Entity
import androidx.room3.Index
import androidx.room3.PrimaryKey

/** 서버에 아직 보내지 않은 변경. 화면 자료와 같은 트랜잭션에서 넣는다. */
@Entity(tableName = "outbox", indices = [Index("entityId", "createdAt"), Index("state", "createdAt")])
data class OutboxEntry(
    @PrimaryKey val opId: String, // UUIDv7. 그대로 Idempotency-Key로 보낸다
    val entity: String,
    val entityId: String,
    val parentId: String? = null, // 아직 서버에 없는 여행의 카드처럼 먼저 보내야 하는 항목
    val method: String,
    val path: String,
    val resource: String? = null, // 충돌했을 때 최신 값을 읽을 주소. 동작 요청은 path와 다르다
    val baseVersion: Int? = null,
    val base: String? = null, // 고치기 전의 값
    val body: String? = null,
    val theirs: String? = null, // 충돌했을 때 서버의 값
    val state: String = PENDING,
    val attempts: Int = 0,
    val nextAttemptAt: Long = 0,
    val lastError: String? = null,
    val createdAt: Long,
) {
    companion object {
        const val PENDING = "pending"
        const val SENDING = "sending"
        const val CONFLICT = "conflict"
        const val REJECTED = "rejected"
    }
}

/** 받은 항목의 버전. 처음부터 다시 받을 때 서버에서 없어진 항목을 찾는 데 쓴다. */
@Entity(tableName = "sync_index", primaryKeys = ["entity", "id"], indices = [Index("generation")])
data class SyncIndex(val entity: String, val id: String, val version: Int, val generation: Int)

@Entity(tableName = "sync_state")
data class SyncState(@PrimaryKey val id: Int = 1, val cursor: String?, val generation: Int, val complete: Boolean, val entities: String)

/** 만들기 요청의 임시 ID와 서버가 발급한 ID. 임시 ID로 열어 둔 화면과 아직 옛 ID로 저장하는 변경을 새 ID로 옮긴다. */
@Entity(tableName = "id_alias", indices = [Index("createdAt")])
data class IdAlias(@PrimaryKey val temporary: String, val id: String, val entity: String, val createdAt: Long)

/**
 * 거래. 목록과 합계에 쓰는 열만 따로 두고 나머지는 서버가 보낸 JSON을 그대로 보관한다.
 * [categoryId]는 목록의 아이콘에 쓰는 대표 분류이다. 분류별 합계와 계정별 목록은 `transaction_splits`, `transaction_entries`로 구한다.
 * 기본값이 있는 열은 버전 2에서 추가했다. 기본값은 `Migration(1, 2)`의 SQL과 같아야 한다.
 */
@Entity(
    tableName = "transactions",
    indices = [Index("bookedOn", "id"), Index("tripId"), Index("categoryId", "bookedOn"), Index("reviewState", "bookedOn"), Index("refundOf")],
)
data class TransactionRow(
    @PrimaryKey val id: String,
    val type: String,
    val status: String,
    val bookedOn: String,
    val baseMinorJpy: Long,
    val merchant: String?,
    val categoryId: String?,
    val tripId: String?,
    val private: Boolean,
    val payload: String,
    @ColumnInfo(defaultValue = "JPY") val currency: String = "JPY", // 거래의 통화
    @ColumnInfo(defaultValue = "0") val totalMinor: Long = 0, // currency의 최소 단위
    val originalMinor: Long? = null, // 계정의 통화와 다른 통화로 결제했을 때의 현지 금액
    val originalCurrency: String? = null,
    @ColumnInfo(defaultValue = "0") val estimated: Boolean = false, // 엔 금액이 추정이면 「약」을 붙인다
    @ColumnInfo(defaultValue = "confirmed") val reviewState: String = "confirmed",
    @ColumnInfo(defaultValue = "") val occurredAt: String = "",
    @ColumnInfo(defaultValue = "Asia/Tokyo") val occurredTz: String = "Asia/Tokyo",
    @ColumnInfo(defaultValue = "shared") val scope: String = "shared",
    @ColumnInfo(defaultValue = "0") val oneOff: Boolean = false, // 예산의 하루 지출 속도에서 뺀다
    val refundOf: String? = null,
    @ColumnInfo(defaultValue = "0") val hidden: Boolean = false, // 휴지통에 있는 거래. 목록과 합계에서 뺀다
)

/**
 * 올릴 파일 하나. 조각별 진행은 서버가 R2에서 읽어 돌려주므로 저장하지 않는다.
 * 기본값이 있는 열은 버전 4에서 추가했다. 기본값은 `Migration(3, 4)`의 SQL과 같아야 한다.
 */
@Entity(tableName = "upload_items", indices = [Index("state", "createdAt"), Index("mediaId", "role", unique = true), Index("tripId")])
data class UploadItem(
    @PrimaryKey val id: String, // UUIDv7. 다시 시작해도 같은 업로드로 이어진다
    val mediaId: String,
    val role: String,
    val uri: String,
    val request: String, // POST /uploads 본문
    val byteSize: Long,
    val needsWifi: Boolean,
    val needsCharging: Boolean,
    val state: String = QUEUED,
    val sentBytes: Long = 0,
    val attempts: Int = 0,
    val lastError: String? = null,
    val createdAt: Long,
    val tripId: String? = null, // `media:presign` 주소에 들어간다. 여행에 넣지 않는 파일은 null
    @ColumnInfo(defaultValue = "0") val priority: Int = PRIORITY_NORMAL, // 작은 값부터 보낸다
    @ColumnInfo(defaultValue = "0") val allowMetered: Boolean = false, // 「이번만 허용」. [needsWifi]여도 모바일 데이터로 보낸다
    @ColumnInfo(defaultValue = "0") val paused: Boolean = false, // 사람이 멈춘 파일
    @ColumnInfo(defaultValue = "0") val nextAttemptAt: Long = 0, // 실패한 뒤 다시 보낼 시각
) {
    companion object {
        /** 사진 원본과 포스터 */
        const val PRIORITY_NORMAL = 0
        const val PRIORITY_PLAYBACK = 1

        /** 짧은 미리보기와 모션 포토 */
        const val PRIORITY_PREVIEW = 2

        /** 동영상 원본. 재생본을 먼저 올려 다른 사람이 바로 볼 수 있게 한다. */
        const val PRIORITY_VIDEO_ORIGINAL = 3

        const val QUEUED = "queued"
        const val DONE = "done"
        const val FAILED = "failed"
    }
}
