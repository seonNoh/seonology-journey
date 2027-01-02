package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.effect.Presentation
import androidx.media3.transformer.Composition
import androidx.media3.transformer.DefaultEncoderFactory
import androidx.media3.transformer.EditedMediaItem
import androidx.media3.transformer.EditedMediaItemSequence
import androidx.media3.transformer.Effects
import androidx.media3.transformer.ExportException
import androidx.media3.transformer.ExportResult
import androidx.media3.transformer.InAppMp4Muxer
import androidx.media3.transformer.Transformer
import androidx.media3.transformer.VideoEncoderSettings
import com.seonology.journey.core.media.convert.LocationFilter
import com.seonology.journey.core.media.convert.PlaybackPlan
import com.seonology.journey.core.media.convert.VideoProbe
import com.seonology.journey.core.media.convert.VideoTraits
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import java.io.File
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 원본 동영상으로 재생본과 짧은 미리보기를 만든다. HDR은 SDR로 바꾸고, 촬영 위치는 쓰지 않는다. 원본은 읽기만 한다. */
@OptIn(UnstableApi::class)
class VideoConverter @Inject constructor(@param:ApplicationContext private val context: Context) {
    /** 이 시간 동안 쓴 내용이 없으면 멈춘 것으로 보고 그만둔다. null이면 Media3의 기본값이며, 느린 컴퓨터의 시험에서만 늘린다. */
    internal var stallMillis: Long? = null

    /** 이미 재생하기 좋은 파일이면 다시 인코딩하지 않고 옮겨 담는다. */
    suspend fun playback(uri: Uri, output: File): ExportResult = playback(uri, probe(uri), output)

    internal suspend fun playback(uri: Uri, video: VideoTraits, output: File): ExportResult {
        val encoding = when (val plan = PlaybackPlan.of(video)) {
            PlaybackPlan.Transmux -> null
            is PlaybackPlan.Transcode -> Encoding(plan.shortSide, PLAYBACK_BITRATE)
        }
        return export(MediaItem.fromUri(uri), encoding, sound = video.hasAudio, output)
    }

    /** 앞에서 3초, 소리 없음 */
    suspend fun preview(uri: Uri, output: File): ExportResult {
        val clip = MediaItem.ClippingConfiguration.Builder().setEndPositionMs(PREVIEW_MILLIS).build()
        val shortSide = probe(uri).shortSide.takeIf { it > 0 } ?: PREVIEW_SHORT_SIDE
        val encoding = Encoding(minOf(shortSide, PREVIEW_SHORT_SIDE), PREVIEW_BITRATE)
        return export(MediaItem.Builder().setUri(uri).setClippingConfiguration(clip).build(), encoding, sound = false, output)
    }

    private suspend fun probe(uri: Uri) = withContext(Dispatchers.IO) { VideoProbe.read(context, uri) }

    private class Encoding(val shortSide: Int, val bitrate: Int)

    /** [encoding]이 null이면 영상을 그대로 옮긴다. AAC가 아닌 소리는 그때도 AAC로 바꾼다. */
    private suspend fun export(source: MediaItem, encoding: Encoding?, sound: Boolean, output: File): ExportResult =
        withContext(Dispatchers.Main) {
            suspendCancellableCoroutine { continuation ->
                val item = EditedMediaItem.Builder(source).setRemoveAudio(!sound).apply {
                    if (encoding != null) {
                        setFrameRate(MAX_FPS) // 동영상에서는 최대 프레임 수이다
                        setEffects(Effects(emptyList(), listOf(Presentation.createForShortSide(encoding.shortSide))))
                    }
                }.build()
                val sequence = if (sound) EditedMediaItemSequence.withAudioAndVideoFrom(listOf(item)) else EditedMediaItemSequence.withVideoFrom(listOf(item))
                // HDR 처리를 지정하면 SDR도 항상 다시 인코딩한다.
                val hdr = if (encoding == null) Composition.HDR_MODE_KEEP_HDR else Composition.HDR_MODE_TONE_MAP_HDR_TO_SDR_USING_OPEN_GL
                val composition = Composition.Builder(sequence).setHdrMode(hdr).build()
                // 비트레이트를 지정한 인코더를 넣어도 항상 다시 인코딩한다. 옮겨 담을 때는 지정하지 않는다.
                val encoder = DefaultEncoderFactory.Builder(context).setEnableFallback(true).apply {
                    if (encoding != null) {
                        setRequestedVideoEncoderSettings(
                            VideoEncoderSettings.Builder().setBitrate(encoding.bitrate).setiFrameIntervalSeconds(KEY_FRAME_SECONDS).build(),
                        )
                    }
                }.build()
                val transformer = Transformer.Builder(context).setLooper(Looper.getMainLooper())
                    .setVideoMimeType(MimeTypes.VIDEO_H264).setAudioMimeType(MimeTypes.AUDIO_AAC).setEncoderFactory(encoder)
                    .setMuxerFactory(InAppMp4Muxer.Factory(LocationFilter))
                    .apply { stallMillis?.let(::setMaxDelayBetweenMuxerSamplesMs) }
                    .addListener(object : Transformer.Listener {
                        override fun onCompleted(composition: Composition, exportResult: ExportResult) = continuation.resume(exportResult)
                        override fun onError(composition: Composition, exportResult: ExportResult, exportException: ExportException) {
                            output.delete()
                            continuation.resumeWithException(exportException)
                        }
                    }).build()
                transformer.start(composition, output.absolutePath)
                continuation.invokeOnCancellation {
                    // Transformer는 만든 스레드에서만 부를 수 있다.
                    Handler(Looper.getMainLooper()).post { transformer.cancel(); output.delete() }
                }
            }
        }

    private companion object {
        const val PLAYBACK_BITRATE = 8_000_000
        const val PREVIEW_BITRATE = 600_000
        const val PREVIEW_SHORT_SIDE = 360
        const val PREVIEW_MILLIS = 3_000L
        const val MAX_FPS = 30
        const val KEY_FRAME_SECONDS = 2f
    }
}
