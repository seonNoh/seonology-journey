package com.seonology.journey.core.media.convert

import android.content.Context
import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import com.seonology.journey.core.media.VideoConverter
import com.seonology.journey.core.media.VideoPoster
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException
import javax.inject.Inject

/** 만든 파일의 화면 크기 */
data class ClipSize(val width: Int, val height: Int)

/** 동영상 하나에서 올릴 파일을 만든다. 시험에서는 휴대폰의 코덱이 없으므로 바꿔 넣는다. */
interface ClipMaker {
    suspend fun playback(source: Uri, target: File): ClipSize?
    suspend fun preview(source: Uri, target: File): ClipSize?

    /** 장면을 읽지 못하면 false이다. */
    suspend fun poster(source: Uri, target: File): Boolean
}

class DeviceClipMaker @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val converter: VideoConverter,
    private val posters: VideoPoster,
) : ClipMaker {
    @OptIn(UnstableApi::class)
    override suspend fun playback(source: Uri, target: File): ClipSize? {
        converter.playback(source, target)
        return size(target)
    }

    @OptIn(UnstableApi::class)
    override suspend fun preview(source: Uri, target: File): ClipSize? {
        converter.preview(source, target)
        return size(target)
    }

    override suspend fun poster(source: Uri, target: File): Boolean = withContext(Dispatchers.IO) { posters.jpeg(source, target) }

    private suspend fun size(file: File): ClipSize? = withContext(Dispatchers.IO) {
        try {
            VideoProbe.read(context, Uri.fromFile(file)).takeIf { it.shortSide > 0 }?.let { ClipSize(it.width, it.height) }
        } catch (_: IOException) {
            null // 크기는 없어도 올릴 수 있다
        }
    }
}
