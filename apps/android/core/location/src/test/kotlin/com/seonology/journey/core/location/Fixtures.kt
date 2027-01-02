package com.seonology.journey.core.location

import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.GeofenceItem
import com.seonology.journey.api.model.GeofencePlan
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.SyncState
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.GeofenceTarget
import com.seonology.journey.core.notify.Notifier
import com.seonology.journey.core.notify.NotifyPreferencesSource
import com.seonology.journey.core.sync.PlaceStore
import com.seonology.journey.core.sync.PlanCardStore
import com.seonology.journey.core.sync.PrivateZoneStore
import com.seonology.journey.core.sync.TripDayStore
import com.seonology.journey.core.sync.TripStore
import com.seonology.journey.core.sync.UserSettingsStore
import com.seonology.journey.core.sync.VisitDishStore
import com.seonology.journey.core.sync.VisitStore
import com.seonology.journey.core.sync.WishPlaceStore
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
    val daily = Daily()
    val fences = SignaledFences(db.geofenceItems(), db.privateZones())

    /** 여행지는 1월 10일 10시 */
    var now: Instant = Instant.parse("2027-01-10T01:00:00Z")
    var here: GeoPoint? = GeoPoint(35.0, 135.0)
    var located = 0

    /** 서버가 고른 목록. null이면 서버에 연결되지 않은 것이다. */
    var served: List<GeofenceItem>? = emptyList()
    val requested = mutableListOf<GeoPoint>()

    fun guide() = LocationGuide(
        context, ongoing,
        GuideRooms(db.sync(), db.tripDays(), db.planCards(), db.places(), db.wishPlaces(), db.privateZones(), db.geofenceItems()),
        preferences, access,
        {
            located++
            here
        },
        {
            requested += it
            served?.let { items -> GeofencePlan(items, 5_000, "2027-01-11T00:00:00+09:00") }
        },
        geofences, checks, daily, { now },
    )

    /** 한 번이라도 동기화를 마친 상태. 로그아웃하면 사라진다. */
    suspend fun signIn() = db.sync().saveState(SyncState(cursor = "1", generation = 1, complete = true, entities = ""))

    /** 이미 등록되어 있는 구역. 등록 과정을 거치지 않고 수신기가 읽을 목록에 바로 넣는다. */
    suspend fun fence(kind: GeofenceKind, ref: String, name: String = ref, lat: Double = 35.0, dwell: Int? = null): String {
        val target = GeofenceTarget(kind, ref, name, lat, 135.0, dwell)
        db.geofenceItems().insert(listOf(target.row(Long.MAX_VALUE)))
        return target.requestId
    }

    suspend fun place(id: String, category: String = "restaurant", hours: String? = null) = PlaceStore(db.places()).put(
        id,
        json(
            """{"source":"overture","name":{"original":"$id","ko":null,"ja":null},"category":"$category","country_code":"JP","geom":{"lat":35.0,"lng":135.0},
            "opening_hours":${hours?.let { "\"$it\"" }},"version":1}""",
        ),
    )

    suspend fun wish(placeId: String, notify: Boolean = true) = WishPlaceStore(db.wishPlaces(), db.userSettings()).put(
        "wish-$placeId", json("""{"place_id":"$placeId","notify_nearby":$notify,"archived_at":null,"created_at":"2027-01-01T00:00:00Z","version":1}"""),
    )

    suspend fun visit(id: String, placeId: String, on: String = "2026-11-03", state: String = "confirmed") =
        VisitStore(db.visits(), db.places(), db.userSettings()).put(
            id,
            json(
                """{"place_id":"$placeId","place_name":"$placeId","state":"$state","source":"manual","arrived_at":"${on}T12:00:00+09:00","timezone":"Asia/Tokyo",
                "visited_on":"$on","version":1}""",
            ),
        )

    suspend fun dish(id: String, visitId: String, name: String, yen: Int?) = VisitDishStore(db.visitDishes(), db.userSettings()).put(
        id, json("""{"visit_id":"$visitId","name":"$name","price":${yen?.let { """{"minor":$it,"currency":"JPY"}""" }},"version":1}"""),
    )

    suspend fun zone(lat: Double = 35.0, radiusM: Int = 200) =
        PrivateZoneStore(db.privateZones()).put("zone-$lat", json("""{"label":"집","geom":{"lat":$lat,"lng":135.0},"radius_m":$radiusM,"version":1}"""))

    private fun json(text: String) = Json.parseToJsonElement(text).jsonObject

    suspend fun trip(status: String = "ongoing", share: Boolean = true) {
        signIn()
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

    suspend fun settings(notify: String = "{}", from: String? = null, to: String? = null, track: String = "off") = UserSettingsStore(db.userSettings()).put(
        "me",
        json(
            """{"locale":"ko","theme":"system","hide_amounts":false,"ledger_lock":false,"notify":$notify,"capture_packages":[],"nearby_enabled":false,
            "track_mode":"$track","version":1,"quiet_from":${from?.let { "\"$it\"" }},"quiet_to":${to?.let { "\"$it\"" }}}""",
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

    class Daily : DailyRefresh {
        var running = false
        override fun start() {
            running = true
        }

        override fun stop() {
            running = false
        }
    }

    companion object {
        fun item(kind: GeofenceItem.Kind, ref: String, lat: Double = 35.0, dwell: Int? = null) = GeofenceItem(
            id = "${kind.value}:$ref:x", kind = kind, refId = ref, name = ref, geom = Coordinates(lat, 135.0), radiusM = 150,
            transition = if (kind == GeofenceItem.Kind.ROAD_STATION) GeofenceItem.Transition.DWELL else GeofenceItem.Transition.ENTER, dwellMinutes = dwell,
        )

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
