package com.seonology.journey.feature.media.download

import android.annotation.SuppressLint
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import java.io.OutputStream
import javax.inject.Inject

/** 갤러리에 원본을 저장한다. */
internal interface OriginalStore {
    /** 같은 폴더에 같은 이름의 파일이 있다. */
    fun exists(file: DownloadFile): Boolean

    fun hasRoomFor(bytes: Long): Boolean

    /** [write]가 끝까지 쓴 파일만 남긴다. 같은 이름의 파일이 이미 있으면 저장하지 않고 false를 돌려준다. */
    suspend fun save(file: DownloadFile, write: suspend (OutputStream) -> Unit): Boolean
}

/** 쓰는 동안은 `IS_PENDING`으로 숨겨, 받다가 만 파일이 갤러리에 나오거나 자동 올리기의 대상이 되지 않게 한다. */
internal class MediaStoreOriginals @Inject constructor(@param:ApplicationContext private val context: Context) : OriginalStore {
    private val resolver get() = context.contentResolver

    override fun exists(file: DownloadFile): Boolean {
        val where = "${MediaStore.MediaColumns.RELATIVE_PATH} = ? AND ${MediaStore.MediaColumns.DISPLAY_NAME} = ? AND ${MediaStore.MediaColumns.IS_PENDING} = 0"
        return resolver.query(collection(file), arrayOf(MediaStore.MediaColumns._ID), where, arrayOf(file.folder, file.name), null)
            ?.use { it.count > 0 } == true
    }

    @SuppressLint("UsableSpace") // 다른 앱의 캐시를 지워야 생기는 공간은 세지 않는다
    override fun hasRoomFor(bytes: Long): Boolean = Environment.getExternalStorageDirectory().usableSpace > bytes + SPARE_BYTES

    override suspend fun save(file: DownloadFile, write: suspend (OutputStream) -> Unit): Boolean {
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, file.name)
            put(MediaStore.MediaColumns.RELATIVE_PATH, file.folder)
            put(MediaStore.MediaColumns.MIME_TYPE, file.mimeType)
            put(MediaStore.MediaColumns.IS_PENDING, 1)
        }
        val uri = resolver.insert(collection(file), values) ?: throw IOException("갤러리에 파일을 만들지 못함")
        var kept = false
        try {
            if (renamed(uri, file)) return false
            (resolver.openOutputStream(uri, "w") ?: throw IOException("갤러리의 파일을 열지 못함")).use { write(it) }
            resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
            kept = true
            return true
        } finally {
            if (!kept) resolver.delete(uri, null, null) // 취소해도 반쯤 받은 파일을 남기지 않는다
        }
    }

    /** 앱을 다시 설치하기 전에 받은 파일은 권한이 없으면 [exists]로 찾을 수 없다. 그때는 시스템이 이름에 번호를 붙인다. */
    private fun renamed(uri: Uri, file: DownloadFile): Boolean {
        val name = resolver.query(uri, arrayOf(MediaStore.MediaColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
        return name != null && name != file.name
    }

    private fun collection(file: DownloadFile): Uri =
        if (file.isVideo) MediaStore.Video.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
        else MediaStore.Images.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)

    private companion object {
        /** 저장 공간을 끝까지 채우지 않는다. */
        const val SPARE_BYTES = 100L * 1024 * 1024
    }
}
