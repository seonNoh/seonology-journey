package com.seonology.journey.core.media.convert

import android.content.Context
import android.net.Uri
import android.util.Log
import androidx.core.net.toUri
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.media.auto.PhotoTraits
import com.seonology.journey.core.media.body
import com.seonology.journey.core.media.face.FaceScorer
import com.seonology.journey.core.media.motion.MotionPhotos
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import javax.inject.Inject

/** 원본을 등록할 때 사진의 값을 계산하고 변환을 예약한다. 변환은 [ConvertRunner]가 한다. */
class ConvertPreparer @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val store: ConvertStore,
    private val files: ConvertFiles,
    private val motions: MotionPhotos,
    private val faces: FaceScorer,
) : MediaPreparer {
    override suspend fun traits(uri: Uri, mimeType: String) =
        if (mimeType.startsWith("image/")) PhotoTraits(faces.score(uri), isMotionPhoto = motions.find(uri) != null) else PhotoTraits()

    override suspend fun registered(original: UploadItem) {
        val request = original.body()
        if (!request.mimeType.startsWith("video/") && request.isMotionPhoto != true) return
        if (store.find(ConvertKind.LOCAL, original.id) == null) {
            if (request.isMotionPhoto == true && original.uri.startsWith("file:")) keepMotion(original)
            store.save(ConvertJob(ConvertKind.LOCAL, original.id))
        }
        ConvertWorker.local(context)
    }

    /** 공유받은 사진의 사본은 올리는 즉시 지워진다. 전송을 시작하기 전에 동영상만 먼저 꺼내 둔다. */
    private suspend fun keepMotion(original: UploadItem) = try {
        val uri = original.uri.toUri()
        motions.find(uri)?.let { motions.copy(uri, it, files.cut(original.id)) }
    } catch (e: IOException) {
        files.cut(original.id).delete()
        Log.w("ConvertPreparer", "모션 포토의 동영상을 꺼내지 못함: ${e.javaClass.simpleName}")
    }
}
