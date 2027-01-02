package com.seonology.journey.feature.media.download

import android.content.ContentProvider
import android.content.ContentUris
import android.content.ContentValues
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import java.io.File

/**
 * 갤러리를 대신하는 파일 목록. 실제 MediaStore처럼 같은 폴더에 같은 이름의 파일이 있으면 새 이름에 번호를 붙인다.
 * [invisible]에 있는 행은 다시 설치하기 전에 받은 파일처럼 조회되지 않는다.
 */
internal class FakeGallery : ContentProvider() {
    class Row(val id: Long, val values: ContentValues, val file: File) {
        val path: String get() = values.getAsString(MediaStore.MediaColumns.RELATIVE_PATH) + values.getAsString(MediaStore.MediaColumns.DISPLAY_NAME)
        val pending get() = values.getAsInteger(MediaStore.MediaColumns.IS_PENDING) == 1
    }

    val rows = linkedMapOf<Long, Row>()
    val invisible = mutableSetOf<Long>()
    private var next = 1L

    override fun onCreate() = true

    @Synchronized
    override fun insert(uri: Uri, values: ContentValues?): Uri {
        val saved = ContentValues(values)
        val name = saved.getAsString(MediaStore.MediaColumns.DISPLAY_NAME)
        if (rows.values.any { it.path == saved.getAsString(MediaStore.MediaColumns.RELATIVE_PATH) + name }) {
            saved.put(MediaStore.MediaColumns.DISPLAY_NAME, name.replaceBeforeLast('.', name.substringBeforeLast('.') + " (1)"))
        }
        val id = next++
        rows[id] = Row(id, saved, File.createTempFile("gallery", null, context!!.cacheDir))
        return ContentUris.withAppendedId(uri, id)
    }

    @Synchronized
    override fun query(uri: Uri, projection: Array<out String>?, selection: String?, args: Array<out String>?, sort: String?): Cursor {
        val columns = projection!!
        val found = if (selection == null) {
            listOfNotNull(rows[ContentUris.parseId(uri)])
        } else {
            rows.values.filter { it.id !in invisible && !it.pending && it.path == args!![0] + args[1] }
        }
        return MatrixCursor(columns).apply {
            found.forEach { row -> addRow(columns.map { if (it == MediaStore.MediaColumns._ID) row.id else row.values.getAsString(it) }) }
        }
    }

    @Synchronized
    override fun update(uri: Uri, values: ContentValues?, selection: String?, args: Array<out String>?): Int {
        rows.getValue(ContentUris.parseId(uri)).values.putAll(values)
        return 1
    }

    @Synchronized
    override fun delete(uri: Uri, selection: String?, args: Array<out String>?): Int = if (rows.remove(ContentUris.parseId(uri))?.file?.delete() == true) 1 else 0

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor =
        ParcelFileDescriptor.open(rows.getValue(ContentUris.parseId(uri)).file, ParcelFileDescriptor.parseMode(mode))

    override fun getType(uri: Uri): String? = null
}
