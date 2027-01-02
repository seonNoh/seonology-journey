package com.seonology.journey.core.media

import android.content.ContentUris
import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import android.util.Log
import androidx.core.content.edit
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.seonology.journey.core.media.auto.AutoUploads
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import java.time.Duration
import java.time.Instant
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

/** 사진이 추가됐을 때와 하루 한 번 실행하며, 자동 올리기가 켜져 있으면 끝날 때 다음 감시를 다시 등록한다. */
@HiltWorker
class MediaScanWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val auto: AutoUploads,
    private val settings: UploadSettings,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        try {
            auto.scan()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // 세대 번호를 저장하지 않았으므로 다시 실행하면 같은 사진을 찾는다.
            Log.w("MediaScanWorker", "새 사진을 등록하지 못함: ${e.javaClass.simpleName}")
            if (settings.state.value.auto) scan(applicationContext, RETRY_MINUTES)
        }
        // 감시 작업은 자기 뒤에 이어 붙이고, 나머지는 감시가 없을 때만 등록한다.
        if (settings.state.value.auto) enqueueWatch(applicationContext, if (WATCH in tags) ExistingWorkPolicy.APPEND_OR_REPLACE else ExistingWorkPolicy.KEEP)
        return Result.success()
    }

    companion object {
        private const val WATCH = "media-scan"
        private const val NOW = "media-scan-now"
        private const val DAILY = "media-scan-daily"
        private const val RETRY_MINUTES = 10L

        /** 사진 추가 신호와 하루 한 번의 확인을 등록한다. 이미 등록했으면 그대로 둔다. */
        fun start(context: Context) {
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(
                DAILY, ExistingPeriodicWorkPolicy.KEEP, PeriodicWorkRequestBuilder<MediaScanWorker>(1, TimeUnit.DAYS).setConstraints(battery).build(),
            )
            enqueueWatch(context, ExistingWorkPolicy.KEEP)
        }

        /** 지금 한 번 찾는다. 처음 켰을 때와 등록하지 못했을 때 쓴다. */
        fun scan(context: Context, delayMinutes: Long = 0) {
            WorkManager.getInstance(context).enqueueUniqueWork(
                NOW, ExistingWorkPolicy.APPEND_OR_REPLACE,
                OneTimeWorkRequestBuilder<MediaScanWorker>().setInitialDelay(delayMinutes, TimeUnit.MINUTES).build(),
            )
        }

        private fun enqueueWatch(context: Context, policy: ExistingWorkPolicy) {
            val constraints = Constraints.Builder()
                .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
                .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
                .setTriggerContentUpdateDelay(30, TimeUnit.SECONDS)
                .setTriggerContentMaxDelay(5, TimeUnit.MINUTES)
                .build()
            WorkManager.getInstance(context)
                .enqueueUniqueWork(WATCH, policy, OneTimeWorkRequestBuilder<MediaScanWorker>().setConstraints(constraints).addTag(WATCH).build())
        }

        private val battery = Constraints.Builder().setRequiresBatteryNotLow(true).build()

        fun cancel(context: Context) = listOf(WATCH, NOW, DAILY).forEach { WorkManager.getInstance(context).cancelUniqueWork(it) }
    }
}

/** 갤러리에서 찾은 파일. 위치는 여행 기간의 사진만 따로 읽는다. */
data class FoundMedia(
    val uri: String, val path: String, val takenAt: Instant, val mimeType: String, val byteSize: Long, val name: String?, val ownedByApp: Boolean,
)

/** 찾은 파일과, 등록을 마친 뒤 [MediaScanner.finish]로 저장할 위치 */
class ScanBatch internal constructor(val found: List<FoundMedia>, internal val version: String, internal val generation: Long)

/** 지난번에 본 세대 번호보다 뒤에 추가된 파일을 찾는다. 휴대폰의 시계를 바꿔도 빠지지 않는다. */
@Singleton
class MediaScanner @Inject constructor(@param:ApplicationContext private val context: Context) {
    private val prefs = context.getSharedPreferences("media_scan", Context.MODE_PRIVATE)
    private val volume = MediaStore.VOLUME_EXTERNAL_PRIMARY

    /** 찾아서 등록하는 일과 로그아웃이 겹치지 않게 한다. */
    val lock = Mutex()

    /** 지금부터 추가되는 파일만 찾는다. 이미 있는 사진은 진행 중인 여행의 것만 한 번 찾는다. */
    fun begin() {
        val generation = MediaStore.getGeneration(context, volume)
        prefs.edit {
            clear()
            putString(VERSION, MediaStore.getVersion(context, volume))
            putLong(BASELINE, generation)
            putLong(GENERATION, generation)
            putLong(SCANNED_AT, System.currentTimeMillis())
            putBoolean(CATCH_UP, true)
        }
    }

    /** [ongoing]은 진행 중인 여행의 기간이다. 처음 켠 뒤 한 번만 쓴다. */
    fun next(ongoing: List<ClosedRange<Instant>>): ScanBatch {
        if (!prefs.contains(VERSION)) begin()
        val version = MediaStore.getVersion(context, volume)
        val generation = MediaStore.getGeneration(context, volume)
        val added = if (prefs.getString(VERSION, null) == version) {
            // 저장 중인 동영상은 다 찍은 뒤에야 보인다. 그때는 추가한 번호가 이미 지나갔으므로 수정한 번호로 찾는다.
            query(
                "${MediaStore.MediaColumns.GENERATION_MODIFIED} > ? AND ${MediaStore.MediaColumns.GENERATION_ADDED} > ?",
                prefs.getLong(GENERATION, 0).toString(), prefs.getLong(BASELINE, 0).toString(),
            )
        } else {
            // 시스템이 사진 목록을 다시 만들면 번호가 처음부터 시작한다. 마지막으로 찾은 뒤에 찍은 것만 본다.
            val since = Instant.ofEpochMilli(prefs.getLong(SCANNED_AT, System.currentTimeMillis())).minus(OVERLAP)
            query("${MediaStore.MediaColumns.DATE_TAKEN} >= ?", since.toEpochMilli().toString())
        }
        val earlier = if (!prefs.getBoolean(CATCH_UP, false)) emptyList() else ongoing.flatMap {
            query("${MediaStore.MediaColumns.DATE_TAKEN} BETWEEN ? AND ?", it.start.toEpochMilli().toString(), it.endInclusive.toEpochMilli().toString())
        }
        return ScanBatch((added + earlier).distinctBy { it.uri }.sortedBy { it.takenAt }, version, generation)
    }

    /** 찾은 파일을 모두 등록한 뒤에 부른다. 먼저 부르면 등록하지 못한 사진을 다시 찾지 못한다. */
    fun finish(batch: ScanBatch) = prefs.edit {
        // 목록이 새로 만들어졌으면 추가한 번호의 기준도 지금으로 옮긴다.
        if (prefs.getString(VERSION, null) != batch.version) putLong(BASELINE, batch.generation)
        putString(VERSION, batch.version)
        putLong(GENERATION, batch.generation)
        putLong(SCANNED_AT, System.currentTimeMillis())
        putBoolean(CATCH_UP, false)
    }

    /** [batch]를 찾은 뒤에 사진이 더 추가됐는지 */
    fun movedSince(batch: ScanBatch): Boolean = MediaStore.getGeneration(context, volume) != batch.generation

    fun clear() = prefs.edit { clear() }

    private fun query(where: String, vararg args: String): List<FoundMedia> =
        listOf(MediaStore.Images.Media.getContentUri(volume), MediaStore.Video.Media.getContentUri(volume)).flatMap { query(it, where, args) }

    /** 카메라 폴더와 이 앱이 저장한 파일만 읽는다. 화면 캡처와 메신저 사진은 열어 보지 않는다. */
    private fun query(collection: Uri, where: String, args: Array<out String>): List<FoundMedia> {
        val columns = arrayOf(
            MediaStore.MediaColumns._ID, MediaStore.MediaColumns.RELATIVE_PATH, MediaStore.MediaColumns.DATE_TAKEN, MediaStore.MediaColumns.DATE_ADDED,
            MediaStore.MediaColumns.MIME_TYPE, MediaStore.MediaColumns.SIZE, MediaStore.MediaColumns.DISPLAY_NAME, MediaStore.MediaColumns.OWNER_PACKAGE_NAME,
        )
        val mine = "(${MediaStore.MediaColumns.RELATIVE_PATH} LIKE ? OR ${MediaStore.MediaColumns.OWNER_PACKAGE_NAME} = ?)"
        val values = arrayOf(*args, "${AutoUploadRule.CAMERA_FOLDER}%", context.packageName)
        return buildList {
            context.contentResolver.query(collection, columns, "$where AND $mine", values, MediaStore.MediaColumns.DATE_ADDED)?.use { row ->
                while (row.moveToNext()) {
                    val path = row.getString(1).orEmpty()
                    if (path.startsWith(CAPTURE_FOLDER) && path != CAPTURE_FOLDER) continue // 서버에서 내려받은 사진
                    val taken = if (row.isNull(2)) row.getLong(3) * 1000 else row.getLong(2)
                    add(
                        FoundMedia(
                            uri = ContentUris.withAppendedId(collection, row.getLong(0)).toString(), path = path, takenAt = Instant.ofEpochMilli(taken),
                            mimeType = row.getString(4).orEmpty().lowercase(), byteSize = row.getLong(5), name = row.getString(6),
                            ownedByApp = row.getString(7) == context.packageName,
                        ),
                    )
                }
            }
        }
    }

    companion object {
        /** 앱 카메라로 찍은 사진의 폴더. 내려받은 사진은 이 아래의 여행별 폴더에 저장한다. */
        const val CAPTURE_FOLDER = "Pictures/Journey/"

        private const val VERSION = "version"
        private const val BASELINE = "baseline"
        private const val GENERATION = "generation"
        private const val SCANNED_AT = "scanned_at"
        private const val CATCH_UP = "catch_up"
        private val OVERLAP = Duration.ofHours(1)
    }
}
