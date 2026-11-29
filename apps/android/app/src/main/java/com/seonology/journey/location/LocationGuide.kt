package com.seonology.journey.location

import android.Manifest
import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.content.ContextCompat
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.google.android.gms.location.CurrentLocationRequest
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingEvent
import com.google.android.gms.location.GeofencingRequest
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.seonology.journey.JourneyApplication
import com.seonology.journey.MainActivity
import com.seonology.journey.api.model.CardCategory
import com.seonology.journey.api.model.TripStatus
import com.seonology.journey.domain.DepartureWindow
import com.seonology.journey.domain.GeofencePlanner
import com.seonology.journey.domain.TimeText
import com.seonology.journey.notify.Notifier
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.tasks.await
import java.time.Instant
import java.time.LocalDate
import java.util.concurrent.TimeUnit

object LocationPermissions {
    fun hasFine(context: Context) =
        ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) ==
            PackageManager.PERMISSION_GRANTED

    fun hasBackground(context: Context) =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.Q ||
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_BACKGROUND_LOCATION) ==
            PackageManager.PERMISSION_GRANTED
}

/**
 * 여행 중 현장 안내(설계서 6.5).
 * - 지오펜스: 진행 중 여정의 미방문 방문 후보·당일 카드를 최대 50개 등록한다.
 * - 출발 알림: 15분마다 다음 교통·예약 카드가 90~30분 안에 있으면 서버 현장 컨텍스트로 출발 시각을 알린다.
 */
class LocationGuide(private val context: Context) {
    private val geofencing = LocationServices.getGeofencingClient(context)
    private val fused = LocationServices.getFusedLocationProviderClient(context)

    private val pendingIntent: PendingIntent by lazy {
        PendingIntent.getBroadcast(
            context,
            0,
            Intent(context, GeofenceReceiver::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,
        )
    }

    @SuppressLint("MissingPermission")
    suspend fun lastLocation(): android.location.Location? {
        if (!LocationPermissions.hasFine(context)) return null
        return runCatching {
            // 해외 로밍·기내 모드처럼 네트워크 위치가 없을 때도 GPS로 잡히도록 높은 정확도로 요청하고,
            // 1분 안의 캐시 좌표가 있으면 그대로 쓴다.
            val request = CurrentLocationRequest.Builder()
                .setPriority(Priority.PRIORITY_HIGH_ACCURACY)
                .setMaxUpdateAgeMillis(60_000)
                .setDurationMillis(20_000)
                .build()
            fused.getCurrentLocation(request, null).await() ?: fused.lastLocation.await()
        }.getOrNull()
    }

    /** 활성 여정이 진행 중이면 지오펜스·출발 확인 작업을 다시 맞추고, 아니면 모두 지운다. */
    @SuppressLint("MissingPermission")
    suspend fun sync() {
        val container = (context.applicationContext as JourneyApplication).container
        val repo = container.repository
        val tripId = repo.activeTripId()
        val trip = tripId?.let { repo.cachedTrip(it) }
        if (trip == null || trip.status != TripStatus.ONGOING || !LocationPermissions.hasFine(context)) {
            runCatching { geofencing.removeGeofences(pendingIntent).await() }
            WorkManager.getInstance(context).cancelUniqueWork(DEPARTURE_WORK)
            return
        }
        scheduleDepartureChecks()
        if (!LocationPermissions.hasBackground(context)) return

        val here = lastLocation()?.let { it.latitude to it.longitude }
        val targets = GeofencePlanner.plan(
            repo.cachedCards(trip.id),
            repo.cachedDays(trip.id),
            LocalDate.now(),
            here,
        )
        runCatching { geofencing.removeGeofences(pendingIntent).await() }
        if (targets.isEmpty()) return
        val request = GeofencingRequest.Builder()
            .setInitialTrigger(GeofencingRequest.INITIAL_TRIGGER_ENTER)
            .addGeofences(
                targets.map {
                    Geofence.Builder()
                        .setRequestId(it.cardId)
                        .setCircularRegion(it.lat, it.lng, it.radiusM.toFloat())
                        .setExpirationDuration(TimeUnit.DAYS.toMillis(1))
                        .setTransitionTypes(Geofence.GEOFENCE_TRANSITION_ENTER)
                        .build()
                },
            )
            .build()
        runCatching { geofencing.addGeofences(request, pendingIntent).await() }
    }

    /** 로그아웃: 지오펜스와 출발 확인 작업, 보낸 출발 알림 기록을 지운다. 업로드 작업은 건드리지 않는다. */
    suspend fun clear() {
        runCatching { geofencing.removeGeofences(pendingIntent).await() }
        WorkManager.getInstance(context).cancelUniqueWork(DEPARTURE_WORK)
        context.getSharedPreferences(DEPARTURE_PREFS, Context.MODE_PRIVATE).edit().clear().apply()
    }

    private fun scheduleDepartureChecks() {
        val request = PeriodicWorkRequestBuilder<DepartureWorker>(15, TimeUnit.MINUTES)
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
            .build()
        WorkManager.getInstance(context)
            .enqueueUniquePeriodicWork(DEPARTURE_WORK, ExistingPeriodicWorkPolicy.KEEP, request)
    }

    companion object {
        const val DEPARTURE_WORK = "journey-departure"
        const val DEPARTURE_PREFS = "journey_departure"
    }
}

/** 지오펜스 진입 시 서버 현장 컨텍스트를 받아 주변 후보·숙소 브리핑을 알린다. */
class GeofenceReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val event = GeofencingEvent.fromIntent(intent) ?: return
        if (event.hasError() || event.geofenceTransition != Geofence.GEOFENCE_TRANSITION_ENTER) return
        val location = event.triggeringLocation ?: return
        val ids = event.triggeringGeofences?.map { it.requestId }.orEmpty()
        val pending = goAsync()
        CoroutineScope(SupervisorJob() + Dispatchers.IO).launch {
            try {
                val container = (context.applicationContext as JourneyApplication).container
                val tripId = container.repository.activeTripId() ?: return@launch
                val here = runCatching {
                    container.api.getHereContext(tripId, location.latitude, location.longitude)
                }.getOrNull()
                val briefing = here?.reservationBriefing?.card
                if (briefing != null) {
                    val body = listOfNotNull(
                        briefing.placeNameLocal ?: briefing.address,
                        briefing.bookingRef?.let { "예약 번호 $it" },
                    ).joinToString("\n")
                    Notifier.show(context, Notifier.CHANNEL_NEARBY, briefing.id.hashCode(), briefing.title, body, MainActivity.TAB_NEARBY)
                    return@launch
                }
                val cards = here?.nearbyCards?.map { it.card }
                    ?: container.repository.cachedCards(tripId).filter { it.id in ids }
                cards.firstOrNull()?.let { card ->
                    val body = listOfNotNull(card.subtitle, card.notes, card.placeNameLocal).joinToString("\n")
                    Notifier.show(context, Notifier.CHANNEL_NEARBY, card.id.hashCode(), "근처: ${card.title}", body, MainActivity.TAB_NEARBY)
                }
            } finally {
                pending.finish()
            }
        }
    }
}

/** 15분마다 출발 임박 카드를 확인한다. 같은 카드는 한 번만 알린다. */
class DepartureWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val container = (applicationContext as JourneyApplication).container
        val repo = container.repository
        val tripId = repo.activeTripId() ?: return Result.success()
        val trip = repo.cachedTrip(tripId) ?: return Result.success()
        if (trip.status != TripStatus.ONGOING) return Result.success()
        val card = DepartureWindow.due(repo.cachedCards(tripId), Instant.now()) ?: return Result.success()
        val prefs = applicationContext.getSharedPreferences(LocationGuide.DEPARTURE_PREFS, Context.MODE_PRIVATE)
        // 시각이 바뀐 카드(지연·변경)는 다시 알린다.
        val key = "${card.id}@${card.startAt}"
        if (prefs.getBoolean(key, false)) return Result.success()

        val location = LocationGuide(applicationContext).lastLocation()
        val departure = location?.let {
            runCatching { container.api.getHereContext(tripId, it.latitude, it.longitude).nextDeparture }.getOrNull()
        }
        val leaveAt = TimeText.hourMinute(departure?.leaveAt, card.timezone)
        val start = TimeText.hourMinute(card.startAt, card.timezone)
        val transit = (card.details as? com.seonology.journey.api.poly.CardDetails.Transit)?.value
        val body = listOfNotNull(
            leaveAt?.let { "${it}에 출발" },
            start?.let { "${card.category.let { c -> if (c == CardCategory.TRANSIT) "출발" else "시작" }} $it" },
            transit?.lineName,
            transit?.depPlatform?.let { "승강장 $it" },
        ).joinToString(" · ")
        val posted = Notifier.show(applicationContext, Notifier.CHANNEL_DEPARTURE, card.id.hashCode(), card.title, body, MainActivity.TAB_NEARBY)
        // 알림 권한이 없어 못 올렸으면 기록하지 않고 다음 확인 때 다시 시도한다.
        if (posted) prefs.edit().putBoolean(key, true).apply()
        return Result.success()
    }
}
