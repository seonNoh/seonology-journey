package com.seonology.journey

import android.content.Intent
import android.graphics.Color as AndroidColor
import android.graphics.drawable.ColorDrawable
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.toArgb
import com.seonology.journey.ui.AppViewModel
import com.seonology.journey.ui.JourneyApp
import com.seonology.journey.ui.TabRequest
import com.seonology.journey.ui.components.MainTab
import com.seonology.journey.ui.theme.DarkPalette
import com.seonology.journey.ui.theme.JourneyTheme
import com.seonology.journey.ui.theme.LightPalette
import com.seonology.journey.ui.theme.ThemeMode
import com.seonology.journey.ui.theme.ThemeModeStore

class MainActivity : ComponentActivity() {
    private val vm: AppViewModel by viewModels()

    /** 인텐트로 받은 탭 요청. singleTop 이라 알림을 눌러 다시 열 때는 onNewIntent 로 들어온다. */
    private var tabRequest by mutableStateOf<TabRequest?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        ThemeModeStore.load(this)
        if (savedInstanceState == null) tabRequest = requestFrom(intent, 0)
        setContent {
            val dark = when (ThemeModeStore.mode) {
                ThemeMode.SYSTEM -> isSystemInDarkTheme()
                ThemeMode.LIGHT -> false
                ThemeMode.DARK -> true
            }
            // 앱 안에서 고른 모드에 맞춰 상태 표시줄·탐색 막대 아이콘 색을 바꾼다
            DisposableEffect(dark) {
                val bars = if (dark) {
                    SystemBarStyle.dark(AndroidColor.TRANSPARENT)
                } else {
                    SystemBarStyle.light(AndroidColor.TRANSPARENT, AndroidColor.TRANSPARENT)
                }
                enableEdgeToEdge(statusBarStyle = bars, navigationBarStyle = bars)
                // 기기 설정과 다른 모드를 고른 경우에도 창 바탕이 화면 색과 같게 한다
                window.setBackgroundDrawable(ColorDrawable((if (dark) DarkPalette else LightPalette).white.toArgb()))
                onDispose {}
            }
            JourneyTheme(dark = dark) {
                JourneyApp(vm, tabRequest)
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        requestFrom(intent, (tabRequest?.seq ?: 0) + 1)?.let { tabRequest = it }
    }

    override fun onStart() {
        super.onStart()
        vm.acquireRealtime()
    }

    override fun onStop() {
        vm.releaseRealtime()
        super.onStop()
    }

    private fun requestFrom(intent: Intent?, seq: Int): TabRequest? {
        val tab = when (intent?.getStringExtra(EXTRA_TAB)) {
            TAB_NEARBY -> MainTab.NEARBY
            TAB_GALLERY -> MainTab.GALLERY
            TAB_SETTINGS -> MainTab.SETTINGS
            TAB_SCHEDULE -> MainTab.SCHEDULE
            else -> return null
        }
        return TabRequest(tab, seq)
    }

    companion object {
        /** 시작 탭(알림·바로가기·검증용): schedule, nearby, gallery, settings. */
        const val EXTRA_TAB = "tab"
        const val TAB_SCHEDULE = "schedule"
        const val TAB_NEARBY = "nearby"
        const val TAB_GALLERY = "gallery"
        const val TAB_SETTINGS = "settings"
    }
}
