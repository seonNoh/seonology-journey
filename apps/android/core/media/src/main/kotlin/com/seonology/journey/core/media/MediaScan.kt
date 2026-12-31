package com.seonology.journey.core.media

import android.content.ContentUris
import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import androidx.core.content.edit
import androidx.exifinterface.media.ExifInterface
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.time.Instant
import java.util.concurrent.TimeUnit

/** 여행을 고르고 대기열에 넣는 일은 `:feature:media`가 맡는다. */
fun interface NewMediaHandler {
    suspend fun handle(found: List<ScannedMedia>)
}

/** 사진이 추가되면 실행되고, 끝날 때 다음 감시를 다시 등록한다. */
@HiltWorker
class MediaScanWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val handler: NewMediaHandler,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result = try {
        val found = withContext(Dispatchers.IO) { MediaScanner(applicationContext).newItems() }
        if (found.isNotEmpty()) handler.handle(found)
        Result.success()
    } finally {
        watch(applicationContext)
    }

    companion object {
        fun watch(context: Context) {
            val constraints = Constraints.Builder()
                .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
                .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
                .setTriggerContentUpdateDelay(30, TimeUnit.SECONDS)
                .setTriggerContentMaxDelay(5, TimeUnit.MINUTES)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                "media-scan", ExistingWorkPolicy.APPEND_OR_REPLACE,
                OneTimeWorkRequestBuilder<MediaScanWorker>().setConstraints(constraints).build(),
            )
        }
    }
}

class MediaScanner(private val context: Context) {
    private val prefs = context.getSharedPreferences("media_scan", Context.MODE_PRIVATE)

    /** 지난번에 본 세대 번호보다 뒤에 추가된 파일. 휴대폰의 시계를 바꿔도 빠지지 않는다. */
    fun newItems(): List<ScannedMedia> {
        val volume = MediaStore.VOLUME_EXTERNAL_PRIMARY
        val version = MediaStore.getVersion(context, volume)
        val generation = MediaStore.getGeneration(context, volume)
        val since = if (prefs.getString("version", null) == version) prefs.getLong("generation", 0) else 0
        val found = query(MediaStore.Images.Media.getContentUri(volume), since) + query(MediaStore.Video.Media.getContentUri(volume), since)
        prefs.edit { putString("version", version).putLong("generation", generation) }
        return found
    }

    private fun query(collection: Uri, since: Long): List<ScannedMedia> {
        val columns = arrayOf(
            MediaStore.MediaColumns._ID, MediaStore.MediaColumns.RELATIVE_PATH, MediaStore.MediaColumns.DATE_TAKEN,
            MediaStore.MediaColumns.OWNER_PACKAGE_NAME,
        )
        val where = "${MediaStore.MediaColumns.GENERATION_ADDED} > ? AND ${MediaStore.MediaColumns.DATE_TAKEN} IS NOT NULL"
        return buildList {
            context.contentResolver.query(collection, columns, where, arrayOf(since.toString()), MediaStore.MediaColumns.DATE_TAKEN)?.use { row ->
                while (row.moveToNext()) {
                    val uri = ContentUris.withAppendedId(collection, row.getLong(0))
                    add(
                        ScannedMedia(
                            id = uri.toString(), path = row.getString(1).orEmpty(), takenAt = Instant.ofEpochMilli(row.getLong(2)),
                            location = location(uri), ownedByApp = row.getString(3) == context.packageName,
                        ),
                    )
                }
            }
        }
    }

    /** `ACCESS_MEDIA_LOCATION`이 없으면 위치 없이 진행한다. */
    private fun location(uri: Uri): GeoPoint? = try {
        context.contentResolver.openInputStream(MediaStore.setRequireOriginal(uri))?.use { stream ->
            ExifInterface(stream).latLong?.let { GeoPoint(it[0], it[1]) }
        }
    } catch (_: Exception) {
        null
    }
}
