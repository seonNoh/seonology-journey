package com.seonology.journey.core.media.auto

import android.content.ContentProvider
import android.content.ContentUris
import android.content.ContentValues
import android.database.Cursor
import android.database.sqlite.SQLiteDatabase
import android.net.Uri
import android.os.Bundle
import android.os.ParcelFileDescriptor
import androidx.core.net.toUri
import org.robolectric.Robolectric
import java.io.File
import java.io.FileNotFoundException
import java.time.Instant

/** 조회 조건을 실제 SQLite로 실행하는 가짜 갤러리. 저장 중인 파일은 실제처럼 목록에 나오지 않는다. */
class FakeMediaStore : ContentProvider() {
    private val db = SQLiteDatabase.create(null).apply {
        execSQL(
            "CREATE TABLE files (_id INTEGER PRIMARY KEY, kind TEXT, relative_path TEXT, datetaken INTEGER, date_added INTEGER, mime_type TEXT, _size INTEGER, " +
                "_display_name TEXT, owner_package_name TEXT, generation_added INTEGER, generation_modified INTEGER, is_pending INTEGER DEFAULT 0)",
        )
    }
    var version = "v1"
    var generation = 100L
    var failInserts = false

    override fun onCreate() = true

    private fun kind(uri: Uri) = if ("video" in uri.pathSegments) "video" else "images"
    private fun file(id: Long) = File(context!!.cacheDir, "gallery-$id")

    fun add(
        name: String, takenAt: Instant?, path: String = "DCIM/Camera/", mime: String = "image/jpeg", owner: String = "camera", pending: Boolean = false,
    ): Uri {
        val kind = if (mime.startsWith("video/")) "video" else "images"
        generation++
        val values = ContentValues().apply {
            put("kind", kind)
            put("relative_path", path)
            put("datetaken", takenAt?.toEpochMilli())
            put("date_added", takenAt?.epochSecond ?: 0)
            put("mime_type", mime)
            put("_size", name.length)
            put("_display_name", name)
            put("owner_package_name", owner)
            put("generation_added", generation)
            put("generation_modified", generation)
            put("is_pending", if (pending) 1 else 0)
        }
        val id = db.insertOrThrow("files", null, values)
        file(id).writeText(name)
        return ContentUris.withAppendedId("content://media/external_primary/$kind/media".toUri(), id)
    }

    fun publish(uri: Uri) {
        generation++
        db.execSQL("UPDATE files SET is_pending = 0, generation_modified = $generation WHERE _id = ${ContentUris.parseId(uri)}")
    }

    fun remove(uri: Uri) {
        file(ContentUris.parseId(uri)).delete()
    }

    fun rows(): List<Map<String, String?>> = db.rawQuery("SELECT * FROM files", null).use { row ->
        buildList { while (row.moveToNext()) add(row.columnNames.associateWith { row.getString(row.getColumnIndexOrThrow(it)) }) }
    }

    override fun call(method: String, arg: String?, extras: Bundle?): Bundle = when (method) {
        "get_version" -> Bundle().apply { putString(Intent.VERSION, version) }
        "get_generation" -> Bundle().apply { putLong(Intent.GENERATION, generation) }
        else -> error(method)
    }

    private object Intent {
        const val VERSION = "android.intent.extra.TEXT"
        const val GENERATION = "android.intent.extra.INDEX"
    }

    override fun query(uri: Uri, projection: Array<String>?, selection: String?, args: Array<String>?, order: String?): Cursor =
        db.query("files", projection, "kind = '${kind(uri)}' AND is_pending = 0" + (selection?.let { " AND ($it)" } ?: ""), args, null, null, order)

    override fun insert(uri: Uri, values: ContentValues?): Uri? {
        if (failInserts) return null
        generation++
        val id = db.insertOrThrow(
            "files", null,
            ContentValues(values).apply {
                put("kind", kind(uri))
                put("owner_package_name", context!!.packageName)
                put("generation_added", generation)
                put("generation_modified", generation)
            },
        )
        return ContentUris.withAppendedId(uri, id)
    }

    override fun update(uri: Uri, values: ContentValues?, selection: String?, args: Array<String>?): Int {
        generation++
        return db.update("files", ContentValues(values).apply { put("generation_modified", generation) }, "_id = ${ContentUris.parseId(uri)}", null)
    }

    override fun delete(uri: Uri, selection: String?, args: Array<String>?) = db.delete("files", "_id = ${ContentUris.parseId(uri)}", null)
    override fun getType(uri: Uri): String? = null

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        val file = file(ContentUris.parseId(uri))
        if (mode == "r" && !file.exists()) throw FileNotFoundException(uri.toString())
        return ParcelFileDescriptor.open(file, ParcelFileDescriptor.parseMode(mode))
    }

    companion object {
        fun install(): FakeMediaStore = Robolectric.setupContentProvider(FakeMediaStore::class.java, "media")
    }
}
