package com.seonology.journey.notify

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.seonology.journey.MainActivity
import com.seonology.journey.R

/** 알림 채널과 알림 표시. */
object Notifier {
    const val CHANNEL_DEPARTURE = "departure"
    const val CHANNEL_NEARBY = "nearby"
    const val CHANNEL_PUSH = "push"
    const val CHANNEL_SHARING = "sharing"

    fun createChannels(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannels(
            listOf(
                NotificationChannel(CHANNEL_DEPARTURE, "출발 알림", NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel(CHANNEL_NEARBY, "주변 장소·현장 안내", NotificationManager.IMPORTANCE_DEFAULT),
                NotificationChannel(CHANNEL_PUSH, "여정 소식", NotificationManager.IMPORTANCE_DEFAULT),
                NotificationChannel(CHANNEL_SHARING, "위치 공유 중", NotificationManager.IMPORTANCE_LOW),
            ),
        )
    }

    fun canPost(context: Context): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) ==
            PackageManager.PERMISSION_GRANTED

    /** 알림을 누르면 앱을 열고, [tab]이 있으면 그 탭으로 옮긴다(MainActivity.EXTRA_TAB 값). */
    fun openAppIntent(context: Context, tab: String? = null): PendingIntent = PendingIntent.getActivity(
        context,
        tab?.hashCode() ?: 0,
        Intent(context, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
            .apply { if (tab != null) putExtra(MainActivity.EXTRA_TAB, tab) },
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    /** 알림을 올렸으면 true. 권한이 없으면 false 를 돌려줘 호출한 쪽이 다음에 다시 알릴 수 있게 한다. */
    fun show(context: Context, channel: String, id: Int, title: String, body: String, tab: String? = null): Boolean {
        if (!canPost(context)) return false
        val notification = NotificationCompat.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_stat_journey)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setContentIntent(openAppIntent(context, tab))
            .setAutoCancel(true)
            .build()
        return try {
            NotificationManagerCompat.from(context).notify(id, notification)
            true
        } catch (_: SecurityException) {
            // 사용자가 알림 권한을 거둔 경우
            false
        }
    }
}
