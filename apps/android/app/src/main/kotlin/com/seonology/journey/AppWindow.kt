package com.seonology.journey

import android.graphics.Color
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.graphics.toArgb
import androidx.core.graphics.drawable.toDrawable
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.designsystem.DarkColors
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.LightColors
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.feature.settings.ThemeMode
import com.seonology.journey.feature.settings.UserPreferences

/** 사용자가 고른 화면 모드와 금액 숨김을 창 전체에 적용한다. */
@Composable
fun ComponentActivity.AppWindow(preferences: UserPreferences, content: @Composable () -> Unit) {
    val mode by preferences.theme.collectAsStateWithLifecycle()
    val hideAmounts by preferences.hideAmounts.collectAsStateWithLifecycle()
    val dark = when (mode) {
        ThemeMode.SYSTEM -> isSystemInDarkTheme()
        ThemeMode.LIGHT -> false
        ThemeMode.DARK -> true
    }
    // 앱에서 고른 화면 모드가 휴대폰과 달라도 시스템 막대의 아이콘과 창 바탕을 화면에 맞춘다.
    DisposableEffect(dark) {
        val bars = if (dark) SystemBarStyle.dark(Color.TRANSPARENT) else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
        enableEdgeToEdge(bars, bars)
        window.setBackgroundDrawable((if (dark) DarkColors else LightColors).bg.toArgb().toDrawable())
        onDispose { }
    }
    JourneyTheme(dark) { CompositionLocalProvider(LocalAmountsHidden provides hideAmounts, content = content) }
}
