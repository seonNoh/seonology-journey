package com.seonology.journey.feature.places.detail

import com.seonology.journey.api.model.PlaceDetail
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement

/*
 * 상세 응답에 든 외부 값. 화면에만 표시하며 Room, 파일, 로그에 남기지 않고 LLM에도 보내지 않는다.
 * 연결된 가게가 없거나 하루 한도를 넘으면 그 구역이 응답에 없다. 그때는 화면에서도 구역을 숨긴다.
 */

@Serializable
data class HotPepperInfo(
    val budget: String? = null,
    @SerialName("budget_average") val budgetAverage: String? = null,
    @SerialName("closed_days") val closedDays: String? = null,
    @SerialName("opening_hours") val openingHours: String? = null,
    val url: String,
)

@Serializable
data class GooglePhotoAuthor(val name: String, val uri: String? = null)

@Serializable
data class GooglePhoto(val url: String, val authors: List<GooglePhotoAuthor> = emptyList())

@Serializable
data class GoogleInfo(
    val rating: Double? = null,
    @SerialName("user_rating_count") val userRatingCount: Int? = null,
    @SerialName("opening_hours") val openingHours: List<String> = emptyList(),
    @SerialName("open_now") val openNow: Boolean? = null,
    @SerialName("website_uri") val websiteUri: String? = null,
    val phone: String? = null,
    @SerialName("google_maps_uri") val googleMapsUri: String,
    val photos: List<GooglePhoto> = emptyList(),
) {
    /** 데이터 클래스의 기본 문자열에는 Google의 값이 모두 들어 있어 로그에 남을 수 있다. */
    override fun toString() = "GoogleInfo"
}

@Serializable
data class OutsideInfo(val hotpepper: HotPepperInfo? = null, val google: GoogleInfo? = null)

/**
 * 응답에서 외부 값만 꺼낸다. API 모델이 두 구역을 모르는 명세로 만들어졌으면 비어 있다.
 * JSON을 거치므로 명세에 `hotpepper`와 `google`이 들어오면 이 파일을 고치지 않아도 값이 나온다.
 */
internal fun PlaceDetail.outside(): OutsideInfo =
    runCatching { ApiJson.decodeFromJsonElement<OutsideInfo>(ApiJson.encodeToJsonElement(this)) }.getOrDefault(OutsideInfo())
