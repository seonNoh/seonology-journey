package com.seonology.journey.api

import com.seonology.journey.api.model.CardCategory
import com.seonology.journey.api.model.CardChangedData
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.TransitMode
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.api.poly.PresignUploadResponse
import com.seonology.journey.api.poly.PresignUploadResponseSerializer
import com.seonology.journey.api.poly.WsEnvelope
import com.seonology.journey.api.poly.WsEnvelopeSerializer
import com.seonology.journey.data.remote.ApiJson
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class PolymorphicSerializationTest {
    private fun card(details: String, category: String = "transit") = """
        {"id":"0193a2f0-0000-7000-8000-000000000001","trip_id":"0193a2f0-0000-7000-8000-0000000000aa",
         "day_id":null,"category":"$category","status":"confirmed","title":"노조미 21호","timezone":"Asia/Tokyo",
         "all_day":false,"sort_order":1000,"geofence_radius_m":350,"calendar_sync_on":true,"alarm_minutes":[60],
         "details":$details,"created_by":"s1","updated_by":"s1","version":3,
         "created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-01T00:00:00Z",
         "booking_ref":"EX-1234","start_at":"2026-12-03T09:00:00+09:00"}
    """.trimIndent()

    @Test
    fun `카드 상세는 category 로 형식을 고른다`() {
        val decoded = ApiJson.decodeFromString(
            PlanCard.serializer(),
            card("""{"category":"transit","mode":"shinkansen","line_name":"도카이도 신칸센","dep_platform":"14"}"""),
        )
        val transit = decoded.details as CardDetails.Transit
        assertEquals(TransitMode.SHINKANSEN, transit.value.mode)
        assertEquals("14", transit.value.depPlatform)
        assertNull(decoded.dayId)
        assertEquals(CardCategory.TRANSIT, decoded.details.category)

        val again = ApiJson.decodeFromString(PlanCard.serializer(), ApiJson.encodeToString(PlanCard.serializer(), decoded))
        assertEquals(decoded, again)
    }

    @Test
    fun `숙소·방문 후보 상세도 같은 방식으로 읽는다`() {
        val lodging = ApiJson.decodeFromString(
            PlanCard.serializer(),
            card("""{"category":"lodging","check_in_time":"15:00","nights":2}""", "lodging"),
        )
        assertEquals("15:00", (lodging.details as CardDetails.Lodging).value.checkInTime)
        val candidate = ApiJson.decodeFromString(
            PlanCard.serializer(),
            card("""{"category":"visit_candidate","priority":"must","source_url":"https://example.com/a"}""", "visit_candidate"),
        )
        assertEquals("https://example.com/a", (candidate.details as CardDetails.VisitCandidate).value.sourceUrl)
    }

    @Test
    fun `presign 응답은 새 업로드와 기존 항목을 구분한다`() {
        val upload = ApiJson.decodeFromString(
            PresignUploadResponseSerializer,
            """{"upload":{"media_id":"m1","object_key":"k","upload_url":"https://r2/put","headers":{"Content-Type":"image/jpeg"},"expires_at":"2026-12-01T00:00:00Z"}}""",
        )
        assertTrue(upload is PresignUploadResponse.Upload)
        assertEquals("image/jpeg", (upload as PresignUploadResponse.Upload).upload.headers["Content-Type"])

        val existing = ApiJson.decodeFromString(
            PresignUploadResponseSerializer,
            """{"media":{"id":"m9","uploader_sub":"s","media_type":"photo","sha256_hex":"${"a".repeat(64)}","mime_type":"image/jpeg",
               "byte_size":10,"ai_status":"pending","ai_tags":[],"is_group_primary":true,"is_favorite":false,
               "created_at":"2026-12-01T00:00:00Z","version":1}}""",
        )
        assertEquals("m9", (existing as PresignUploadResponse.Existing).media.id)
    }

    @Test
    fun `WebSocket 봉투 다섯 종류를 읽는다`() {
        val changed = ApiJson.decodeFromString(
            WsEnvelopeSerializer,
            """{"type":"card.changed","sentAt":"2026-12-01T00:00:00Z","data":{"action":"deleted","version":4,"actor":"kkogu",
               "card":${card("""{"category":"etc"}""", "etc")}}}""",
        )
        assertEquals(CardChangedData.Action.DELETED, (changed as WsEnvelope.CardChanged).data.action)

        val partner = ApiJson.decodeFromString(
            WsEnvelopeSerializer,
            """{"type":"presence.partner","sentAt":"2026-12-01T00:00:00Z","data":{"username":"kkogu","online":true,"location":null,"updated_at":"2026-12-01T00:00:00Z"}}""",
        )
        assertTrue((partner as WsEnvelope.PresencePartner).data.online)

        // 필수이면서 null 을 허용하는 card_id·burst_group_id
        val media = ApiJson.decodeFromString(
            WsEnvelopeSerializer,
            """{"type":"media.updated","sentAt":"2026-12-01T00:00:00Z","data":{"media_id":"m1","card_id":null,"thumb_sm_url":null,"ai_status":"done","ai_tags":["food"],"burst_group_id":null}}""",
        )
        assertNull((media as WsEnvelope.MediaUpdated).data.cardId)

        val alert = ApiJson.decodeFromString(
            WsEnvelopeSerializer,
            """{"type":"context.alert","sentAt":"2026-12-01T00:00:00Z","data":{"nearby_card":{"distance_m":120.5,"card":${card("""{"category":"dining"}""", "dining")}}}}""",
        )
        assertEquals(120.5, ((alert as WsEnvelope.ContextAlert).data as ContextAlertData.Nearby).nearbyCard.distanceM)
    }

    @Test
    fun `위치 공유 이벤트를 설계서 형식으로 보낸다`() {
        val text = ApiJson.encodeToString(
            WsEnvelopeSerializer,
            WsEnvelope.PresenceLocation(LocationPresenceData(lat = 35.0, lng = 139.0, accuracyM = 12.5, recordedAt = "2026-12-01T00:00:00Z", batteryPct = 80), "2026-12-01T00:00:01Z"),
        )
        val obj = ApiJson.parseToJsonElement(text).jsonObject
        assertEquals("presence.location", obj["type"]!!.jsonPrimitive.content)
        val data = obj["data"]!!.jsonObject
        assertEquals("12.5", data["accuracy_m"]!!.jsonPrimitive.content)
        assertEquals("80", data["battery_pct"]!!.jsonPrimitive.content)
        assertFalse(data.containsKey("accuracyM"))
    }

    @Test
    fun `배터리 값을 읽지 못하면 battery_pct 를 빼고 보낸다`() {
        val text = ApiJson.encodeToString(
            WsEnvelopeSerializer,
            WsEnvelope.PresenceLocation(
                LocationPresenceData(lat = 35.0, lng = 139.0, accuracyM = 12.5, recordedAt = "2026-12-01T00:00:00Z"),
                "2026-12-01T00:00:01Z",
            ),
        )
        val data = ApiJson.parseToJsonElement(text).jsonObject["data"]!!.jsonObject
        assertFalse(data.containsKey("battery_pct"))
    }

    @Test
    fun `상대 위치의 battery_pct 가 없거나 null 이어도 읽는다`() {
        for (battery in listOf("", ",\"battery_pct\":null")) {
            val env = ApiJson.decodeFromString(
                WsEnvelopeSerializer,
                """{"type":"presence.partner","sentAt":"2026-12-01T00:00:00Z","data":{"username":"kkogu","online":true,
                "updated_at":"2026-12-01T00:00:00Z","location":{"lat":35.0,"lng":139.0,"accuracy_m":10.0,
                "recorded_at":"2026-12-01T00:00:00Z"$battery}}}""",
            )
            assertEquals(null, (env as WsEnvelope.PresencePartner).data.location?.batteryPct)
        }
    }
}
