package com.seonology.journey.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/*
 * 서버와 주고받는 코드 값. `:core:network`가 만드는 API 모델도 이 형식을 쓴다.
 * 화면에 표시할 이름은 문자열 자원에 둔다.
 */

@Serializable
enum class TripStatus(val value: String) {
    @SerialName("planning") PLANNING("planning"),
    @SerialName("ongoing") ONGOING("ongoing"),
    @SerialName("completed") COMPLETED("completed"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): TripStatus? = entries.find { it.value == value }
    }
}

@Serializable
enum class CardCategory(val value: String) {
    @SerialName("schedule") SCHEDULE("schedule"),
    @SerialName("transit") TRANSIT("transit"),
    @SerialName("lodging") LODGING("lodging"),
    @SerialName("dining") DINING("dining"),
    @SerialName("visit_candidate") VISIT_CANDIDATE("visit_candidate"),
    @SerialName("etc") ETC("etc"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): CardCategory? = entries.find { it.value == value }
    }
}

@Serializable
enum class CardStatus(val value: String) {
    @SerialName("candidate") CANDIDATE("candidate"),
    @SerialName("planned") PLANNED("planned"),
    @SerialName("confirmed") CONFIRMED("confirmed"),
    @SerialName("completed") COMPLETED("completed"),
    @SerialName("skipped") SKIPPED("skipped"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): CardStatus? = entries.find { it.value == value }
    }
}

@Serializable
enum class TransitMode(val value: String) {
    @SerialName("rail") RAIL("rail"),
    @SerialName("shinkansen") SHINKANSEN("shinkansen"),
    @SerialName("subway") SUBWAY("subway"),
    @SerialName("bus") BUS("bus"),
    @SerialName("flight") FLIGHT("flight"),
    @SerialName("ferry") FERRY("ferry"),
    @SerialName("taxi") TAXI("taxi"),
    @SerialName("car") CAR("car"),
    @SerialName("walk") WALK("walk"),
    ;

    override fun toString() = value // Retrofit의 쿼리에 이 값이 들어간다

    companion object {
        fun of(value: String?): TransitMode? = entries.find { it.value == value }
    }
}
