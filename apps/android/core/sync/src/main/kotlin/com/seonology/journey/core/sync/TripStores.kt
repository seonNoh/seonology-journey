package com.seonology.journey.core.sync

import com.seonology.journey.core.database.ChecklistDao
import com.seonology.journey.core.database.ChecklistRow
import com.seonology.journey.core.database.ChecklistTemplateDao
import com.seonology.journey.core.database.ChecklistTemplateRow
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.NotificationDao
import com.seonology.journey.core.database.NotificationRow
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.TripDayRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.database.UserSettingsRow
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.TripStatus
import kotlinx.serialization.json.JsonObject
import javax.inject.Inject

/** 서버의 동기화 종류 이름(`syncer.go`)과 순서. 이름이 다르면 받은 자료가 오류 없이 버려진다. */
object Entities {
    const val TRIP = "trip"
    const val TRIP_DAY = "trip_day"
    const val PLAN_CARD = "plan_card"
    const val CHECKLIST = "checklist"
    const val CHECKLIST_TEMPLATE = "checklist_template"
    const val MEDIA = "media"
    const val USER_SETTINGS = "user_settings"
    const val NOTIFICATION = "notification"
    const val HOUSEHOLD_SETTINGS = "household_settings"
    const val ACCOUNT = "account"
    const val CATEGORY = "category"
    const val MERCHANT = "merchant"
    const val CATEGORY_RULE = "category_rule"
    const val BUDGET = "budget"
    const val TRANSACTION = "transaction"
    const val RECEIPT_SCAN = "receipt_scan"
    const val RECEIPT = "receipt"
    const val PLACE = "place"
    const val PLACE_PROFILE = "place_profile"
    const val VISIT = "visit"
    const val VISIT_DISH = "visit_dish"
    const val WISH_PLACE = "wish_place"
    const val PRIVATE_ZONE = "private_zone"
    const val ALBUM = "album"
    const val TRACK = "track"
}

class TripStore @Inject constructor(private val dao: TripDao) : EntityStore {
    override val entity = Entities.TRIP
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        TripRow(
            id = id,
            title = payload.text("title").orEmpty(),
            status = payload.text("status") ?: TripStatus.PLANNING.value,
            startDate = payload.text("start_date").orEmpty(),
            endDate = payload.text("end_date").orEmpty(),
            timezone = payload.text("timezone") ?: DEFAULT_ZONE,
            payload = payload.toString(),
        ),
    )
}

class TripDayStore @Inject constructor(private val dao: TripDayDao) : EntityStore {
    override val entity = Entities.TRIP_DAY
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        TripDayRow(
            id = id,
            tripId = payload.text("trip_id").orEmpty(),
            dayNumber = payload.int("day_number") ?: 0,
            travelDate = payload.text("travel_date").orEmpty(),
            payload = payload.toString(),
        ),
    )
}

class PlanCardStore @Inject constructor(private val dao: PlanCardDao) : EntityStore {
    override val entity = Entities.PLAN_CARD
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        PlanCardRow(
            id = id,
            tripId = payload.text("trip_id").orEmpty(),
            dayId = payload.text("day_id"),
            category = payload.text("category") ?: CardCategory.ETC.value,
            status = payload.text("status") ?: CardStatus.PLANNED.value,
            title = payload.text("title").orEmpty(),
            startAt = payload.text("start_at"),
            startAtMs = payload.millis("start_at"),
            timezone = payload.text("timezone") ?: DEFAULT_ZONE,
            sortOrder = payload.double("sort_order") ?: 0.0,
            lat = payload.child("geom")?.double("lat"),
            lng = payload.child("geom")?.double("lng"),
            geofenceRadiusM = payload.int("geofence_radius_m") ?: DEFAULT_RADIUS_M,
            bookingRef = payload.text("booking_ref"),
            payload = payload.toString(),
            externalProvider = PlaceZones.coordinateSource(payload.text("coord_source"), payload.text("external_provider")),
        ),
    )
}

class ChecklistStore @Inject constructor(private val dao: ChecklistDao) : EntityStore {
    override val entity = Entities.CHECKLIST
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        ChecklistRow(
            id = id,
            tripId = payload.text("trip_id").orEmpty(),
            groupName = payload.text("group_name").orEmpty(),
            title = payload.text("title").orEmpty(),
            isChecked = payload.flag("is_checked"),
            sortOrder = payload.double("sort_order") ?: 0.0,
            payload = payload.toString(),
        ),
    )
}

class ChecklistTemplateStore @Inject constructor(private val dao: ChecklistTemplateDao) : EntityStore {
    override val entity = Entities.CHECKLIST_TEMPLATE
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) =
        dao.save(ChecklistTemplateRow(id, payload.text("name").orEmpty(), payload.text("season"), payload.toString()))
}

class MediaStore @Inject constructor(private val dao: MediaDao) : EntityStore {
    override val entity = Entities.MEDIA
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) {
        // 휴지통에 있는 사진은 온라인 목록(`GET /media?deleted=true`)으로만 본다. 되살리면 서버가 다시 보낸다.
        if (payload.text("deleted_at") != null) dao.delete(id) else dao.save(row(id, payload))
    }

    private fun row(id: String, payload: JsonObject) = payload.child("geom").let { geom ->
        MediaRow(
            id = id,
            tripId = payload.text("trip_id"),
            dayId = payload.text("day_id"),
            cardId = payload.text("card_id"),
            mediaType = payload.text("media_type") ?: "photo",
            takenAtMs = payload.millis("taken_at") ?: payload.millis("created_at") ?: 0,
            isFavorite = payload.flag("is_favorite"),
            burstGroupId = payload.text("burst_group_id"),
            isGroupPrimary = payload.flag("is_group_primary"),
            scene = payload.text("ai_scene"),
            payload = payload.toString(),
            durationMs = payload.long("duration_ms"),
            originalState = payload.text("original_state"),
            processingStatus = payload.text("processing_status"),
            lat = geom?.double("lat"),
            lng = geom?.double("lng"),
        )
    }
}

/** 설정의 JSON에는 번호가 없다. 변경 목록의 `id`(사용자 식별자)를 그대로 쓴다. */
class UserSettingsStore @Inject constructor(private val dao: UserSettingsDao) : EntityStore {
    override val entity = Entities.USER_SETTINGS
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) =
        dao.save(UserSettingsRow(id, payload.text("locale") ?: "ko", payload.text("theme") ?: "system", payload.toString()))
}

class NotificationStore @Inject constructor(private val dao: NotificationDao) : EntityStore {
    override val entity = Entities.NOTIFICATION
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) =
        dao.save(NotificationRow(id, payload.text("kind").orEmpty(), payload.millis("created_at") ?: 0, payload.millis("read_at"), payload.toString()))
}

internal const val DEFAULT_ZONE = "Asia/Tokyo"
internal const val DEFAULT_RADIUS_M = 350
