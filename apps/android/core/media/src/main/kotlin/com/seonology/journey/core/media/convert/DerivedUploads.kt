package com.seonology.journey.core.media.convert

import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.DerivedFile
import com.seonology.journey.core.media.UploadQueue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException
import javax.inject.Inject

/** 만든 동영상에 촬영 위치가 남아 있다. 이 파일은 올리지 않는다. */
class LocationRemainsException : Exception("촬영 위치가 남아 있음")

/** 만든 파일을 전송 대기열에 넣는다. 동영상은 위치가 없을 때만 넣는다. 대기열에 넣는 다른 길은 두지 않는다. */
class DerivedUploads @Inject constructor(private val dao: UploadDao, private val queue: UploadQueue, private val location: LocationCheck) {
    suspend fun has(mediaId: String, role: UploadRole): Boolean = dao.ofMedia(mediaId).any { it.role == role.value }

    /** 이 휴대폰의 [original]로 만든 파일. 그사이 사람이 취소했으면 [made]를 지우고 false를 돌려준다. */
    suspend fun add(original: UploadItem, role: UploadRole, made: File, size: ClipSize?): Boolean =
        queue.addDerived(original, listOf(take(role, made, size)))

    /** 서버에 있는 동영상의 포스터와 재생본 */
    suspend fun add(mediaId: String, tripId: String?, role: UploadRole, made: File, size: ClipSize?) =
        queue.addDerived(mediaId, tripId, listOf(take(role, made, size)))

    private suspend fun take(role: UploadRole, made: File, size: ClipSize?): DerivedFile = withContext(Dispatchers.IO) {
        val poster = role == UploadRole.POSTER
        if (!poster && !location.isClean(made)) {
            made.delete()
            throw LocationRemainsException()
        }
        val file = queue.newDerivedFile(if (poster) "jpg" else "mp4")
        if (!made.renameTo(file)) throw IOException("만든 파일을 옮길 수 없음")
        DerivedFile(role, file, if (poster) "image/jpeg" else "video/mp4", size?.width, size?.height)
    }
}
