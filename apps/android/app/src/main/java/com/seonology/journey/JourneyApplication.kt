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
import com.seonology.journey.push.PushState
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
        PushState.refresh(this)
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
    private val apiClient: OkHttpClient = Network.authedClient { auth.freshAccessToken() }
    val api: JourneyApi = Network.api(apiClient)
    val uploadClient: OkHttpClient = Network.plainClient
    val repository = JourneyRepository(context, db, api)
    val uploads = UploadQueue(context, db.uploads())
    val realtime = RealtimeClient(appScope, Network.plainClient, { auth.freshAccessToken() }, repository)
}
