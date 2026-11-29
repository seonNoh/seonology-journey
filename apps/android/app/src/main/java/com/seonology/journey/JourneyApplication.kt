package com.seonology.journey

import android.app.Application
import android.content.Context
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.auth.AuthManager
import com.seonology.journey.auth.AuthStateStore
import com.seonology.journey.data.JourneyRepository
import com.seonology.journey.data.local.JourneyDatabase
import com.seonology.journey.data.remote.JourneyApi
import com.seonology.journey.data.remote.Network
import com.seonology.journey.domain.TimeText
import com.seonology.journey.notify.Notifier
import com.seonology.journey.location.LocationGuide
import com.seonology.journey.location.LocationShareService
import com.seonology.journey.location.ShareSettings
import com.seonology.journey.push.PushRegistrar
import com.seonology.journey.session.SessionSteps
import com.seonology.journey.session.SessionTerminator
import com.seonology.journey.session.SignOutReason
import com.seonology.journey.realtime.RealtimeClient
import com.seonology.journey.upload.UploadQueue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient

class JourneyApplication : Application() {
    lateinit var container: AppContainer
        private set

    override fun onCreate() {
        super.onCreate()
        container = AppContainer(this)
        Notifier.createChannels(this)
        // 로그인돼 있으면 현재 FCM 토큰을 서버에 등록한다(이미 같은 토큰이면 건너뛴다).
        container.appScope.launch { container.push.registerCurrent() }
        // 앱이 꺼져 있는 동안 남은 업로드가 있으면 다시 깨운다.
        UploadQueue.schedule(this)
        showRealtimeAlerts()
    }

    /** WebSocket `context.alert`(출발 임박·근처 후보)를 알림으로 올린다. 같은 카드는 같은 알림 번호로 덮는다. */
    private fun showRealtimeAlerts() {
        container.appScope.launch {
            container.realtime.alerts.collect { alert ->
                when (alert) {
                    is ContextAlertData.Departure -> {
                        val card = alert.departure.card
                        val body = listOfNotNull(
                            TimeText.hourMinute(alert.departure.leaveAt, card.timezone)?.let { "${it}에 출발" },
                            card.placeName,
                        ).joinToString(" · ")
                        Notifier.show(this@JourneyApplication, Notifier.CHANNEL_DEPARTURE, card.id.hashCode(), card.title, body, MainActivity.TAB_NEARBY)
                    }
                    is ContextAlertData.Nearby -> {
                        val card = alert.nearbyCard.card
                        val body = listOfNotNull("${alert.nearbyCard.distanceM.toInt()}m", card.placeNameLocal, card.notes).joinToString(" · ")
                        Notifier.show(this@JourneyApplication, Notifier.CHANNEL_NEARBY, card.id.hashCode(), "근처: ${card.title}", body, MainActivity.TAB_NEARBY)
                    }
                }
            }
        }
    }
}

/** 수동 의존성 묶음. */
class AppContainer(context: Context) {
    val appScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    val auth = AuthManager(context, AuthStateStore(context))
    val db: JourneyDatabase = JourneyDatabase.create(context)
    private val apiClient: OkHttpClient = Network.authedClient(
        token = { auth.freshAccessToken() },
        onUnauthorized = { signOut(SignOutReason.UNAUTHORIZED) },
    )
    val api: JourneyApi = Network.api(apiClient)
    val uploadClient: OkHttpClient = Network.plainClient
    val repository = JourneyRepository(context, db, api)
    val uploads = UploadQueue(context, db.uploads())
    val share = ShareSettings(context)
    val push = PushRegistrar(context, api) { auth.signedIn.value }
    val realtime = RealtimeClient(
        scope = appScope,
        client = Network.plainClient,
        token = { rejected -> auth.freshAccessToken(rejected) },
        roomUrl = { trip -> Network.tripRoomUrl(trip, push.deviceId()) },
        onCardChanged = { card, deleted -> repository.applyCardChange(card, deleted) },
    )
    val session = SessionTerminator(AppSessionSteps(context, this))

    init {
        auth.onSessionInvalid = { signOut(SignOutReason.TOKEN_REVOKED) }
        repository.signedIn = { auth.signedIn.value }
    }

    /** 모든 로그아웃의 입구. 화면이 닫혀도 끝나도록 앱 범위에서 실행한다. */
    fun signOut(reason: SignOutReason) {
        appScope.launch { session.terminate(reason) }
    }
}

/** 로그아웃 때 실제로 거두는 항목. 업로드 대기열(upload_queue·uploads 폴더·journey-upload 작업)은 남긴다. */
private class AppSessionSteps(private val context: Context, private val c: AppContainer) : SessionSteps {
    override fun stopLocationShare() {
        LocationShareService.stop(context)
        c.share.set(false)
    }

    override fun releaseRealtime() = c.realtime.shutdown()

    override suspend fun clearLocationGuide() = LocationGuide(context).clear()

    override suspend fun unregisterPush() = c.push.unregister()

    override fun clearAuth() = c.auth.signOut()

    override suspend fun clearMirror() {
        c.repository.clearLocal()
    }
}
