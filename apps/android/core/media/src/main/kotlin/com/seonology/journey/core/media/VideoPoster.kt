package com.seonology.journey.core.media

import android.content.Context
import android.graphics.Bitmap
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

/** 긴 변을 1600px 이하로 줄이고, 2MiB를 넘으면 품질을 낮춰 다시 압축한다. */
class VideoPoster @Inject constructor(@param:ApplicationContext private val context: Context) : PosterMaker {
    override fun make(video: Uri, target: File): Boolean {
        val frame = firstFrame(video) ?: return false
        val scaled = scaleDown(frame)
        if (scaled !== frame) frame.recycle()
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

    private fun firstFrame(video: Uri): Bitmap? {
        val retriever = MediaMetadataRetriever()
        return try {
            retriever.setDataSource(context, video)
            retriever.getFrameAtTime(0, MediaMetadataRetriever.OPTION_CLOSEST_SYNC) ?: retriever.frameAtTime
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

    private fun scaleDown(source: Bitmap): Bitmap {
        val longSide = max(source.width, source.height)
        if (longSide <= MAX_SIDE) return source
        val ratio = MAX_SIDE.toDouble() / longSide
        return source.scale((source.width * ratio).roundToInt().coerceAtLeast(1), (source.height * ratio).roundToInt().coerceAtLeast(1))
    }

    private companion object {
        const val MAX_SIDE = 1600
        val QUALITIES = intArrayOf(85, 75, 65, 50, 35)
    }
}
