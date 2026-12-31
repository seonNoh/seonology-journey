package com.seonology.journey.core.database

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

/** 거래. 목록과 합계에 쓰는 열만 따로 두고 나머지는 서버가 보낸 JSON을 그대로 보관한다. */
@Entity(tableName = "transactions", indices = [Index("bookedOn", "id"), Index("tripId"), Index("categoryId", "bookedOn")])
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
)

/** 올릴 파일 하나. 조각별 진행은 서버가 R2에서 읽어 돌려주므로 저장하지 않는다. */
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
) {
    companion object {
        const val QUEUED = "queued"
        const val DONE = "done"
        const val FAILED = "failed"
    }
}
