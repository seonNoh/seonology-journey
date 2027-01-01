package com.seonology.journey.core.sync

import com.seonology.journey.core.database.PlaceDao
import com.seonology.journey.core.database.PlaceProfileDao
import com.seonology.journey.core.database.PlaceProfileRow
import com.seonology.journey.core.database.PlaceRow
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.database.PrivateZoneRow
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.database.VisitDishDao
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.database.WishPlaceDao
import com.seonology.journey.core.database.WishPlaceRow
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.PlaceText
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.core.model.VisitState
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.ZoneOffset
import javax.inject.Inject

/*
 * 4단계의 항목. 요청과 응답의 칸이 다른 항목은 `put`에서 요청의 칸을 응답의 칸에 반영하고 지운다.
 * 저장된 JSON은 항상 서버의 응답과 같은 형식이라 화면이 API 모델로 바로 읽는다.
 */

/** 장소. 이름은 요청에서 문자열이고 응답에서 `{original, ko, ja}`이다. 별칭과 메모는 [PlaceProfileStore]가 맡는다. */
class PlaceStore @Inject constructor(private val dao: PlaceDao) : EntityStore {
    override val entity = Entities.PLACE
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) {
        val typed = (payload["name"] as? JsonPrimitive)?.takeIf { it !is JsonNull }
        val full = if (typed == null) payload else payload.with("name" to JsonObject(mapOf("original" to typed)))
        val name = full.child("name")
        val names = listOfNotNull(name?.text("original"), name?.text("ko"), name?.text("ja"))
        dao.save(
            PlaceRow(
                id = id,
                source = full.text("source") ?: "user",
                name = names.firstOrNull().orEmpty(),
                nameKo = name?.text("ko"),
                nameJa = name?.text("ja"),
                searchText = names.map(PlaceText::searchable).filter { it.isNotEmpty() }.distinct().joinToString("\n"),
                category = full.text("category") ?: PlaceCategory.OTHER.value,
                countryCode = full.text("country_code") ?: "OTHER",
                areaCode = full.text("area_code"),
                lat = full.child("geom")?.double("lat") ?: 0.0,
                lng = full.child("geom")?.double("lng") ?: 0.0,
                openingHours = full.text("opening_hours"),
                googlePlaceId = full.text("google_place_id"),
                payload = full.toString(),
            ),
        )
    }

    /**
     * 추천이나 검색의 응답에 든 장소를 저장한다. 찜하거나 방문을 기록한 직후에는 `place`의 변경이 아직 오지 않아 이름을 보여 줄 수 없다.
     * 이미 더 새로운 버전이 있으면 건너뛴다.
     */
    suspend fun remember(place: JsonObject) {
        val id = place.text("id") ?: return
        val version = get(id)?.version()
        if (version == null || version <= (place.version() ?: 0)) put(id, JsonObject(place - "distance_m"))
    }
}

/**
 * 장소의 별칭과 메모. 번호는 장소의 번호와 같다.
 * 동기화에서는 `{place_id, …, version}`이, 수정의 응답에서는 장소 전체(`SavedPlace`)가 온다.
 */
class PlaceProfileStore @Inject constructor(private val dao: PlaceProfileDao) : EntityStore {
    override val entity = Entities.PLACE_PROFILE

    /** 메모를 적은 적이 없는 장소는 행이 없다. 빈 값을 돌려주어 첫 저장이 버려지지 않게 한다. 버전이 없으므로 요청에도 붙지 않는다. */
    override suspend fun get(id: String): JsonObject = dao.find(id)?.let { parse(it.payload) }
        ?: JsonObject(
            FIELDS.associateWith<String, JsonElement> { JsonNull } +
                mapOf("place_id" to JsonPrimitive(id), "tags" to JsonArray(emptyList()), "hidden" to JsonPrimitive(false)),
        )

    override suspend fun delete(id: String) = dao.delete(id)

    override suspend fun put(id: String, payload: JsonObject) {
        // 장소의 응답에는 대표 사진의 번호가 없다. 저장된 번호를 유지한다.
        val full = if (COVER in payload) payload else payload.with(COVER to (dao.find(id)?.let { parse(it.payload)[COVER] } ?: JsonNull))
        dao.save(PlaceProfileRow(id, full.text("alias"), full.text("memo"), full.flag("hidden"), full.toString()))
    }

    /** 장소의 응답에서는 메모의 칸과 `profile_version`만 꺼낸다. 그 응답의 `version`은 장소의 버전이다. */
    override fun normalize(payload: JsonObject): JsonObject {
        if ("place_id" in payload) return payload
        return JsonObject(
            payload.filterKeys { it in FIELDS } +
                mapOf("place_id" to (payload["id"] ?: JsonNull), "version" to (payload["profile_version"] ?: JsonNull)),
        )
    }

    private companion object {
        const val COVER = "cover_media_id"
        val FIELDS = setOf("alias", "memo", "tags", "cuisine", COVER, "hidden")
    }
}

/**
 * 방문. 시각을 고치면 현지 날짜를, 장소를 바꾸면 장소의 이름을 다시 구한다. 이름이 어느 장소의 것인지는 [NAMED]에 적어 둔다.
 * 내 별점(`PlaceEdits.rateVisit`)은 [MY_RATING]으로 받아 `ratings`에서 내 것만 바꾼다.
 */
class VisitStore @Inject constructor(
    private val dao: VisitDao,
    private val places: PlaceDao,
    private val settings: UserSettingsDao,
) : EntityStore {
    override val entity = Entities.VISIT
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)

    override suspend fun put(id: String, payload: JsonObject) {
        val full = rated(named(dated(payload)))
        dao.save(
            VisitRow(
                id = id,
                placeId = full.text("place_id"),
                placeName = full.text("place_name").orEmpty(),
                tripId = full.text("trip_id"),
                cardId = full.text("card_id"),
                state = full.text("state") ?: VisitState.CONFIRMED.value,
                source = full.text("source") ?: VisitSource.MANUAL.value,
                arrivedAtMs = full.millis("arrived_at") ?: 0,
                visitedOn = full.text("visited_on").orEmpty(),
                areaCode = full.text("area_code"),
                lat = full.child("geom")?.double("lat"),
                lng = full.child("geom")?.double("lng"),
                spentMinorJpy = full.long("spent_minor_jpy"),
                payload = full.toString(),
            ),
        )
    }

    override fun normalize(payload: JsonObject) = payload.with(NAMED to (payload["place_id"] ?: JsonNull))

    override fun baseKeys(fields: Set<String>): Set<String> = buildSet {
        addAll(fields - MY_RATING)
        if ("arrived_at" in fields) add("visited_on")
        if ("place_id" in fields) addAll(listOf("place_name", NAMED))
        if (MY_RATING in fields) add("ratings")
    }

    private fun dated(payload: JsonObject): JsonObject {
        val date = runCatching { OffsetDateTime.parse(payload.text("arrived_at")).atZoneSameInstant(ZoneId.of(payload.text("timezone"))).toLocalDate() }
        return date.getOrNull()?.let { payload.with("visited_on" to JsonPrimitive("$it")) } ?: payload
    }

    private suspend fun named(payload: JsonObject): JsonObject {
        val placeId = payload.text("place_id") ?: return payload
        val known = if (NAMED in payload) payload.text(NAMED) == placeId else !payload.text("place_name").isNullOrEmpty()
        if (known) return payload
        val name = places.find(placeId)?.name ?: return payload // 장소가 오기 전이면 서버의 응답에서 채워진다
        return payload.with("place_name" to JsonPrimitive(name), NAMED to JsonPrimitive(placeId))
    }

    private suspend fun rated(payload: JsonObject): JsonObject {
        val rating = payload.child(MY_RATING)
        val me = if (rating == null) null else settings.me()
        val rest = JsonObject(payload - MY_RATING)
        if (rating == null || me == null) return rest
        val others = rest.children("ratings").filter { it.text("user_sub") != me }
        return rest.with("ratings" to JsonArray(others + rating.with("user_sub" to JsonPrimitive(me))))
    }

    internal companion object {
        const val MY_RATING = "my_rating"
        const val NAMED = "named_for"
    }
}

/** 먹은 메뉴. 요청은 내 평가를 `verdict`(1 좋음, -1 아쉬움)로, 응답은 두 사람의 `liked_by`와 `disliked_by`로 적는다. */
class VisitDishStore @Inject constructor(private val dao: VisitDishDao, private val settings: UserSettingsDao) : EntityStore {
    override val entity = Entities.VISIT_DISH
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)

    override suspend fun put(id: String, payload: JsonObject) {
        val full = judged(payload)
        dao.save(
            VisitDishRow(
                id = id,
                visitId = full.text("visit_id").orEmpty(),
                name = full.text("name").orEmpty(),
                nameKo = full.text("name_ko"),
                priceMinor = full.child("price")?.long("minor"),
                currency = full.child("price")?.text("currency"),
                payload = full.toString(),
            ),
        )
    }

    private suspend fun judged(payload: JsonObject): JsonObject {
        if (VERDICT !in payload) return payload
        val rest = JsonObject(payload - VERDICT)
        val me = settings.me() ?: return rest
        val verdict = payload.int(VERDICT) ?: 0
        return rest.with("liked_by" to rest.people("liked_by", me, verdict > 0), "disliked_by" to rest.people("disliked_by", me, verdict < 0))
    }

    override fun baseKeys(fields: Set<String>): Set<String> = if (VERDICT in fields) fields - VERDICT + setOf("liked_by", "disliked_by") else fields

    /** 메뉴를 추가하는 요청에는 평가와 한마디가 없다. */
    override fun fitsCreate(fields: Set<String>) = VERDICT !in fields && "comment" !in fields

    private companion object {
        const val VERDICT = "verdict"
    }
}

/** 찜. 요청은 `liked`와 `archived`를, 응답은 찜한 사람(`liked_by`)과 보관한 시각(`archived_at`)을 쓴다. */
class WishPlaceStore @Inject constructor(private val dao: WishPlaceDao, private val settings: UserSettingsDao) : EntityStore {
    override val entity = Entities.WISH_PLACE
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)

    override suspend fun put(id: String, payload: JsonObject) {
        val full = archived(liked(payload))
        dao.save(
            WishPlaceRow(
                id = id,
                placeId = full.text("place_id").orEmpty(),
                tripId = full.text("trip_id"),
                notifyNearby = full.flag("notify_nearby"),
                archived = full.flag(ARCHIVED),
                createdAtMs = full.millis("created_at") ?: 0,
                payload = full.toString(),
            ),
        )
    }

    /** `archived`는 상대의 값과 비교해야 하므로 시각에서 구해 둔다. `liked`는 나만 고치므로 비교하지 않는다. */
    override fun normalize(payload: JsonObject) = payload.with(ARCHIVED to JsonPrimitive(payload.text("archived_at") != null))

    private suspend fun liked(payload: JsonObject): JsonObject {
        if (LIKED !in payload) return payload
        val rest = JsonObject(payload - LIKED)
        val me = settings.me() ?: return rest
        return rest.with("liked_by" to rest.people("liked_by", me, payload.flag(LIKED)))
    }

    private fun archived(payload: JsonObject): JsonObject {
        val archived = if (ARCHIVED in payload) payload.flag(ARCHIVED) else payload.text("archived_at") != null
        val at = if (archived) payload.text("archived_at") ?: OffsetDateTime.now(ZoneOffset.UTC).toString() else null
        return payload.with(ARCHIVED to JsonPrimitive(archived), "archived_at" to JsonPrimitive(at))
    }

    override fun baseKeys(fields: Set<String>): Set<String> = buildSet {
        addAll(fields - LIKED)
        if (LIKED in fields) add("liked_by")
        if (ARCHIVED in fields) add("archived_at")
    }

    /** 찜을 추가하는 요청에는 세 칸이 없다. */
    override fun fitsCreate(fields: Set<String>) = fields.none { it == LIKED || it == ARCHIVED || it == "notify_nearby" }

    private companion object {
        const val LIKED = "liked"
        const val ARCHIVED = "archived"
    }
}

/** 내 기록 제외 구역. 서버는 본인의 구역만 보낸다. 고치는 주소가 없어 지우고 다시 만든다. */
class PrivateZoneStore @Inject constructor(private val dao: PrivateZoneDao) : EntityStore {
    override val entity = Entities.PRIVATE_ZONE
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        PrivateZoneRow(
            id = id,
            label = payload.text("label").orEmpty(),
            lat = payload.child("geom")?.double("lat") ?: 0.0,
            lng = payload.child("geom")?.double("lng") ?: 0.0,
            radiusM = payload.int("radius_m") ?: DEFAULT_ZONE_RADIUS_M,
            payload = payload.toString(),
        ),
    )
}

/** 내 사용자 식별자. 설정을 받기 전에는 null이다. */
private suspend fun UserSettingsDao.me(): String? = observe().first()?.id

private fun JsonObject.with(vararg fields: Pair<String, JsonElement>) = JsonObject(this + fields)

/** [key]의 사람 목록에 [me]를 넣거나 뺀다. */
private fun JsonObject.people(key: String, me: String, present: Boolean): JsonArray {
    val others = (this[key] as? JsonArray).orEmpty().filter { (it as? JsonPrimitive)?.contentOrNull != me }
    return JsonArray(if (present) others + JsonPrimitive(me) else others)
}

internal const val DEFAULT_ZONE_RADIUS_M = 200
