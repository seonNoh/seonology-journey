package com.seonology.journey.feature.media.uploads

import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.ApiJson

/** 휴대폰의 연결과 충전 상태 */
internal data class DeviceConditions(val online: Boolean = true, val unmetered: Boolean = true, val charging: Boolean = false)

/** 화면의 구역. 이 순서로 보여 준다. */
internal enum class UploadStatus { SENDING, FAILED, WAITING, PAUSED }

/** 기다리는 이유 */
internal enum class UploadWait { NETWORK, WIFI_AND_CHARGING, WIFI, CHARGING, RETRY, TURN }

/** 파일의 종류 */
internal enum class UploadKind { PHOTO, VIDEO, POSTER, PLAYBACK, PREVIEW, MOTION }

/** 파일 하나. [name]은 파일의 원래 이름, [remainingMs]는 지금 속도로 남은 시간이며 모르면 null이다. */
internal data class UploadRow(
    val item: UploadItem,
    val kind: UploadKind,
    val status: UploadStatus,
    val wait: UploadWait? = null,
    val name: String? = null,
    val remainingMs: Long? = null,
) {
    val progress: Float get() = if (item.byteSize <= 0) 0f else (item.sentBytes.toFloat() / item.byteSize).coerceIn(0f, 1f)

    /** 「이번만 허용」을 쓸 수 있는 파일. 동영상 원본은 크기가 커서 항상 와이파이와 충전을 기다린다. */
    val canAllowMetered: Boolean
        get() = item.needsWifi && !item.needsCharging && !item.allowMetered && (status == UploadStatus.WAITING || status == UploadStatus.PAUSED)

    /** 파일이 없어졌거나 바뀌었거나 받지 않는 형식이면 다시 보내도 결과가 같다. */
    val canRetry: Boolean get() = status == UploadStatus.FAILED && item.lastError !in FINAL_ERRORS

    private companion object {
        val FINAL_ERRORS = setOf("file_missing", "file_changed", "unsupported_type")
    }
}

internal object UploadRows {
    fun build(items: List<UploadItem>, device: DeviceConditions, speed: UploadSpeed, now: Long): List<UploadRow> =
        items.filter { it.state != UploadItem.DONE }.map { row(it, device, speed, now) }
            .sortedWith(compareBy({ it.status }, { it.item.priority }, { it.item.createdAt }, { it.item.id }))

    private fun row(item: UploadItem, device: DeviceConditions, speed: UploadSpeed, now: Long): UploadRow {
        val request = runCatching { ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), item.request) }.getOrNull()
        val status = when {
            item.state == UploadItem.FAILED -> UploadStatus.FAILED
            item.paused -> UploadStatus.PAUSED
            speed.moving(item.id, now) -> UploadStatus.SENDING
            else -> UploadStatus.WAITING
        }
        return UploadRow(
            item = item,
            kind = kind(item.role, request?.mimeType),
            status = status,
            wait = if (status == UploadStatus.WAITING) wait(item, device, now) else null,
            name = request?.originalName?.takeIf { it.isNotBlank() },
            remainingMs = if (status == UploadStatus.SENDING) speed.remaining(item, now) else null,
        )
    }

    fun wait(item: UploadItem, device: DeviceConditions, now: Long): UploadWait {
        val wifi = item.needsWifi && !item.allowMetered && !device.unmetered
        val charging = item.needsCharging && !device.charging
        return when {
            !device.online -> UploadWait.NETWORK
            wifi && charging -> UploadWait.WIFI_AND_CHARGING
            wifi -> UploadWait.WIFI
            charging -> UploadWait.CHARGING
            item.nextAttemptAt > now -> UploadWait.RETRY
            else -> UploadWait.TURN
        }
    }

    private fun kind(role: String, mimeType: String?): UploadKind = when (role) {
        UploadRole.POSTER.value -> UploadKind.POSTER
        UploadRole.PLAYBACK.value -> UploadKind.PLAYBACK
        UploadRole.PREVIEW.value -> UploadKind.PREVIEW
        UploadRole.MOTION.value -> UploadKind.MOTION
        else -> if (mimeType?.startsWith("video/") == true) UploadKind.VIDEO else UploadKind.PHOTO
    }
}

/** 보낸 양이 바뀌는 것을 보고 전송 속도를 구한다. 전송 중이라는 상태는 DB에 없으므로 이것으로 판단한다. */
internal class UploadSpeed {
    private class Sample(val at: Long, val sent: Long)

    private val samples = HashMap<String, ArrayDeque<Sample>>()

    fun observe(items: List<UploadItem>, now: Long) {
        samples.keys.retainAll(items.mapTo(HashSet()) { it.id })
        items.forEach { item ->
            val seen = samples.getOrPut(item.id) { ArrayDeque() }
            val last = seen.lastOrNull()
            if (last != null && item.sentBytes < last.sent) seen.clear() // 처음부터 다시 보낸다
            if (last == null || item.sentBytes != last.sent) seen.addLast(Sample(now, item.sentBytes))
            while (seen.size > 2 && now - seen.first().at > WINDOW_MILLIS) seen.removeFirst()
        }
    }

    /** 화면을 연 뒤에 보낸 양이 늘었고, 마지막으로 늘어난 지 오래되지 않았다. */
    fun moving(id: String, now: Long): Boolean = samples[id]?.let { it.size > 1 && now - it.last().at <= STALL_MILLIS } == true

    fun remaining(item: UploadItem, now: Long): Long? {
        val seen = samples[item.id]?.takeIf { moving(item.id, now) } ?: return null
        val millis = seen.last().at - seen.first().at
        val bytes = seen.last().sent - seen.first().sent
        if (millis < MIN_MILLIS || bytes <= 0) return null
        return (item.byteSize - item.sentBytes).coerceAtLeast(0) * millis / bytes
    }

    private companion object {
        const val WINDOW_MILLIS = 30_000L
        const val STALL_MILLIS = 15_000L
        const val MIN_MILLIS = 1_000L
    }
}
