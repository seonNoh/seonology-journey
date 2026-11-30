package com.seonology.journey.domain

import com.seonology.journey.api.model.TransitDetails
import com.seonology.journey.api.model.TransitMode
import java.net.URLEncoder

/**
 * Google 지도 길찾기 주소(Google Maps URLs, API 키 불필요). 웹 `lib/mapsUrl.ts`와 같은 규칙이다.
 * Google 지도 앱이 있으면 앱이, 없으면 브라우저가 연다. 일본 대중교통 경로는 Google 경로 API가 주지 않아 이 주소로 안내한다.
 */
object GoogleMapsLinks {
    /** 교통 카드의 이동 수단에 맞는 travelmode. 항공편은 Google 지도 길찾기 대상이 아니다. */
    fun travelMode(mode: TransitMode?): String? = when (mode) {
        TransitMode.FLIGHT -> null
        TransitMode.CAR, TransitMode.TAXI -> "driving"
        TransitMode.WALK -> "walking"
        else -> "transit"
    }

    fun directions(origin: String, destination: String, travelMode: String = "transit"): String? {
        val o = origin.trim()
        val d = destination.trim()
        if (o.isEmpty() || d.isEmpty()) return null
        // Charset 인자 오버로드는 API 33부터라 minSdk 26에서 쓸 수 있는 문자열 인자 오버로드를 쓴다.
        fun enc(v: String) = URLEncoder.encode(v, "UTF-8")
        return "https://www.google.com/maps/dir/?api=1&origin=${enc(o)}&destination=${enc(d)}&travelmode=${enc(travelMode)}"
    }

    /** 출발역·도착역이 모두 있는 교통 카드의 길찾기 주소. */
    fun forTransit(details: TransitDetails): String? {
        val mode = travelMode(details.mode) ?: return null
        return directions(details.depStation ?: return null, details.arrStation ?: return null, mode)
    }
}
