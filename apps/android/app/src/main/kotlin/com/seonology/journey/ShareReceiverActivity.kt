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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.core.media.ShareResult
import com.seonology.journey.feature.places.map.PlacesMap
import com.seonology.journey.feature.places.record.SharedPlaceRoute
import com.seonology.journey.feature.settings.AppLanguage
import com.seonology.journey.feature.settings.UserPreferences
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject

/**
 * 다른 앱에서 공유한 사진, 동영상, PDF를 받는다. 글자를 읽어 영수증, 장소, 여행 사진으로 나누고, 저장하기 전에 바꿀 수 있게 보여 준다.
 * 지도 주소나 글만 받으면 장소를 찾아 찜한다.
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
    private val map = PlacesMap(BuildConfig.MAPS_ENABLED)

    override fun attachBaseContext(base: Context) = super.attachBaseContext(AppLanguage.wrap(base))

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // 로그인이 만료된 동안에도 대기열에 넣어 두고, 다시 로그인하면 전송한다.
        if (auth.status.value == AuthStatus.SignedOut) return close(getString(R.string.share_sign_in_first))
        // 다른 앱이 `file:` 주소로 이 앱의 내부 파일을 가리켜 올리게 하지 못하도록 `content:`만 받는다.
        val uris = share.uris(intent).filter { it.scheme == ContentResolver.SCHEME_CONTENT }
        val caption = SharePlace.caption(intent)
        if (uris.isEmpty() && caption == null) return close(ShareResult.Empty.message(this))
        if (uris.isNotEmpty()) viewModel.open(uris, intent.type, caption)
        setContent {
            AppWindow(preferences) {
                val state by viewModel.state.collectAsStateWithLifecycle()
                // 파일 없이 링크나 글만 받았으면 바로 장소를 찾고, 파일을 장소로 골랐으면 나머지를 저장한 뒤에 찾는다.
                var place by rememberSaveable { mutableStateOf(caption.takeIf { uris.isEmpty() }) }
                LaunchedEffect(state.outcome) {
                    val outcome = state.outcome ?: return@LaunchedEffect
                    if (outcome.place == null) return@LaunchedEffect close(message(outcome))
                    message(outcome).takeIf { it.isNotEmpty() }?.let(::show)
                    place = outcome.place
                }
                val text = place
                if (text != null) {
                    SharedPlaceRoute(text, map, onClose = ::finish)
                } else {
                    BackHandler(enabled = state.saving) { } // 저장하는 동안 닫으면 읽을 권한이 사라진다
                    ShareScreen(state, onChoose = viewModel::choose, onSave = viewModel::save, onClose = { if (!state.saving) finish() })
                }
            }
        }
    }

    private fun message(outcome: ShareOutcome): String = listOfNotNull(
        outcome.receipts.takeIf { it > 0 }?.let { getString(R.string.share_receipts_added, it) },
        outcome.failedReceipts.takeIf { it > 0 }?.let { getString(R.string.share_receipts_failed, it) },
        outcome.photos?.message(this),
    ).joinToString("\n")

    private fun show(message: String) = Toast.makeText(this, message, Toast.LENGTH_LONG).show()

    private fun close(message: String) {
        show(message)
        finish()
    }
}
