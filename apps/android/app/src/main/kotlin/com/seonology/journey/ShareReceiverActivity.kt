package com.seonology.journey

import android.content.Context
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.lifecycle.lifecycleScope
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.feature.settings.AppLanguage
import com.seonology.journey.feature.trips.TripSelection
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import javax.inject.Inject

/**
 * 다른 앱에서 공유한 사진과 동영상을 화면 없이 대기열에 넣는다. 보고 있던 여행에 넣고, 없으면 진행 중이거나 가장 가까운 여행에 넣는다.
 * 파일을 읽을 권한은 이 화면이 살아 있는 동안만 유지되므로 복사가 끝난 뒤에 닫는다.
 */
@AndroidEntryPoint
class ShareReceiverActivity : ComponentActivity() {
    @Inject
    lateinit var auth: AuthManager

    @Inject
    lateinit var share: ShareMediaHelper

    @Inject
    lateinit var selection: TripSelection

    override fun attachBaseContext(base: Context) = super.attachBaseContext(AppLanguage.wrap(base))

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        lifecycleScope.launch {
            // 로그인이 만료된 동안에도 저장된 여행에 넣어 두고, 다시 로그인하면 전송한다.
            val message = if (auth.status.value == AuthStatus.SignedOut) {
                getString(R.string.share_sign_in_first)
            } else {
                share.receive(share.uris(intent), selection.active.first()?.id).message(this@ShareReceiverActivity)
            }
            Toast.makeText(this@ShareReceiverActivity, message, Toast.LENGTH_SHORT).show()
            finish()
        }
    }
}
