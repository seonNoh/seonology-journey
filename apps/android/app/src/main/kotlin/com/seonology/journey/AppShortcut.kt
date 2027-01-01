package com.seonology.journey

import android.content.Intent
import com.seonology.journey.core.notify.NotificationTarget

/** 앱 아이콘을 길게 눌러 여는 바로가기. [id]는 `res/xml/shortcuts.xml`의 값과 같다. */
enum class AppShortcut(val id: String) {
    RECEIPT("receipt"),
    EXPENSE("expense"),
    NEARBY("nearby"),
    TODAY("today"),
    ;

    companion object {
        const val EXTRA = "shortcut"

        fun of(id: String?): AppShortcut? = entries.find { it.id == id }
    }
}

/** 앱을 연 까닭에 따라 처음 보여 줄 화면 */
sealed interface AppTarget {
    data class Notice(val target: NotificationTarget) : AppTarget
    data class Shortcut(val shortcut: AppShortcut) : AppTarget

    /** 여행이 정해지지 않아 보고 있던 여행이나 가장 가까운 여행이 필요한지 */
    val needsTrip: Boolean
        get() = when (this) {
            is Notice -> target.tripId == null
            is Shortcut -> shortcut == AppShortcut.NEARBY
        }

    companion object {
        /** 앱 아이콘을 눌러 열었으면 null이다. */
        fun from(intent: Intent?): AppTarget? =
            AppShortcut.of(intent?.getStringExtra(AppShortcut.EXTRA))?.let(::Shortcut) ?: NotificationTarget.from(intent)?.let(::Notice)
    }
}
