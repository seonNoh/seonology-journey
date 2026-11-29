package com.seonology.journey

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.core.content.IntentCompat
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.launch

/**
 * 카메라·사진 앱의 공유 인텐트(사진·동영상)를 받아 업로드 대기열에 넣는다(설계서 6.6).
 * 화면 없이 대기열 등록만 하고 끝난다.
 */
class ShareReceiverActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val uris: List<Uri> = when (intent?.action) {
            Intent.ACTION_SEND -> listOfNotNull(IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java))
            Intent.ACTION_SEND_MULTIPLE ->
                IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
            else -> emptyList()
        }
        val container = (application as JourneyApplication).container
        lifecycleScope.launch {
            val tripId = container.repository.selectedTripIdNow() ?: container.repository.activeTripId()
            val message = when {
                !container.auth.signedIn.value -> "먼저 Journey에 로그인하세요"
                tripId == null -> "받은 여정이 없어 올릴 곳이 없습니다"
                uris.isEmpty() -> "공유받은 사진이 없습니다"
                else -> {
                    val added = uris.count { container.uploads.enqueueShared(tripId, it) }
                    if (added > 0) "${added}개를 업로드 대기열에 넣었습니다" else "사진·동영상을 읽지 못했습니다"
                }
            }
            Toast.makeText(this@ShareReceiverActivity, message, Toast.LENGTH_SHORT).show()
            finish()
        }
    }
}
