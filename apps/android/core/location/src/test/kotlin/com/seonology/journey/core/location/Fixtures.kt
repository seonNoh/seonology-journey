package com.seonology.journey.core.location

import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.model.GeofenceTarget
import com.seonology.journey.core.notify.Notifier
import com.seonology.journey.core.notify.NotifyPreferencesSource
import com.seonology.journey.core.sync.PlanCardStore
import com.seonology.journey.core.sync.TripDayStore
import com.seonology.journey.core.sync.TripStore
import com.seonology.journey.core.sync.UserSettingsStore
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import java.time.Instant

/** 진행 중인 여행 하나를 실제 Room에 넣고 시작한다. 이름과 좌표는 지어낸 값이다. */
internal class Fixtures {
    val context: Context = RuntimeEnvironment.getApplication()
    val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    val preferences = NotifyPreferencesSource(db.userSettings())
    val ongoing = OngoingTrip(db.trips())
    val notifier = Notifier(context, preferences)
    val access = Access()
    val geofences = Geofences()
    val checks = Checks()

    /** 여행지는 1월 10일 10시 */
    var now: Instant = Instant.parse("2027-01-10T01:00:00Z")
    var here: GeoPoint? = null
    var located = 0

    fun guide() = LocationGuide(
        context, ongoing, db.tripDays(), db.planCards(), preferences, access,
        {
            located++
            here
        },
        geofences, checks, { now },
    )

    private fun json(text: String) = Json.parseToJsonElement(text).jsonObject

    suspend fun trip(status: String = "ongoing", share: Boolean = true) {
        TripStore(db.trips()).put(TRIP, json(tripJson(status, share)))
        TripDayStore(db.tripDays()).put("day-1", json("""{"trip_id":"$TRIP","day_number":1,"travel_date":"2027-01-10"}"""))
        TripDayStore(db.tripDays()).put("day-2", json("""{"trip_id":"$TRIP","day_number":2,"travel_date":"2027-01-11"}"""))
    }

    suspend fun card(
        id: String,
        category: String = "visit_candidate",
        day: String? = null,
        status: String = "planned",
        lat: Double = 35.0,
        more: String = "",
        start: String? = null,
    ) =
        PlanCardStore(db.planCards()).put(id, json(cardJson(id, category, day, status, lat, more, start)))

    suspend fun settings(notify: String = "{}", from: String? = null, to: String? = null) = UserSettingsStore(db.userSettings()).put(
        "me",
        json(
            """{"locale":"ko","theme":"system","hide_amounts":false,"ledger_lock":false,"notify":$notify,"capture_packages":[],"nearby_enabled":false,
            "track_mode":"off","version":1,"quiet_from":${from?.let { "\"$it\"" }},"quiet_to":${to?.let { "\"$it\"" }}}""",
        ),
    )

    fun notifications(): List<Notification> = shadowOf(context.getSystemService(NotificationManager::class.java)).allNotifications
    fun allowNotifications(on: Boolean) = shadowOf(context.getSystemService(NotificationManager::class.java)).setNotificationsEnabled(on)

    class Access(override var fine: Boolean = true, override var background: Boolean = true) : LocationAccess

    /** 시스템에 등록된 지오펜스. [reboot]은 휴대폰을 껐다 켠 것과 같다. */
    class Geofences : GeofenceRegistrar {
        var active = emptyList<GeofenceTarget>()
        var registrations = 0
        var broken = false

        override suspend fun replace(targets: List<GeofenceTarget>): Boolean {
            active = if (broken) emptyList() else targets
            if (!broken) registrations++
            return !broken
        }

        override suspend fun clear() {
            active = emptyList()
        }

        fun reboot() {
            active = emptyList()
        }
    }

    class Checks : DepartureChecks {
        var running = false
        override fun start() {
            running = true
        }

        override fun stop() {
            running = false
        }
    }

    companion object {
        const val TRIP = "trip-1"

        fun tripJson(status: String = "ongoing", share: Boolean = true) =
            """{"id":"$TRIP","title":"겨울 여행","countries":["JP"],"regions":[],"start_date":"2027-01-10","end_date":"2027-01-11","timezone":"Asia/Tokyo",
            "status":"$status","live_share_on":$share,"tags":[],"created_by":"","updated_by":"","version":1,
            "created_at":"2027-01-01T00:00:00Z","updated_at":"2027-01-01T00:00:00Z"}"""

        fun cardJson(id: String, category: String, day: String? = null, status: String = "planned", lat: Double = 35.0, more: String = "", start: String? = null) =
            """{"id":"$id","trip_id":"$TRIP","day_id":${day?.let { "\"$it\"" }},"category":"$category","status":"$status","title":"$id","timezone":"Asia/Tokyo",
            "all_day":false,"sort_order":1000,"geofence_radius_m":350,"calendar_sync_on":true,"alarm_minutes":[],"details":{"category":"$category"${DETAILS[category].orEmpty()}},
            "geom":{"lat":$lat,"lng":135.0},"start_at":${start?.let { "\"$it\"" }},"created_by":"","updated_by":"","version":1,
            "created_at":"2027-01-01T00:00:00Z","updated_at":"2027-01-01T00:00:00Z"$more}"""

        private val DETAILS = mapOf("transit" to ""","line_name":"공항선","dep_platform":"3"""")
    }
}
