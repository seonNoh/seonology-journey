package com.seonology.journey.feature.settings

import android.Manifest.permission
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat

enum class PermissionKind { NOTIFICATIONS, CAMERA, PHOTOS, LOCATION, BACKGROUND_LOCATION }

enum class PermissionState {
    Granted,

    /** 고른 사진만, 사진의 위치 제외, 대략적인 위치처럼 일부만 허용함 */
    Partial,
    Denied,

    /** 항상 허용은 위치 권한을 먼저 허용해야 요청할 수 있다. */
    NeedsLocation,
}

/** 권한의 상태와 요청할 이름. [sdk]와 [granted]만 보므로 버전마다 시험할 수 있다. */
@SuppressLint("InlinedApi") // lint는 [sdk]로 버전을 가른 것을 알지 못한다.
internal class Permissions(private val sdk: Int, private val notifications: Boolean, private val granted: (String) -> Boolean) {
    fun state(kind: PermissionKind): PermissionState = when (kind) {
        PermissionKind.NOTIFICATIONS -> if (notifications) PermissionState.Granted else PermissionState.Denied
        PermissionKind.CAMERA -> if (granted(permission.CAMERA)) PermissionState.Granted else PermissionState.Denied
        PermissionKind.PHOTOS -> photos()
        PermissionKind.LOCATION -> when {
            granted(permission.ACCESS_FINE_LOCATION) -> PermissionState.Granted
            granted(permission.ACCESS_COARSE_LOCATION) -> PermissionState.Partial
            else -> PermissionState.Denied
        }

        PermissionKind.BACKGROUND_LOCATION -> when {
            !granted(permission.ACCESS_FINE_LOCATION) -> PermissionState.NeedsLocation
            granted(permission.ACCESS_BACKGROUND_LOCATION) -> PermissionState.Granted
            else -> PermissionState.Denied
        }
    }

    private fun photos(): PermissionState {
        val all = if (sdk >= Build.VERSION_CODES.TIRAMISU) {
            granted(permission.READ_MEDIA_IMAGES) && granted(permission.READ_MEDIA_VIDEO)
        } else {
            granted(permission.READ_EXTERNAL_STORAGE)
        }
        val some = sdk >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE && granted(permission.READ_MEDIA_VISUAL_USER_SELECTED)
        return when {
            all && granted(permission.ACCESS_MEDIA_LOCATION) -> PermissionState.Granted
            all || some -> PermissionState.Partial
            else -> PermissionState.Denied
        }
    }

    /** 시스템 창으로 요청할 이름. 비어 있으면 요청할 수 없으므로 앱의 설정 화면을 연다. */
    fun names(kind: PermissionKind): List<String> = when (kind) {
        PermissionKind.NOTIFICATIONS -> if (sdk >= Build.VERSION_CODES.TIRAMISU) listOf(permission.POST_NOTIFICATIONS) else emptyList()
        PermissionKind.CAMERA -> listOf(permission.CAMERA)
        PermissionKind.PHOTOS -> buildList {
            if (sdk >= Build.VERSION_CODES.TIRAMISU) {
                add(permission.READ_MEDIA_IMAGES)
                add(permission.READ_MEDIA_VIDEO)
            } else {
                add(permission.READ_EXTERNAL_STORAGE)
            }
            if (sdk >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) add(permission.READ_MEDIA_VISUAL_USER_SELECTED)
            add(permission.ACCESS_MEDIA_LOCATION) // 없으면 위치가 빠진 사진이 올라간다
        }

        PermissionKind.LOCATION -> listOf(permission.ACCESS_FINE_LOCATION, permission.ACCESS_COARSE_LOCATION)
        PermissionKind.BACKGROUND_LOCATION -> listOf(permission.ACCESS_BACKGROUND_LOCATION) // 다른 권한과 함께 요청하면 시스템이 무시한다
    }

    companion object {
        fun of(context: Context) = Permissions(Build.VERSION.SDK_INT, NotificationManagerCompat.from(context).areNotificationsEnabled()) {
            ContextCompat.checkSelfPermission(context, it) == PackageManager.PERMISSION_GRANTED
        }
    }
}
