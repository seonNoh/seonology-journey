package com.seonology.journey.core.sync

import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.model.VisitState
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 장소, 방문, 메뉴, 찜, 기록 제외 구역의 저장 요청. `SyncEngine.save`에 넘긴다.
 *
 * `fields`에는 서버의 칸 이름으로 바꿀 값만 넣는다. 값을 비울 때는 `JsonNull`을 넣는다(`:core:network`의 `patchBody`).
 * 만들기 요청의 본문에 `id`가 들어가고 서버는 그 번호를 그대로 쓴다. 이미 있는 방문이나 찜과 합쳐지면 그 번호로 바뀐다.
 */
object PlaceEdits {
    /**
     * 장소 저장. [fields]에는 `name`(문자열), `category`, `geom`, `country_code`가 있어야 한다.
     * 추천이나 후보의 `catalog_id`를 넣으면 그 장소를 쓰고, 응답의 번호로 바뀐다. Google에서 받은 이름과 좌표는 사람이 확인하기 전에 넣지 않는다.
     */
    fun createPlace(fields: JsonObject, id: String = Uuid7.next()) = LedgerEdits.create(Entities.PLACE, id, "places", fields) {
        put("source", "user")
        put("tags", JsonArray(emptyList()))
        put("hidden", false)
        put("visit_count", 0)
        put("again_by", JsonArray(emptyList()))
        put("wished", false)
    }

    /** 별칭, 메모, 태그, 음식 종류(`cuisine`), 대표 사진(`cover_media_id`), 숨김. 서버는 이 여섯 칸만 고칠 수 있다. */
    fun updateProfile(placeId: String, fields: JsonObject) = LocalChange.Update(Entities.PLACE_PROFILE, placeId, "places/$placeId", fields)

    /**
     * 방문 기록. [fields]에는 `source`, `arrived_at`(시간대 포함), `timezone`이 있어야 한다.
     * 사람이 적은 방문은 `state`에 `confirmed`를, 머문 신호처럼 확인이 필요한 방문은 `suggested`를 넣는다.
     */
    fun createVisit(fields: JsonObject, id: String = Uuid7.next()) = LedgerEdits.create(Entities.VISIT, id, "visits", fields) {
        put("place_name", "")
        put("state", VisitState.CONFIRMED.value)
        for (list in listOf("visitors", "candidates", "ratings", "dishes")) put(list, JsonArray(emptyList()))
        put("media_count", 0)
    }

    fun updateVisit(id: String, fields: JsonObject) = LocalChange.Update(Entities.VISIT, id, "visits/$id", fields)

    /** 확인함에서 방문을 확정한다. 다른 장소를 골랐으면 [placeId]에 넣는다. */
    fun confirmVisit(id: String, placeId: String? = null) = updateVisit(
        id,
        buildJsonObject {
            put("state", VisitState.CONFIRMED.value)
            placeId?.let { put("place_id", it) }
        },
    )

    /** 방문이 아님 */
    fun rejectVisit(id: String) = updateVisit(id, buildJsonObject { put("state", VisitState.REJECTED.value) })

    fun deleteVisit(id: String) = LocalChange.Delete(Entities.VISIT, id, "visits/$id")

    /** 내 평가. [stars]는 1~5, [again]은 또 가고 싶음 1, 보통 0, 그만 -1이다. 세 값을 통째로 바꾸며 null은 비운다. */
    fun rateVisit(id: String, stars: Int?, again: Int?, comment: String? = null): LocalChange.Action {
        val rating = JsonObject(mapOf("stars" to JsonPrimitive(stars), "again" to JsonPrimitive(again), "comment" to JsonPrimitive(comment)))
        return LocalChange.Action(Entities.VISIT, id, "visits/$id", "rating", rating, shown = JsonObject(mapOf(VisitStore.MY_RATING to rating)), method = "PUT")
    }

    /** 먹은 메뉴. [fields]에는 `name`이 있어야 한다. 평가는 이어서 [rateDish]로 보낸다. */
    fun addDish(visitId: String, fields: JsonObject, id: String = Uuid7.next()): LocalChange.Create {
        val create = LedgerEdits.create(Entities.VISIT_DISH, id, "visits/$visitId/dishes", fields) {
            put("visit_id", visitId)
            put("liked_by", JsonArray(emptyList()))
            put("disliked_by", JsonArray(emptyList()))
        }
        return create.copy(parentId = visitId)
    }

    fun updateDish(id: String, fields: JsonObject) = LocalChange.Update(Entities.VISIT_DISH, id, "dishes/$id", fields)

    /** [liked]가 true이면 좋음, false이면 아쉬움, null이면 평가를 지운다. */
    fun rateDish(id: String, liked: Boolean?): LocalChange.Update {
        val verdict: JsonElement = when (liked) {
            true -> JsonPrimitive(1)
            false -> JsonPrimitive(-1)
            null -> JsonNull
        }
        return updateDish(id, JsonObject(mapOf("verdict" to verdict)))
    }

    fun deleteDish(id: String) = LocalChange.Delete(Entities.VISIT_DISH, id, "dishes/$id")

    /** 찜. [me]는 내 사용자 식별자(`UserSettingsRow.id`)이며 응답이 오기 전까지 찜한 사람으로 보인다. */
    fun createWish(placeId: String, me: String?, fields: JsonObject = JsonObject(emptyMap()), id: String = Uuid7.next()) =
        LedgerEdits.create(Entities.WISH_PLACE, id, "wishes", JsonObject(fields + ("place_id" to JsonPrimitive(placeId)))) {
            put("added_by", me.orEmpty())
            put("liked_by", JsonArray(listOfNotNull(me).map { JsonPrimitive(it) }))
            put("tags", JsonArray(emptyList()))
            put("notify_nearby", true)
        }

    /** `trip_id`, `reason`, `tags`, `notify_nearby`를 고친다. */
    fun updateWish(id: String, fields: JsonObject) = LocalChange.Update(Entities.WISH_PLACE, id, "wishes/$id", fields)

    /** 상대가 찜한 곳에 내 찜을 더하거나 뺀다. */
    fun likeWish(id: String, liked: Boolean) = updateWish(id, buildJsonObject { put("liked", liked) })

    fun archiveWish(id: String, archived: Boolean = true) = updateWish(id, buildJsonObject { put("archived", archived) })
    fun deleteWish(id: String) = LocalChange.Delete(Entities.WISH_PLACE, id, "wishes/$id")

    /** 기록 제외 구역. [radiusM]은 50~2,000m이다. */
    fun createZone(label: String, lat: Double, lng: Double, radiusM: Int = DEFAULT_ZONE_RADIUS_M, id: String = Uuid7.next()) = LedgerEdits.create(
        Entities.PRIVATE_ZONE, id, "private-zones",
        buildJsonObject {
            put("label", label)
            put("geom", buildJsonObject { put("lat", lat); put("lng", lng) })
            put("radius_m", radiusM)
        },
    ) {}

    fun deleteZone(id: String) = LocalChange.Delete(Entities.PRIVATE_ZONE, id, "private-zones/$id")
}
