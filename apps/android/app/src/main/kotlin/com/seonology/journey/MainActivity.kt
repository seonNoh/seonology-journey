package com.seonology.journey

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.seonology.journey.feature.settings.AppLanguage
import com.seonology.journey.feature.settings.UserPreferences
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject

@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    @Inject
    lateinit var runtime: AppRuntime

    @Inject
    lateinit var preferences: UserPreferences

    @Inject
    lateinit var lock: LedgerLockController

    private val viewModel: AppViewModel by viewModels()

    private lateinit var unlocker: LedgerUnlocker
    private val secure by lazy { SecureWindow(window) }

    /** 알림이나 바로가기로 열었을 때 갈 화면. 앱이 이미 떠 있으면 [onNewIntent]로 들어온다. */
    private var target by mutableStateOf<AppTarget?>(null)

    override fun attachBaseContext(base: Context) = super.attachBaseContext(AppLanguage.wrap(base))

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        runtime.createChannels() // 언어를 바꾸면 화면이 다시 만들어진다
        unlocker = LedgerUnlocker(this, lock)
        if (savedInstanceState == null) target = AppTarget.from(intent)
        setContent {
            AppWindow(preferences) {
                // 앱이 숨겨진 동안에도 받아, 다시 나올 때 풀려 있던 화면이 한 번 그려지지 않게 한다.
                val enabled by lock.enabled.collectAsState()
                val unlocked by lock.unlocked.collectAsState()
                val gate = LedgerGate(
                    enabled = enabled, unlocked = unlocked, window = secure, problem = unlocker.problem,
                    onUnlock = unlocker::unlock, onOpenSettings = unlocker::openSecuritySettings, confirm = unlocker::confirm,
                )
                JourneyApp(viewModel, gate, target, onTargetOpened = { target = null })
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        AppTarget.from(intent)?.let { target = it }
    }

    override fun onStart() {
        lock.shown() // 화면을 그리기 전에 5분이 지났는지 본다
        unlocker.shown()
        super.onStart()
        runtime.shown()
    }

    override fun onStop() {
        // 화면을 돌리거나 접어서 다시 만들어질 때는 앱을 벗어난 것이 아니다.
        if (!isChangingConfigurations) {
            lock.hidden()
            runtime.hidden()
        }
        super.onStop()
    }
}
