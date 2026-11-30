package com.seonology.journey.ui.theme

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** 화면 모드. 기본은 기기 설정을 따르고, 고른 값은 이 기기에만 저장한다. */
enum class ThemeMode { SYSTEM, LIGHT, DARK }

object ThemeModeStore {
    private const val PREFS = "journey_ui"
    private const val KEY = "theme_mode"

    var mode by mutableStateOf(ThemeMode.SYSTEM)
        private set

    private var loaded = false

    fun load(context: Context) {
        if (loaded) return
        val saved = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY, null)
        mode = ThemeMode.entries.firstOrNull { it.name == saved } ?: ThemeMode.SYSTEM
        loaded = true
    }

    fun set(context: Context, next: ThemeMode) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY, next.name).apply()
        mode = next
    }
}
