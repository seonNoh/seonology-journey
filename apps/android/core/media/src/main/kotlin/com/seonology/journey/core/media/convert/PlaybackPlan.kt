package com.seonology.journey.core.media.convert

import android.content.Context
import android.media.MediaExtractor
import android.media.MediaFormat
import android.net.Uri
import java.io.FileNotFoundException
import java.io.IOException

/** 재생본을 만드는 방법을 고르는 데 필요한 동영상의 정보. [width]와 [height]는 회전을 적용한 크기이다. */
data class VideoTraits(
    val mimeType: String,
    val hdr: Boolean,
    val width: Int,
    val height: Int,
    /** 초당 비트 수. 알 수 없으면 null이다. */
    val bitrate: Long?,
    val hasAudio: Boolean = true,
) {
    val shortSide: Int get() = minOf(width, height)
}

sealed interface PlaybackPlan {
    /** 다시 인코딩하지 않고 위치만 뺀 파일로 옮겨 담는다. */
    data object Transmux : PlaybackPlan

    /** H.264, SDR, AAC로 다시 인코딩한다. */
    data class Transcode(val shortSide: Int) : PlaybackPlan

    companion object {
        const val MAX_SHORT_SIDE = 1_080
        const val MAX_BITRATE = 10_000_000L

        /** 비트레이트나 크기를 모르면 재생할 수 있다고 확인하지 못한 것이므로 다시 인코딩한다. */
        fun of(video: VideoTraits): PlaybackPlan {
            val playable = video.mimeType == MediaFormat.MIMETYPE_VIDEO_AVC && !video.hdr && video.shortSide in 1..MAX_SHORT_SIDE &&
                video.bitrate != null && video.bitrate <= MAX_BITRATE
            return if (playable) Transmux else Transcode(if (video.shortSide > 0) minOf(video.shortSide, MAX_SHORT_SIDE) else MAX_SHORT_SIDE)
        }
    }
}

/** 파일에서 [VideoTraits]를 읽는다. */
internal object VideoProbe {
    /** 영상이 없거나 읽을 수 없으면 [IOException]을 던진다. */
    fun read(context: Context, uri: Uri): VideoTraits {
        val bytes = context.contentResolver.openAssetFileDescriptor(uri, "r")?.use { it.length } ?: throw FileNotFoundException("원본을 열 수 없음")
        val extractor = MediaExtractor()
        try {
            extractor.setDataSource(context, uri, null)
            val tracks = (0 until extractor.trackCount).map(extractor::getTrackFormat)
            val video = tracks.firstOrNull { it.mime().startsWith("video/") } ?: throw IOException("영상이 없음")
            return traits(video, hasAudio = tracks.any { it.mime().startsWith("audio/") }, bytes)
        } finally {
            extractor.release()
        }
    }

    fun traits(video: MediaFormat, hasAudio: Boolean, bytes: Long): VideoTraits {
        val transfer = video.int(MediaFormat.KEY_COLOR_TRANSFER)
        val turned = (video.int(MediaFormat.KEY_ROTATION) ?: 0) % 180 != 0
        val width = video.int(MediaFormat.KEY_WIDTH) ?: 0
        val height = video.int(MediaFormat.KEY_HEIGHT) ?: 0
        val micros = if (video.containsKey(MediaFormat.KEY_DURATION)) video.getLong(MediaFormat.KEY_DURATION) else 0
        // 비트레이트를 적지 않는 카메라가 많다. 그때는 파일의 크기를 길이로 나눈다.
        val bitrate = video.int(MediaFormat.KEY_BIT_RATE)?.toLong()?.takeIf { it > 0 }
            ?: if (micros > 0 && bytes > 0) (bytes * 8.0 * 1_000_000 / micros).toLong() else null
        return VideoTraits(
            mimeType = video.mime(), hdr = transfer == MediaFormat.COLOR_TRANSFER_ST2084 || transfer == MediaFormat.COLOR_TRANSFER_HLG,
            width = if (turned) height else width, height = if (turned) width else height, bitrate = bitrate, hasAudio = hasAudio,
        )
    }

    private fun MediaFormat.mime() = getString(MediaFormat.KEY_MIME).orEmpty()
    private fun MediaFormat.int(key: String): Int? = if (containsKey(key)) getInteger(key) else null
}
