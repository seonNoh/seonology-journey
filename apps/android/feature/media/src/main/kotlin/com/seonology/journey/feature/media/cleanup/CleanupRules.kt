package com.seonology.journey.feature.media.cleanup

import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.ProcessingStatus
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.ApiJson

/** 즐겨찾기한 사진과 사람이 고른 대표. 정리할 때 지우지 않는다. */
internal val MediaItem.isProtected get() = isFavorite || primaryLocked == true

/** 휴지통을 비우면 줄어드는 서버의 용량. 원본을 보관하지 않은 동영상은 0이다. */
internal val MediaItem.freedBytes get() = if (originalState == null || originalState == OriginalState.STORED) byteSize else 0L

/** 남길 사진이 정해진 묶음. 나머지 두 종류는 지울 사진을 사람이 고른다. */
internal val CleanupGroup.Kind.hasCover get() = this == CleanupGroup.Kind.BURST || this == CleanupGroup.Kind.DUPLICATE

/** 목록을 다시 받아도 고른 사진이 남도록 묶음의 이름으로 쓴다. */
internal val CleanupGroup.key get() = "${kind.value}:${mediaIds.firstOrNull()}"

/** 지울 수 있는 사진. 대표와 보호하는 사진은 고를 수 없다. */
internal fun CleanupGroup.removable(): List<MediaItem> = items.filter { !it.isProtected && it.id !in keepIds }

/** 처음에 고른 사진. 묶음은 대표만 남기고, 흔들린 사진과 큰 동영상은 아무것도 고르지 않는다. */
internal fun CleanupGroup.defaultPicks(): Set<String> = if (kind.hasCover) removable().mapTo(LinkedHashSet()) { it.id } else emptySet()

/**
 * 휴대폰의 원본을 지울 수 있는지. 네 조건을 모두 만족해야 한다.
 * 전송을 마쳤고, 서버가 처리를 끝냈고, 서버에 원본이 있고, NAS에도 복사됐다.
 */
internal object PhoneOriginalRule {
    fun allows(upload: UploadItem, detail: MediaDetail): Boolean =
        upload.role == UploadRole.ORIGINAL.value && upload.state == UploadItem.DONE && upload.mediaId == detail.media.id &&
            detail.processingStatus == ProcessingStatus.READY && detail.originalState == OriginalState.STORED && detail.backedUpAt != null &&
            sha256(upload).equals(detail.media.sha256Hex, ignoreCase = true)

    /** 올릴 때 계산한 SHA-256. 읽을 수 없으면 null이며 그 사진은 지우지 않는다. */
    fun sha256(upload: UploadItem): String? =
        runCatching { ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), upload.request).sha256Hex }.getOrNull()
}
