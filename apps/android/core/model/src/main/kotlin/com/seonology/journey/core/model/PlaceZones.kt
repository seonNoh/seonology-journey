package com.seonology.journey.core.model

/** 기록 제외 구역. `:core:database`의 `PrivateZoneRow`가 구현한다. */
interface ZoneInfo {
    val lat: Double
    val lng: Double
    val radiusM: Int
}

/** 휴대폰에서 먼저 거르는 두 규칙. 기록 제외 구역과 지오펜스로 등록할 수 없는 좌표 */
object PlaceZones {
    /**
     * 지오펜스로 등록해도 되는 좌표의 출처. 비어 있으면 직접 찍은 핀이다.
     * Google과 카카오에서 받은 좌표는 약관에 따라 쓰지 않는다. 여기에 없는 값은 모르는 출처이므로 모두 제외한다.
     */
    private val GEOFENCE_SOURCES = setOf("", "user", "overture", "osm", "tourapi", "korea_tourapi", "korea_tourapi_ja", "road_station")

    /** [source]는 [coordinateSource]나 `CardInfo.externalProvider`, `places.source`의 값이다. */
    fun geofenceAllowed(source: String?): Boolean = source.orEmpty() in GEOFENCE_SOURCES

    /**
     * 일정 카드의 좌표가 나온 곳. 서버가 [coordSource](`coord_source`)를 보내지 않으면 [externalProvider](`external_provider`)를 쓴다.
     * 서버의 옛 자료에는 카카오나 Google의 좌표가 `user`로 적힌 카드가 있다. `user`와 `provider`는 검색한 곳이 남아 있으면 그 이름을 따른다.
     */
    fun coordinateSource(coordSource: String?, externalProvider: String?): String? = when (coordSource) {
        null, "", "user", "provider" -> externalProvider?.ifEmpty { null } ?: coordSource
        else -> coordSource
    }

    /** ([lat], [lng])이 들어 있는 기록 제외 구역. 경계 위의 점도 안으로 본다. */
    fun <Z : ZoneInfo> covering(zones: List<Z>, lat: Double, lng: Double): Z? =
        zones.find { distanceM(it.lat, it.lng, lat, lng) <= it.radiusM }

    /** 기록 제외 구역 안이면 알림을 보내지 않고 방문과 위치도 남기지 않는다. */
    fun isPrivate(zones: List<ZoneInfo>, lat: Double, lng: Double): Boolean = covering(zones, lat, lng) != null
}
