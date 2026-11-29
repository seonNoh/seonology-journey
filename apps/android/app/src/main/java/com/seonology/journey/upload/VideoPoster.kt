package com.seonology.journey.upload

import android.graphics.Bitmap
import android.media.MediaMetadataRetriever
import android.os.Build
import java.io.ByteArrayOutputStream
import java.io.File
import kotlin.math.max
import kotlin.math.roundToInt

/**
 * 동영상 첫 프레임을 WebP 포스터로 만든다(서버에 ffmpeg 가 없어 기기가 만든다).
 * 긴 변을 1600px 이하로 줄이고, 2MiB 를 넘으면 품질을 낮춰 다시 압축한다.
 */
object VideoPoster : PosterMaker {
    private const val MAX_SIDE = 1600
    private val QUALITIES = intArrayOf(85, 75, 65, 50, 35)

    override fun make(video: File, target: File): Boolean {
        val frame = firstFrame(video) ?: return false
        val scaled = scaleDown(frame)
        if (scaled !== frame) frame.recycle()
        try {
            for (quality in QUALITIES) {
                val bytes = ByteArrayOutputStream().use { out ->
                    if (!scaled.compress(webpFormat(), quality, out)) return false
                    out.toByteArray()
                }
                if (bytes.isNotEmpty() && bytes.size <= UploadProcessor.MAX_POSTER_BYTES) {
                    target.writeBytes(bytes)
                    return true
                }
            }
            return false
        } finally {
            scaled.recycle()
        }
    }

    private fun firstFrame(video: File): Bitmap? {
        val retriever = MediaMetadataRetriever()
        return try {
            retriever.setDataSource(video.absolutePath)
            retriever.getFrameAtTime(0, MediaMetadataRetriever.OPTION_CLOSEST_SYNC) ?: retriever.frameAtTime
        } catch (_: RuntimeException) {
            null
        } finally {
            runCatching { retriever.release() }
        }
    }

    private fun scaleDown(source: Bitmap): Bitmap {
        val longSide = max(source.width, source.height)
        if (longSide <= MAX_SIDE) return source
        val ratio = MAX_SIDE.toDouble() / longSide
        return Bitmap.createScaledBitmap(
            source,
            (source.width * ratio).roundToInt().coerceAtLeast(1),
            (source.height * ratio).roundToInt().coerceAtLeast(1),
            true,
        )
    }

    @Suppress("DEPRECATION")
    private fun webpFormat(): Bitmap.CompressFormat =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) Bitmap.CompressFormat.WEBP_LOSSY else Bitmap.CompressFormat.WEBP
}
