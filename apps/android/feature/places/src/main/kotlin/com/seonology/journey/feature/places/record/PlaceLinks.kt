package com.seonology.journey.feature.places.record

import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.PlaceResolveRequest
import java.net.URI

/** 공유받거나 붙여 넣은 글에서 지도 주소를 찾는다. 짧은 주소는 서버가 풀고, 휴대폰은 주소에 접속하지 않는다. */
object PlaceLinks {
    private val LINK = Regex("""https?://[^\s<>"'「」『』()（）\[\]]+""")
    private const val TAIL = ".,!?。、，！？…"

    /** 서버가 접속하는 주소와 같다(`docs/05.md`의 장소 등록). */
    private val MAP_HOSTS = setOf("maps.app.goo.gl", "naver.me", "map.naver.com", "kko.to", "place.map.kakao.com")
    private val GOOGLE_HOSTS = setOf("goo.gl", "www.google.com") // 지도가 아닌 주소도 쓰므로 경로까지 확인한다

    /** 서버가 받는 글과 주소의 길이 */
    private const val TEXT_LIMIT = 5_000
    private const val URL_LIMIT = 2_000

    private fun links(text: String) = LINK.findAll(text).map { it.value.trimEnd { char -> char in TAIL } }

    /** 글에 든 첫 지도 주소. Google 지도, 네이버 지도, 카카오맵 */
    fun map(text: String): String? = links(text).find(::isMap)

    private fun isMap(link: String): Boolean {
        val address = runCatching { URI(link.substringBefore('?')) }.getOrNull() ?: return false
        val host = address.host?.lowercase() ?: return false
        return host in MAP_HOSTS || host in GOOGLE_HOSTS && address.path.orEmpty().startsWith("/maps")
    }

    /** 찜의 `source_url`에 남길 원문 주소. 지도가 아니어도 된다. */
    fun source(text: String): String? = (map(text) ?: links(text).firstOrNull())?.takeIf { it.length <= URL_LIMIT }

    /** 후보를 찾는 요청. 지도 주소는 `url`에 넣고 나머지는 `text`에 남긴다. 주소를 풀지 못하면 서버가 글로 찾는다. */
    fun request(text: String, near: Coordinates? = null): PlaceResolveRequest {
        val link = map(text)?.takeIf { it.length <= URL_LIMIT }
        val rest = (if (link == null) text else text.replace(link, " ")).trim()
        return PlaceResolveRequest(text = rest.cut().ifEmpty { null }, url = link, near = near)
    }

    /** 글자 중간에서 자르지 않는다. */
    private fun String.cut() = if (codePointCount(0, length) <= TEXT_LIMIT) this else substring(0, offsetByCodePoints(0, TEXT_LIMIT))
}
