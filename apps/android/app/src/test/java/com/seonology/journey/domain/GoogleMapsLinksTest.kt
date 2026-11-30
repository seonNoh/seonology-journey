package com.seonology.journey.domain

import com.seonology.journey.api.model.TransitDetails
import com.seonology.journey.api.model.TransitMode
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class GoogleMapsLinksTest {
    private fun transit(mode: TransitMode?, dep: String?, arr: String?) = TransitDetails(
        category = TransitDetails.Category.TRANSIT, mode = mode, depStation = dep, arrStation = arr,
    )

    @Test
    fun `역 이름으로 대중교통 길찾기 주소를 만든다`() {
        assertEquals(
            "https://www.google.com/maps/dir/?api=1&origin=%E6%9D%B1%E4%BA%AC%E9%A7%85&destination=%E4%BA%AC%E9%83%BD%E9%A7%85&travelmode=transit",
            GoogleMapsLinks.forTransit(transit(TransitMode.SHINKANSEN, "東京駅", "京都駅")),
        )
        assertEquals(
            "https://www.google.com/maps/dir/?api=1&origin=%EC%84%9C%EC%9A%B8%EC%97%AD&destination=%EA%B0%95%EB%82%A8+%EC%97%AD&travelmode=transit",
            GoogleMapsLinks.forTransit(transit(null, "서울역", "강남 역")),
        )
    }

    @Test
    fun `이동 수단에 맞춰 travelmode를 고르고 항공편은 제외한다`() {
        assertEquals("driving", GoogleMapsLinks.travelMode(TransitMode.TAXI))
        assertEquals("walking", GoogleMapsLinks.travelMode(TransitMode.WALK))
        assertEquals("transit", GoogleMapsLinks.travelMode(TransitMode.BUS))
        assertNull(GoogleMapsLinks.forTransit(transit(TransitMode.FLIGHT, "인천공항 T2", "하네다공항 T3")))
    }

    @Test
    fun `출발역이나 도착역이 없으면 주소를 만들지 않는다`() {
        assertNull(GoogleMapsLinks.forTransit(transit(TransitMode.RAIL, null, "新宿")))
        assertNull(GoogleMapsLinks.forTransit(transit(TransitMode.RAIL, " ", "新宿")))
    }
}
