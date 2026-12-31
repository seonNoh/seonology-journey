package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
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
import androidx.media3.transformer.Transformer
import androidx.media3.transformer.VideoEncoderSettings
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import java.io.File
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 원본 동영상으로 재생본과 짧은 미리보기를 만든다. HDR은 SDR로 바꾼다. */
@OptIn(UnstableApi::class)
class VideoConverter(private val context: Context) {
    /** [shortSide]는 원본의 짧은 변. 원본보다 크게 만들지 않는다. */
    suspend fun playback(uri: Uri, shortSide: Int, output: File) =
        export(MediaItem.fromUri(uri), minOf(shortSide, 1_080), 8_000_000, sound = true, output)

    /** 앞에서 3초, 소리 없음 */
    suspend fun preview(uri: Uri, shortSide: Int, output: File) {
        val clip = MediaItem.ClippingConfiguration.Builder().setEndPositionMs(3_000).build()
        export(MediaItem.Builder().setUri(uri).setClippingConfiguration(clip).build(), minOf(shortSide, 360), 600_000, sound = false, output)
    }

    private suspend fun export(source: MediaItem, shortSide: Int, bitrate: Int, sound: Boolean, output: File): ExportResult =
        withContext(Dispatchers.Main) {
            suspendCancellableCoroutine { continuation ->
                val encoder = DefaultEncoderFactory.Builder(context)
                    .setRequestedVideoEncoderSettings(VideoEncoderSettings.Builder().setBitrate(bitrate).setiFrameIntervalSeconds(2f).build())
                    .setEnableFallback(true).build()
                val item = EditedMediaItem.Builder(source).setRemoveAudio(!sound).setFrameRate(30)
                    .setEffects(Effects(emptyList(), listOf(Presentation.createForShortSide(shortSide)))).build()
                val sequence = if (sound) EditedMediaItemSequence.withAudioAndVideoFrom(listOf(item)) else EditedMediaItemSequence.withVideoFrom(listOf(item))
                val composition = Composition.Builder(sequence).setHdrMode(Composition.HDR_MODE_TONE_MAP_HDR_TO_SDR_USING_OPEN_GL).build()
                val transformer = Transformer.Builder(context).setLooper(Looper.getMainLooper())
                    .setVideoMimeType(MimeTypes.VIDEO_H264).setAudioMimeType(MimeTypes.AUDIO_AAC).setEncoderFactory(encoder)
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
                    android.os.Handler(Looper.getMainLooper()).post { transformer.cancel(); output.delete() }
                }
            }
        }
}
