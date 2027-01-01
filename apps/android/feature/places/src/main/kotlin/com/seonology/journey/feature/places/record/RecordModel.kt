package com.seonology.journey.feature.places.record

import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.sync.LocalChange
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit

/** 저장할 곳. 장소 기록은 다녀온 곳, 공유받은 장소는 찜한 곳이 기본이다. */
enum class RecordAs { VISIT, WISH }

enum class RecordProblem {
    OFFLINE,

    /** 서버에 장소 기능이 아직 없다. */
    UNSUPPORTED,
    FAILED,
    ;

    companion object {
        fun of(error: Throwable): RecordProblem = when (ApiFailure.from(error)) {
            ApiFailure.Offline -> OFFLINE
            ApiFailure.Http(501) -> UNSUPPORTED
            else -> FAILED
        }
    }
}

/** 저장하려고 고른 장소 */
sealed interface RecordTarget {
    /** 장소 자료에 있는 곳. [candidate]는 검색에서 골랐을 때의 후보이다. */
    data class Known(val placeId: String, val name: LocalizedName, val address: String? = null, val candidate: PlaceCandidate? = null) : RecordTarget

    /**
     * 직접 등록하는 곳. [name]은 사람이 적은 이름, [pin]은 사람이 지도에 놓은 위치이다.
     * [google]의 이름과 좌표는 화면에만 표시한다. 저장할 수 있는 Google의 값은 장소 번호뿐이다.
     */
    data class Draft(val name: String = "", val google: PlaceCandidate? = null, val pin: Coordinates? = null, val category: PlaceCategory = PlaceCategory.OTHER) : RecordTarget {
        val ready: Boolean get() = name.isNotBlank() && pin != null
    }
}

/** 저장한 결과. [undo]가 null이면 전부터 찜한 곳이라 되돌릴 것이 없다. */
data class RecordDone(val kind: RecordAs, val name: LocalizedName, val visitId: String? = null, val undo: LocalChange? = null)

internal data class RecordState(
    /** 공유받은 글. 찾지 못해도 남겨 두고 다시 찾거나 직접 등록할 때 본다. */
    val shared: String? = null,
    val query: String = "",
    val kind: RecordAs = RecordAs.VISIT,
    /** 다녀왔거나 찜한 곳에서 찾은 결과 */
    val saved: List<PlaceSummary> = emptyList(),
    /** 서버가 찾은 후보. 아직 찾지 않았으면 null이다. */
    val found: List<PlaceCandidate>? = null,
    val finding: Boolean = false,
    val problem: RecordProblem? = null,
    val target: RecordTarget? = null,
    /** 고른 장소의 지난 방문 */
    val last: LastVisit? = null,
    val saving: Boolean = false,
    val done: RecordDone? = null,
) {
    val savable: Boolean get() = !saving && done == null && when (target) {
        is RecordTarget.Known -> true
        is RecordTarget.Draft -> target.ready
        null -> false
    }
}

internal object RecordModel {
    const val CANDIDATES = 3
    const val NAME_LIMIT = 200

    fun known(row: PlaceSummary) = RecordTarget.Known(row.place.id, LocalizedName(row.place.name, row.place.nameKo, row.place.nameJa))

    /** 장소 자료에 없고 Google에만 있는 후보는 이름과 핀을 확인해야 저장할 수 있다. 미리 채우는 이름은 공유받은 글에서 나온 것만 쓴다. */
    fun target(candidate: PlaceCandidate): RecordTarget = candidate.catalogId?.let { RecordTarget.Known(it, candidate.name, candidate.address, candidate) }
        ?: RecordTarget.Draft(candidate.sourceText.orEmpty().trim().take(NAME_LIMIT), candidate, category = candidate.category ?: PlaceCategory.OTHER)

    /**
     * 장소의 변경이 서버에서 오기 전까지 이름을 보여 줄 값. 버전이 0이므로 서버가 보낸 장소로 바뀐다.
     * 후보에는 자료의 출처가 없다. [SavedPlace.Source.OVERTURE]는 자리를 채우는 값이고 출처 문구(`attribution`)는 비워 둔다.
     */
    fun provisional(candidate: PlaceCandidate): SavedPlace? {
        val id = candidate.catalogId ?: return null
        val geom = candidate.geom ?: return null
        return SavedPlace(
            id = id, source = SavedPlace.Source.OVERTURE, name = candidate.name, category = candidate.category ?: PlaceCategory.OTHER, countryCode = country(geom), geom = geom,
            tags = emptyList(), hidden = false, visitCount = 0, againBy = emptyList(), wished = false, version = 0, address = candidate.address,
        )
    }

    /** `places`의 본문. Google의 이름, 주소, 좌표는 넣지 않는다. */
    fun place(draft: RecordTarget.Draft): JsonObject {
        val pin = requireNotNull(draft.pin)
        return buildJsonObject {
            put("name", draft.name.trim().take(NAME_LIMIT))
            put("category", draft.category.value)
            put("geom", buildJsonObject { put("lat", pin.lat); put("lng", pin.lng) })
            put("country_code", country(pin).value)
            draft.google?.googlePlaceId?.let { put("google_place_id", it) }
        }
    }

    /** `visits`의 본문. 지금 있는 곳의 시각과 시간대를 쓴다. */
    fun visit(placeId: String, at: OffsetDateTime, zone: ZoneId): JsonObject = buildJsonObject {
        put("place_id", placeId)
        put("source", "manual")
        put("state", "confirmed")
        put("arrived_at", at.truncatedTo(ChronoUnit.SECONDS).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME)) // toString은 0초를 빼서 서버가 읽지 못한다
        put("timezone", zone.id)
    }

    fun wish(sourceUrl: String?): JsonObject = JsonObject(listOfNotNull<Pair<String, JsonElement>>(sourceUrl?.let { "source_url" to JsonPrimitive(it) }).toMap())

    /**
     * 핀이 놓인 나라. 전화번호와 주소를 읽는 방식을 정하는 데만 쓰고, 시·군·구는 서버가 경계 자료로 다시 정한다.
     * 두 나라가 가까운 곳은 대마도와 규슈(34.8도 남쪽, 128.9도 동쪽), 주고쿠(36.8도 남쪽, 130도 동쪽)를 일본으로 나눈다.
     */
    fun country(at: Coordinates): CountryCode {
        val (lat, lng) = at
        val korea = lat in 33.0..38.7 && lng in 124.0..132.0 && !(lat < 34.8 && lng > 128.9) && !(lat < 36.8 && lng > 130.0)
        return when {
            korea -> CountryCode.KR
            lat in 20.0..46.0 && lng in 122.0..154.0 -> CountryCode.JP
            else -> CountryCode.OTHER
        }
    }
}
