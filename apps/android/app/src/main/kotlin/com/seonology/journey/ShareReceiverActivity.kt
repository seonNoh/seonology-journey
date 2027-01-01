package com.seonology.journey

import android.content.ContentResolver
import android.content.Context
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.core.media.ShareResult
import com.seonology.journey.feature.settings.AppLanguage
import com.seonology.journey.feature.settings.UserPreferences
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject

/**
 * 다른 앱에서 공유한 사진, 동영상, PDF를 받는다. 글자를 읽어 영수증과 여행 사진으로 나누고, 저장하기 전에 바꿀 수 있게 보여 준다.
 * 파일을 읽을 권한은 이 화면이 살아 있는 동안만 유지되므로 복사가 끝난 뒤에 닫는다.
 */
@AndroidEntryPoint
class ShareReceiverActivity : ComponentActivity() {
    @Inject
    lateinit var auth: AuthManager

    @Inject
    lateinit var share: ShareMediaHelper

    @Inject
    lateinit var preferences: UserPreferences

    private val viewModel: ShareViewModel by viewModels()

    override fun attachBaseContext(base: Context) = super.attachBaseContext(AppLanguage.wrap(base))

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // 로그인이 만료된 동안에도 대기열에 넣어 두고, 다시 로그인하면 전송한다.
        if (auth.status.value == AuthStatus.SignedOut) return close(getString(R.string.share_sign_in_first))
        // 다른 앱이 `file:` 주소로 이 앱의 내부 파일을 가리켜 올리게 하지 못하도록 `content:`만 받는다.
        val uris = share.uris(intent).filter { it.scheme == ContentResolver.SCHEME_CONTENT }
        if (uris.isEmpty()) return close(ShareResult.Empty.message(this))
        viewModel.open(uris, intent.type)
        setContent {
            AppWindow(preferences) {
                val state by viewModel.state.collectAsStateWithLifecycle()
                LaunchedEffect(state.outcome) { state.outcome?.let { close(message(it)) } }
                BackHandler(enabled = state.saving) { } // 저장하는 동안 닫으면 읽을 권한이 사라진다
                ShareScreen(state, onChoose = viewModel::choose, onSave = viewModel::save, onClose = { if (!state.saving) finish() })
            }
        }
    }

    private fun message(outcome: ShareOutcome): String = listOfNotNull(
        outcome.receipts.takeIf { it > 0 }?.let { getString(R.string.share_receipts_added, it) },
        outcome.failedReceipts.takeIf { it > 0 }?.let { getString(R.string.share_receipts_failed, it) },
        outcome.photos?.message(this),
    ).joinToString("\n")

    private fun close(message: String) {
        Toast.makeText(this, message, Toast.LENGTH_LONG).show()
        finish()
    }
}
