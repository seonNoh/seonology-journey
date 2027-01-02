package com.seonology.journey.core.media.auto

import android.content.Context
import androidx.core.content.edit
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.media.MediaScanWorker
import com.seonology.journey.core.media.MediaScanner
import com.seonology.journey.core.media.OriginalPolicy
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.media.UploadSettings
import com.seonology.journey.core.media.UploadStarter
import com.seonology.journey.core.media.history.PhotoAccess
import com.seonology.journey.core.media.history.PhotoHistorySource
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import javax.inject.Inject
import javax.inject.Singleton

/** 이 휴대폰의 `journey_upload`에 저장하는 설정 */
@Singleton
class DeviceUploadSettings @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val scanner: MediaScanner,
    private val photos: PhotoHistorySource,
    private val dao: UploadDao,
    private val starter: UploadStarter,
) : UploadSettings {
    private val prefs = context.getSharedPreferences("journey_upload", Context.MODE_PRIVATE)
    private val values = MutableStateFlow(
        UploadPreferences(
            auto = prefs.getBoolean(AUTO, false), photosWifiOnly = prefs.getBoolean(PHOTOS_WIFI, false), originals = OriginalPolicy.of(prefs.getString(ORIGINALS, null)),
        ),
    )
    override val state = values.asStateFlow()

    override suspend fun setAuto(on: Boolean): Boolean {
        if (!on) MediaScanWorker.cancel(context)
        return scanner.lock.withLock {
            when {
                !on -> save(state.value.copy(auto = false)).let { true }
                photos.access() != PhotoAccess.ALL -> false
                state.value.auto -> true
                else -> {
                    withContext(Dispatchers.IO) { scanner.begin() }
                    save(state.value.copy(auto = true))
                    MediaScanWorker.start(context)
                    MediaScanWorker.scan(context)
                    true
                }
            }
        }
    }

    override suspend fun setPhotosWifiOnly(on: Boolean) {
        save(state.value.copy(photosWifiOnly = on))
        dao.setPhotosNeedWifi(on)
        starter.start()
    }

    override suspend fun setOriginals(policy: OriginalPolicy) = save(state.value.copy(originals = policy))

    override suspend fun clear() {
        MediaScanWorker.cancel(context)
        scanner.lock.withLock {
            scanner.clear()
            prefs.edit { clear() }
            values.value = UploadPreferences()
        }
    }

    private fun save(new: UploadPreferences) {
        prefs.edit {
            putBoolean(AUTO, new.auto)
            putBoolean(PHOTOS_WIFI, new.photosWifiOnly)
            putString(ORIGINALS, new.originals.value)
        }
        values.value = new
    }

    private companion object {
        const val AUTO = "auto"
        const val PHOTOS_WIFI = "photos_wifi_only"
        const val ORIGINALS = "originals"
    }
}
