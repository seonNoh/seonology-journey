package com.seonology.journey.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.text.Normalizer
import java.util.Locale

/*
 * 장소와 방문의 코드 값. `Codes.kt`와 같이 `:core:network`가 만드는 API 모델도 이 형식을 쓴다.
 * 서버가 새 값을 추가할 수 있으므로 저장된 문자열은 `of`로 읽고 null이면 [PlaceCategory.OTHER]처럼 다룬다.
 */

/** 장소의 분류 22개 */
@Serializable
enum class PlaceCategory(val value: String) {
    @SerialName("restaurant") RESTAURANT("restaurant"),
    @SerialName("cafe") CAFE("cafe"),
    @SerialName("bakery") BAKERY("bakery"),
    @SerialName("bar") BAR("bar"),
    @SerialName("grocery") GROCERY("grocery"),
    @SerialName("shopping") SHOPPING("shopping"),
    @SerialName("onsen") ONSEN("onsen"),
    @SerialName("park") PARK("park"),
    @SerialName("viewpoint") VIEWPOINT("viewpoint"),
    @SerialName("museum") MUSEUM("museum"),
    @SerialName("attraction") ATTRACTION("attraction"),
    @SerialName("shrine_temple") SHRINE_TEMPLE("shrine_temple"),
    @SerialName("aquarium_zoo") AQUARIUM_ZOO("aquarium_zoo"),
    @SerialName("ski") SKI("ski"),
    @SerialName("camp") CAMP("camp"),
    @SerialName("waterside") WATERSIDE("waterside"),
    @SerialName("activity") ACTIVITY("activity"),
    @SerialName("lodging") LODGING("lodging"),
    @SerialName("station") STATION("station"),
    @SerialName("road_station") ROAD_STATION("road_station"),
    @SerialName("clinic") CLINIC("clinic"),
    @SerialName("other") OTHER("other"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): PlaceCategory? = entries.find { it.value == value }
    }
}

@Serializable
enum class VisitState(val value: String) {
    @SerialName("suggested") SUGGESTED("suggested"),
    @SerialName("confirmed") CONFIRMED("confirmed"),
    @SerialName("rejected") REJECTED("rejected"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): VisitState? = entries.find { it.value == value }
    }
}

@Serializable
enum class VisitSource(val value: String) {
    @SerialName("manual") MANUAL("manual"),
    @SerialName("photo") PHOTO("photo"),
    @SerialName("geofence") GEOFENCE("geofence"),
    @SerialName("timeline") TIMELINE("timeline"),
    @SerialName("receipt") RECEIPT("receipt"),
    @SerialName("card") CARD("card"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): VisitSource? = entries.find { it.value == value }
    }
}

object PlaceText {
    private val IGNORED = Regex("""[\s\p{Z}\p{P}\p{S}]+""")

    /** 장소와 메뉴의 이름을 찾을 때 비교하는 글. 전각과 반각, 대소문자, 공백과 기호의 차이를 없앤다. 저장할 때와 찾을 때 모두 쓴다. */
    fun searchable(text: String): String = Normalizer.normalize(text, Normalizer.Form.NFKC).replace(IGNORED, "").lowercase(Locale.ROOT)
}
