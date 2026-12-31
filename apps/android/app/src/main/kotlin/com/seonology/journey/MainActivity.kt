package com.seonology.journey

import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.toArgb
import androidx.core.graphics.drawable.toDrawable
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.designsystem.DarkColors
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.LightColors
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.notify.NotificationTarget
import com.seonology.journey.feature.settings.AppLanguage
import com.seonology.journey.feature.settings.ThemeMode
import com.seonology.journey.feature.settings.UserPreferences
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject

@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    @Inject
    lateinit var runtime: AppRuntime

    @Inject
    lateinit var preferences: UserPreferences

    private val viewModel: AppViewModel by viewModels()

    /** 알림을 눌러 열었을 때 갈 화면. 앱이 이미 떠 있으면 [onNewIntent]로 들어온다. */
    private var target by mutableStateOf<NotificationTarget?>(null)

    override fun attachBaseContext(base: Context) = super.attachBaseContext(AppLanguage.wrap(base))

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        runtime.createChannels() // 언어를 바꾸면 화면이 다시 만들어진다
        if (savedInstanceState == null) target = NotificationTarget.from(intent)
        setContent {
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
            JourneyTheme(dark) {
                CompositionLocalProvider(LocalAmountsHidden provides hideAmounts) {
                    JourneyApp(viewModel, target, onTargetOpened = { target = null })
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        NotificationTarget.from(intent)?.let { target = it }
    }

    override fun onStart() {
        super.onStart()
        runtime.shown()
    }

    override fun onStop() {
        if (!isChangingConfigurations) runtime.hidden()
        super.onStop()
    }
}
