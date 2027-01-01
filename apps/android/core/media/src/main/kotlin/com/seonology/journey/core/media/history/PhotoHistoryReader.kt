package com.seonology.journey.core.media.history

import android.Manifest.permission
import android.annotation.SuppressLint
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import androidx.core.content.ContextCompat
import androidx.exifinterface.media.ExifInterface
import com.seonology.journey.core.media.GeoPoint
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.ZoneInfo
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import java.time.Instant
import javax.inject.Inject

/** 지난 사진을 어디까지 읽을 수 있는지 */
enum class PhotoAccess {
    ALL,

    /** 고른 사진만 읽을 수 있다. */
    SELECTED,

    /** 사진은 읽을 수 있지만 위치를 읽을 수 없어 방문을 찾지 못한다. */
    NO_LOCATION,
    DENIED,
    ;

    val readable: Boolean get() = this == ALL || this == SELECTED
}

/** 지난 사진 한 장. [uri]는 이 휴대폰에서 미리보기를 그릴 때만 쓰고 보내지 않는다. */
data class HistoryPhoto(val uri: String, val takenAt: Instant, val location: GeoPoint) {
    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "HistoryPhoto($takenAt)"
}

/** [total]은 카메라로 찍은 사진의 수, [withoutLocation]은 그 가운데 위치가 없거나 읽지 못한 사진의 수이다. */
data class PhotoHistory(val photos: List<HistoryPhoto>, val total: Int, val withoutLocation: Int)

/** 지난 사진의 시각과 위치. 화면과 시험은 이 인터페이스를 쓴다. */
interface PhotoHistorySource {
    fun access(): PhotoAccess

    /** 시스템 창으로 요청할 권한 */
    fun permissions(): List<String>

    /**
     * 카메라로 찍은 사진을 한 장씩 열어 위치를 읽는다. [zones] 안의 사진은 결과에 넣지 않는다.
     * [onProgress]에는 읽은 수와 전체 수를 넘긴다. 부른 쪽의 코루틴을 취소하면 다음 사진을 열기 전에 멈춘다.
     */
    suspend fun read(zones: List<ZoneInfo>, onProgress: (done: Int, total: Int) -> Unit): PhotoHistory
}

/**
 * 읽기만 하고 아무것도 저장하지 않는다.
 * `MediaScanner.newItems()`는 마지막으로 본 세대 번호를 저장하므로 쓰지 않는다. 여기서 부르면 자동 올리기가 그 사진들을 건너뛴다.
 */
class PhotoHistoryReader @Inject constructor(@param:ApplicationContext private val context: Context) : PhotoHistorySource {
    override fun access(): PhotoAccess = access(Build.VERSION.SDK_INT) {
        ContextCompat.checkSelfPermission(context, it) == PackageManager.PERMISSION_GRANTED
    }

    override fun permissions(): List<String> = permissions(Build.VERSION.SDK_INT)

    override suspend fun read(zones: List<ZoneInfo>, onProgress: (done: Int, total: Int) -> Unit): PhotoHistory = withContext(Dispatchers.IO) {
        val taken = cameraPhotos()
        val photos = mutableListOf<HistoryPhoto>()
        var withoutLocation = 0
        onProgress(0, taken.size)
        taken.forEachIndexed { i, (uri, at) ->
            ensureActive()
            val location = location(uri)
            when {
                location == null -> withoutLocation++
                !PlaceZones.isPrivate(zones, location.lat, location.lng) -> photos += HistoryPhoto(uri.toString(), at, location)
            }
            if ((i + 1) % PROGRESS_STEP == 0 || i == taken.lastIndex) onProgress(i + 1, taken.size)
        }
        PhotoHistory(photos, taken.size, withoutLocation)
    }

    private fun cameraPhotos(): List<Pair<Uri, Instant>> {
        val collection = MediaStore.Images.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
        val columns = arrayOf(MediaStore.Images.Media._ID, MediaStore.Images.Media.DATE_TAKEN)
        val where = "${MediaStore.Images.Media.RELATIVE_PATH} LIKE ? AND ${MediaStore.Images.Media.DATE_TAKEN} > 0"
        return buildList {
            context.contentResolver.query(collection, columns, where, arrayOf("$CAMERA_FOLDER%"), MediaStore.Images.Media.DATE_TAKEN)?.use { row ->
                while (row.moveToNext()) {
                    add(ContentUris.withAppendedId(collection, row.getLong(0)) to Instant.ofEpochMilli(row.getLong(1)))
                }
            }
        }
    }

    /** 사진을 읽는 사이에 지웠거나 위치 권한을 거둔 사진은 위치가 없는 것으로 본다. */
    private fun location(uri: Uri): GeoPoint? = try {
        context.contentResolver.openInputStream(MediaStore.setRequireOriginal(uri))?.use { stream ->
            ExifInterface(stream).latLong?.let { valid(it[0], it[1]) }
        }
    } catch (_: Exception) {
        null
    }

    internal companion object {
        const val CAMERA_FOLDER = "DCIM/Camera/"

        /** 사진마다 알리면 화면을 다시 그리는 일이 읽는 일보다 많아진다. */
        const val PROGRESS_STEP = 20

        /** 위치를 얻지 못한 카메라는 (0, 0)을 적는다. */
        fun valid(lat: Double, lng: Double): GeoPoint? =
            if (lat in -90.0..90.0 && lng in -180.0..180.0 && (lat != 0.0 || lng != 0.0)) GeoPoint(lat, lng) else null

        @SuppressLint("InlinedApi") // lint는 [sdk]로 버전을 가른 것을 알지 못한다.
        fun access(sdk: Int, granted: (String) -> Boolean): PhotoAccess {
            val all = granted(if (sdk >= Build.VERSION_CODES.TIRAMISU) permission.READ_MEDIA_IMAGES else permission.READ_EXTERNAL_STORAGE)
            val some = sdk >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE && granted(permission.READ_MEDIA_VISUAL_USER_SELECTED)
            return when {
                !all && !some -> PhotoAccess.DENIED
                !granted(permission.ACCESS_MEDIA_LOCATION) -> PhotoAccess.NO_LOCATION
                all -> PhotoAccess.ALL
                else -> PhotoAccess.SELECTED
            }
        }

        @SuppressLint("InlinedApi")
        fun permissions(sdk: Int): List<String> = buildList {
            add(if (sdk >= Build.VERSION_CODES.TIRAMISU) permission.READ_MEDIA_IMAGES else permission.READ_EXTERNAL_STORAGE)
            if (sdk >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) add(permission.READ_MEDIA_VISUAL_USER_SELECTED)
            add(permission.ACCESS_MEDIA_LOCATION)
        }
    }
}

@Module
@InstallIn(SingletonComponent::class)
internal abstract class PhotoHistoryModule {
    @Binds
    abstract fun source(reader: PhotoHistoryReader): PhotoHistorySource
}
