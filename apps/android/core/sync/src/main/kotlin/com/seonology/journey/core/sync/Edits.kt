package com.seonology.journey.core.sync

import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.FieldMerge
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.model.Uuid7
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.OffsetDateTime
import java.time.ZoneOffset

/**
 * 2단계 항목의 저장 요청. `SyncEngine.save`에 넘긴다.
 *
 * `fields`에는 서버의 칸 이름(`start_date`, `day_id`)으로 바꿀 값만 넣는다. 값을 비울 때는 `JsonNull`을 넣는다.
 * 만들기는 임시 ID를 쓰며, 전송하면 서버가 발급한 ID로 바뀐다(`SyncEngine.idAliases`).
 */
object Edits {
    fun createTrip(fields: JsonObject, id: String = Uuid7.next()) = LocalChange.Create(
        Entities.TRIP, id, "trips", fields,
        shown = local(id) {
            put("title", "")
            put("countries", JsonArray(listOf(JsonPrimitive("JP"))))
            put("regions", JsonArray(emptyList()))
            put("timezone", DEFAULT_ZONE)
            put("status", TripStatus.PLANNING.value)
            put("live_share_on", false)
            put("tags", JsonArray(emptyList()))
        },
    )

    fun updateTrip(id: String, fields: JsonObject) = LocalChange.Update(Entities.TRIP, id, "trips/$id", fields)
    fun deleteTrip(id: String) = LocalChange.Delete(Entities.TRIP, id, "trips/$id")

    fun updateDay(tripId: String, id: String, fields: JsonObject) = LocalChange.Update(Entities.TRIP_DAY, id, "trips/$tripId/days/$id", fields)

    /** `fields`에는 `category`, `title`, `details`가 있어야 한다. */
    fun createCard(tripId: String, fields: JsonObject, id: String = Uuid7.next()): LocalChange.Create {
        val category = fields.text("category") ?: CardCategory.ETC.value
        return LocalChange.Create(
            Entities.PLAN_CARD, id, "trips/$tripId/cards", fields, parentId = tripId,
            shown = local(id) {
                put("trip_id", tripId)
                put("category", category)
                put("status", if (category == CardCategory.VISIT_CANDIDATE.value) CardStatus.CANDIDATE.value else CardStatus.PLANNED.value)
                put("title", "")
                put("timezone", DEFAULT_ZONE)
                put("all_day", false)
                put("sort_order", 1000)
                put("geofence_radius_m", DEFAULT_RADIUS_M)
                put("calendar_sync_on", true)
                put("alarm_minutes", JsonArray(emptyList()))
                put("details", buildJsonObject { put("category", category) })
            },
        )
    }

    fun updateCard(id: String, fields: JsonObject) = LocalChange.Update(Entities.PLAN_CARD, id, "cards/$id", fields)
    fun deleteCard(id: String) = LocalChange.Delete(Entities.PLAN_CARD, id, "cards/$id")

    /** `fields`에는 `group_name`, `title`이 있어야 한다. */
    fun createChecklist(tripId: String, fields: JsonObject, id: String = Uuid7.next()) = LocalChange.Create(
        Entities.CHECKLIST, id, "trips/$tripId/checklists", fields, parentId = tripId,
        shown = local(id) {
            put("trip_id", tripId)
            put("title", "")
            put("is_checked", false)
            put("sort_order", 1000)
        },
    )

    fun updateChecklist(id: String, fields: JsonObject) = LocalChange.Update(Entities.CHECKLIST, id, "checklists/$id", fields)
    fun deleteChecklist(id: String) = LocalChange.Delete(Entities.CHECKLIST, id, "checklists/$id")

    fun updateMedia(id: String, fields: JsonObject) = LocalChange.Update(Entities.MEDIA, id, "media/$id", fields)
    fun deleteMedia(id: String) = LocalChange.Delete(Entities.MEDIA, id, "media/$id")

    /** [id]는 `UserSettingsRow.id`이다. */
    fun updateSettings(id: String, fields: JsonObject) = LocalChange.Update(Entities.USER_SETTINGS, id, "me/settings", fields)

    /** 서버의 응답이 오기 전까지 화면에 쓸 값. API 모델의 필수 칸을 채워 `payload`를 그대로 읽을 수 있게 한다. */
    private fun local(id: String, defaults: JsonObjectBuilder.() -> Unit): JsonObject {
        val now = OffsetDateTime.now(ZoneOffset.UTC).toString()
        return FieldMerge.overlay(
            buildJsonObject {
                put("id", id)
                put("created_by", "")
                put("updated_by", "")
                put("version", 0)
                put("created_at", now)
                put("updated_at", now)
            },
            buildJsonObject(defaults),
        )
    }
}
