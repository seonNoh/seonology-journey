package com.seonology.journey.core.media

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Color
import android.media.MediaMetadataRetriever
import android.net.Uri
import androidx.core.graphics.scale
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import javax.inject.Inject
import kotlin.math.max
import kotlin.math.roundToInt

/** 동영상의 첫 장면을 WebP로 [target]에 만든다. 만들었으면 true이다. */
fun interface PosterMaker {
    fun make(video: Uri, target: File): Boolean

    companion object {
        /** 서버가 받는 포스터의 최대 크기 */
        const val MAX_BYTES = 2L * 1024 * 1024
    }
}

/**
 * 동영상의 장면을 그림으로 만든다.
 *
 * [make]는 `media:presign`으로 보낼 때 쓴다. 긴 변을 1600px 이하로 줄이고, 2MiB를 넘으면 품질을 낮춰 다시 압축한다.
 * [jpeg]는 `/uploads`로 보낼 때 쓰며, 서버가 이 그림으로 썸네일을 만든다.
 */
class VideoPoster @Inject constructor(@param:ApplicationContext private val context: Context) : PosterMaker {
    override fun make(video: Uri, target: File): Boolean {
        val frame = firstFrame(video) ?: return false
        val scaled = scaleDown(frame, MAX_SIDE)
        try {
            for (quality in QUALITIES) {
                val out = ByteArrayOutputStream()
                if (!scaled.compress(Bitmap.CompressFormat.WEBP_LOSSY, quality, out)) return false
                if (out.size() in 1..PosterMaker.MAX_BYTES) {
                    target.writeBytes(out.toByteArray())
                    return true
                }
            }
            return false
        } finally {
            scaled.recycle()
        }
    }

    /** 1초 지점의 장면을 긴 변 2048px 이하의 JPEG로 만든다. 어두운 장면이면 뒤의 장면을 쓴다. 장면을 읽지 못하면 false이다. */
    fun jpeg(video: Uri, target: File): Boolean {
        val frame = read(video) { retriever ->
            val duration = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)?.toLongOrNull() ?: 0
            PosterFrames.pick(duration, ::brightness, Bitmap::recycle) { millis ->
                retriever.getFrameAtTime(millis * 1_000, MediaMetadataRetriever.OPTION_CLOSEST)
                    ?: retriever.getFrameAtTime(millis * 1_000, MediaMetadataRetriever.OPTION_CLOSEST_SYNC)
            }
        } ?: return false
        val scaled = scaleDown(frame, JPEG_MAX_SIDE)
        try {
            return target.outputStream().use { scaled.compress(Bitmap.CompressFormat.JPEG, JPEG_QUALITY, it) }
        } finally {
            scaled.recycle()
        }
    }

    private fun firstFrame(video: Uri): Bitmap? =
        read(video) { it.getFrameAtTime(0, MediaMetadataRetriever.OPTION_CLOSEST_SYNC) ?: it.frameAtTime }

    private fun read(video: Uri, frame: (MediaMetadataRetriever) -> Bitmap?): Bitmap? {
        val retriever = MediaMetadataRetriever()
        return try {
            retriever.setDataSource(context, video)
            frame(retriever)
        } catch (_: RuntimeException) {
            null
        } finally {
            try {
                retriever.release()
            } catch (_: IOException) {
                // 이미 읽은 장면은 그대로 쓴다
            }
        }
    }

    /** 줄였으면 [source]는 비운다. */
    private fun scaleDown(source: Bitmap, maxSide: Int): Bitmap {
        val longSide = max(source.width, source.height)
        if (longSide <= maxSide) return source
        val ratio = maxSide.toDouble() / longSide
        return source.scale((source.width * ratio).roundToInt().coerceAtLeast(1), (source.height * ratio).roundToInt().coerceAtLeast(1))
            .also { source.recycle() }
    }

    /** 0(검은색)부터 255까지의 평균 밝기 */
    private fun brightness(frame: Bitmap): Double {
        val small = frame.scale(SAMPLE, SAMPLE)
        val pixels = IntArray(SAMPLE * SAMPLE)
        small.getPixels(pixels, 0, SAMPLE, 0, 0, SAMPLE, SAMPLE)
        if (small !== frame) small.recycle()
        return pixels.map { 0.299 * Color.red(it) + 0.587 * Color.green(it) + 0.114 * Color.blue(it) }.average()
    }

    private companion object {
        const val MAX_SIDE = 1600
        const val JPEG_MAX_SIDE = 2048
        const val JPEG_QUALITY = 90
        const val SAMPLE = 32
        val QUALITIES = intArrayOf(85, 75, 65, 50, 35)
    }
}

/** 포스터로 쓸 장면의 시각을 고른다. */
internal object PosterFrames {
    /** 이보다 어두우면 검은 화면으로 본다. */
    const val DARK = 20.0
    private val CANDIDATES = longArrayOf(1_000, 2_000, 3_000, 5_000, 8_000)

    /** 1초부터 차례로 본다. 1초보다 짧으면 가운데와 처음을 본다. */
    fun times(durationMs: Long): List<Long> =
        CANDIDATES.filter { it < durationMs }.ifEmpty { listOf(durationMs.coerceAtLeast(0) / 2, 0L).distinct() }

    /** 처음으로 어둡지 않은 장면. 모두 어두우면 그중 가장 밝은 장면이다. 쓰지 않는 장면은 [discard]로 넘긴다. */
    fun <T : Any> pick(durationMs: Long, brightness: (T) -> Double, discard: (T) -> Unit = {}, frameAt: (Long) -> T?): T? {
        var best: T? = null
        var light = -1.0
        for (time in times(durationMs)) {
            val frame = frameAt(time) ?: continue
            val value = brightness(frame)
            if (value > light) {
                best?.let(discard)
                best = frame
                light = value
            } else {
                discard(frame)
            }
            if (light >= DARK) break
        }
        return best
    }
}
