package com.seonology.journey.feature.media.download

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.feature.media.isVideo
import java.time.Instant
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/**
 * 내려받는 원본의 폴더와 이름. 이름은 서버의 `domain/media/filename.go`와 같은 `YYYYMMDD_HHMMSS_원래이름`이다.
 * 시각은 찍은 곳의 시각이고, 찍은 시각이 없으면 올린 시각을, 시간대를 모르면 일본 시각을 쓴다.
 */
internal object DownloadNames {
    /** 앱 카메라의 사진은 이 폴더에 바로 저장된다. 내려받은 파일은 여기에 직접 넣지 않는다. */
    const val ROOT = "Pictures/Journey/"

    /** 번호를 붙여도 파일 시스템의 한도 255바이트를 넘지 않는 길이 */
    private const val MAX_BYTES = 200
    private val TOKYO = ZoneId.of("Asia/Tokyo")
    private val STAMP = DateTimeFormatter.ofPattern("yyyyMMdd_HHmmss_", Locale.ROOT)
    private val FORBIDDEN = "/\\:*?\"<>|".map { it.code }.toSet()
    private val EXTENSION = Regex("""\.(?=[0-9]*[A-Za-z])[0-9A-Za-z]{1,5}$""")

    /** 확장자와 그 형식. 같은 형식의 첫 확장자를 이름에 붙인다. */
    private val TYPES = listOf(
        "jpg" to "image/jpeg", "jpeg" to "image/jpeg", "png" to "image/png", "webp" to "image/webp", "heic" to "image/heic", "heif" to "image/heif",
        "avif" to "image/avif", "mp4" to "video/mp4", "mov" to "video/quicktime", "webm" to "video/webm",
    )

    /**
     * 여행의 폴더. 자동 올리기는 `Pictures/Journey/`의 하위 폴더를 건너뛰므로 반드시 하위 폴더에 저장한다.
     * 제목이 비었거나 쓸 수 없는 글자뿐이면 [fallback]을 쓴다.
     */
    fun folder(trip: String?, fallback: String): String =
        "$ROOT${cut(clean(trip.orEmpty()), MAX_BYTES).trim(' ', '.').ifEmpty { fallback }}/"

    /**
     * 사진 번호마다 이름을 정한다. 같은 초에 찍은 같은 이름에는 `_2`부터 번호를 붙인다.
     * 한 장만 받을 때도 전체를 받을 때와 이름이 같아야 이미 받은 파일을 알아볼 수 있으므로, 여행의 사진 전체를 넘긴다.
     */
    fun assign(items: List<MediaItem>): Map<String, String> {
        val used = mutableSetOf<String>()
        // 나중에 올린 사진이 앞 사진의 번호를 바꾸지 않도록 올린 순서로 정한다.
        return items.sortedWith(compareBy<MediaItem> { instant(it.createdAt) }.thenBy { it.id }).associate { item ->
            val name = of(item)
            val extension = EXTENSION.find(name)?.value.orEmpty()
            var unique = name
            var number = 2
            while (!used.add(unique.lowercase(Locale.ROOT))) unique = "${name.removeSuffix(extension)}_${number++}$extension"
            item.id to unique
        }
    }

    fun of(item: MediaItem): String {
        val name = clean(item.originalName.orEmpty())
        val proper = TYPES.find { it.second == item.mimeType }?.first?.let { ".$it" }.orEmpty()
        val found = EXTENSION.find(name)?.value.orEmpty()
        // 형식과 다른 확장자는 이름의 일부로 둔다. 갤러리가 저장할 때 알맞은 확장자를 덧붙여 이름이 달라지는 것을 막는다.
        val matches = proper.isEmpty() || TYPES.any { ".${it.first}" == found.lowercase(Locale.ROOT) && it.second == item.mimeType }
        val extension = if (matches) found else proper
        val stem = (if (matches) name.removeSuffix(found) else name).ifEmpty { if (item.isVideo) "video" else "photo" }
        val stamp = STAMP.format((instant(item.takenAt) ?: instant(item.createdAt) ?: Instant.EPOCH).atZone(zone(item.takenTz)))
        return stamp + cut(stem, MAX_BYTES - stamp.length - extension.length) + extension
    }

    /** `Asia/Tokyo` 같은 지역 이름이고, 4단계까지 올린 사진은 `+09:00`이다. */
    private fun zone(name: String?) = name?.let { runCatching { ZoneId.of(it) }.getOrNull() } ?: TOKYO

    private fun instant(iso: String?) = iso?.let { runCatching { OffsetDateTime.parse(it).toInstant() }.getOrNull() }

    /** 경로 구분자, 윈도우에서 쓸 수 없는 글자, 제어 문자, 글자 방향을 바꾸는 문자를 없앤다. */
    private fun clean(name: String): String = buildString {
        name.codePoints().forEach { code ->
            val dropped = code in FORBIDDEN || code == 0xFFFD ||
                Character.getType(code).toByte() in setOf(Character.CONTROL, Character.FORMAT, Character.SURROGATE)
            if (!dropped) appendCodePoint(code)
        }
    }.trim(' ', '.')

    private fun cut(text: String, limit: Int): String {
        var size = 0
        var end = 0
        while (end < text.length) {
            val code = text.codePointAt(end)
            size += when {
                code < 0x80 -> 1
                code < 0x800 -> 2
                code < 0x10000 -> 3
                else -> 4
            }
            if (size > limit) break
            end += Character.charCount(code)
        }
        return text.substring(0, end)
    }
}
