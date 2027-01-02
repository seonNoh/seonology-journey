package com.seonology.journey.core.media

import android.content.Context
import android.database.DatabaseErrorHandler
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteException
import android.util.Log
import androidx.core.content.edit
import androidx.core.net.toUri
import androidx.work.WorkManager
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.io.File
import java.io.IOException
import javax.inject.Inject

/** 옮긴 사진의 수와, 파일이 없어 옮기지 못한 수. [theme]은 1.15.1에서 고른 화면 모드이다. */
data class LegacyResult(val moved: Int, val missing: Int, val theme: String?)

/**
 * 1.15.1의 `journey.db`에서 아직 올리지 못한 사진을 새 대기열로 옮긴다.
 *
 * 앱을 시작할 때마다 업로드를 시작하기 전에 부른다. `journey.db`를 마지막에 지우므로 중간에 앱이 꺼져도 다음에 이어서 처리하고,
 * 이미 옮긴 파일은 건너뛴다. 옛 DB를 읽지 못하면 아무것도 지우지 않는다.
 */
class LegacyUploadMigrator @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val transactor: Transactor,
    private val dao: UploadDao,
    private val settings: UploadSettings,
) {
    private val files = UploadFiles(context)

    private data class OldUpload(
        val id: String, val tripId: String, val file: File, val mimeType: String, val sha256: String?, val state: String, val createdAt: Long,
    )

    /** 옮길 자료가 없거나 옛 DB를 읽지 못했으면 null이다. */
    suspend fun migrate(): LegacyResult? = withContext(Dispatchers.IO) {
        val old = context.getDatabasePath(OLD_DB)
        if (!old.exists()) return@withContext null
        try {
            move(old)
        } catch (e: SQLiteException) {
            Log.w("LegacyUploadMigrator", "옛 대기열을 읽지 못함", e)
            null
        } catch (e: IOException) {
            Log.w("LegacyUploadMigrator", "옛 대기열을 옮기지 못함", e)
            null
        }
    }

    private suspend fun move(old: File): LegacyResult {
        cancelLegacyWork(context)
        val rows = read(old)
        val (unsent, sent) = rows.partition { it.state == "queued" || it.state == "failed" }
        val (present, missing) = unsent.partition { it.file.isFile && it.file.length() > 0 }
        // 옛 ID는 UUIDv4라서 서버가 Idempotency-Key로 받지 않는다. 항목마다 새 ID를 붙인다.
        val items = present.map { row ->
            uploadItem(row.tripId, row.file, row.mimeType, row.sha256 ?: sha256Hex(row.file), row.createdAt, settings.state.value)
        }
        var moved = 0
        transactor.run {
            val known = dao.observeActive().first().map(UploadItem::uri).toSet()
            val fresh = items.filter { it.uri !in known }
            fresh.forEach { dao.save(it) }
            moved = fresh.size
        }

        // 여기부터는 새 대기열에 저장된 뒤이다.
        val kept = present.map { it.file.canonicalPath }.toSet()
        sent.filter { it.file.canonicalPath !in kept }.forEach { files.discard(it.file.toUri()) }
        rows.forEach { files.poster(it.id).delete() }
        File(context.filesDir, "maps").deleteRecursively()
        context.deleteDatabase(OLD_DB) // -wal, -shm, -journal도 함께 지운다
        return LegacyResult(moved, missing.size, LegacyTheme.saved(context))
    }

    /** 복사하지 않고 SQLite로 열어, `journey.db-wal`에만 있는 행까지 읽는다. */
    private fun read(file: File): List<OldUpload> {
        // 기본 처리기는 손상된 DB 파일을 지운다.
        val keepFile = DatabaseErrorHandler { Log.w("LegacyUploadMigrator", "옛 DB가 손상됨") }
        return SQLiteDatabase.openDatabase(file.path, null, SQLiteDatabase.OPEN_READONLY, keepFile).use { db ->
            db.rawQuery("SELECT id, tripId, localPath, mimeType, sha256, state, createdAt FROM upload_queue ORDER BY createdAt, id", null).use { row ->
                buildList {
                    while (row.moveToNext()) {
                        add(
                            OldUpload(
                                id = row.getString(0), tripId = row.getString(1), file = File(row.getString(2)), mimeType = row.getString(3),
                                sha256 = row.getString(4), state = row.getString(5), createdAt = row.getLong(6),
                            ),
                        )
                    }
                }
            }
        }
    }

    companion object {
        private const val OLD_DB = "journey.db"

        /** Worker 클래스가 없어진 1.15.1의 예약 작업을 취소한다. */
        fun cancelLegacyWork(context: Context) {
            listOf("journey-upload", "journey-departure").forEach { WorkManager.getInstance(context).cancelUniqueWork(it) }
        }
    }
}

/** 1.15.1이 휴대폰에만 저장하던 화면 모드를 사용자 설정으로 옮긴다. */
class LegacyTheme @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val settings: UserSettingsDao,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
) {
    /** 서버의 설정을 처음 받을 때까지 기다렸다가 한 번만 저장한다. 앱 전체의 코루틴에서 부른다. */
    suspend fun moveToSettings() {
        if (saved(context) == null) return
        val row = settings.observe().filterNotNull().first()
        // 기다리는 동안 새 앱에서 화면 모드를 골랐으면 그 값을 남긴다.
        val theme = saved(context) ?: return
        if (row.theme != theme) {
            engine.save(Edits.updateSettings(row.id, buildJsonObject { put("theme", theme) }))
            trigger.request()
        }
        prefs(context).edit { putBoolean(MOVED, true) }
    }

    companion object {
        private const val MOVED = "theme_moved"

        private fun prefs(context: Context) = context.getSharedPreferences("journey_ui", Context.MODE_PRIVATE)

        /** 아직 옮기지 않은 값. `system`, `light`, `dark` 가운데 하나이며, 고른 적이 없거나 이미 옮겼으면 null이다. */
        fun saved(context: Context): String? {
            val prefs = prefs(context)
            if (prefs.getBoolean(MOVED, false)) return null
            return prefs.getString("theme_mode", null)?.lowercase()?.takeIf { it in setOf("system", "light", "dark") }
        }
    }
}
