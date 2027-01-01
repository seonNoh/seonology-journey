package com.seonology.journey.api.poly

import com.seonology.journey.api.model.AIStatus
import com.seonology.journey.api.model.CardChangedData
import com.seonology.journey.api.model.DepartureContext
import com.seonology.journey.api.model.DiningDetails
import com.seonology.journey.api.model.EtcDetails
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.LodgingDetails
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.NearbyCard
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.model.PresignedUpload
import com.seonology.journey.api.model.ScheduleDetails
import com.seonology.journey.api.model.TransitDetails
import com.seonology.journey.api.model.VisitCandidateDetails
import com.seonology.journey.core.model.CardCategory
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonEncoder
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/*
 * openapi.yaml 의 discriminator·oneOf 형식 네 가지(CardDetails, PresignUploadResponse,
 * ContextAlertData, WsEnvelope)를 봉인 형식으로 옮긴 것이다. 생성기가 이 형식을 직렬화 가능한
 * 코드로 만들지 못해 build.gradle.kts 의 schemaMappings 로 이 파일에 연결한다.
 * 각 하위 형식의 본문은 생성된 모델을 그대로 쓴다.
 */

private fun JsonDecoder.obj(): JsonObject = decodeJsonElement().jsonObject

private fun requireJsonDecoder(decoder: kotlinx.serialization.encoding.Decoder): JsonDecoder =
    decoder as? JsonDecoder ?: throw SerializationException("JSON 형식만 지원한다")

private fun requireJsonEncoder(encoder: kotlinx.serialization.encoding.Encoder): JsonEncoder =
    encoder as? JsonEncoder ?: throw SerializationException("JSON 형식만 지원한다")

private fun opaqueDescriptor(name: String): SerialDescriptor =
    kotlinx.serialization.descriptors.buildClassSerialDescriptor(name)

/** 플랜 카드 상세. `category` 값으로 형식을 고른다. */
@Serializable(with = CardDetailsSerializer::class)
sealed interface CardDetails {
    val category: CardCategory

    data class Schedule(val value: ScheduleDetails) : CardDetails {
        override val category = CardCategory.SCHEDULE
    }

    data class Transit(val value: TransitDetails) : CardDetails {
        override val category = CardCategory.TRANSIT
    }

    data class Lodging(val value: LodgingDetails) : CardDetails {
        override val category = CardCategory.LODGING
    }

    data class Dining(val value: DiningDetails) : CardDetails {
        override val category = CardCategory.DINING
    }

    data class VisitCandidate(val value: VisitCandidateDetails) : CardDetails {
        override val category = CardCategory.VISIT_CANDIDATE
    }

    data class Etc(val value: EtcDetails) : CardDetails {
        override val category = CardCategory.ETC
    }
}

object CardDetailsSerializer : KSerializer<CardDetails> {
    override val descriptor: SerialDescriptor = opaqueDescriptor("CardDetails")

    override fun deserialize(decoder: kotlinx.serialization.encoding.Decoder): CardDetails {
        val input = requireJsonDecoder(decoder)
        val element = input.obj()
        val json = input.json
        return when (val category = element["category"]?.jsonPrimitive?.content) {
            "schedule" -> CardDetails.Schedule(json.decodeFromJsonElement(ScheduleDetails.serializer(), element))
            "transit" -> CardDetails.Transit(json.decodeFromJsonElement(TransitDetails.serializer(), element))
            "lodging" -> CardDetails.Lodging(json.decodeFromJsonElement(LodgingDetails.serializer(), element))
            "dining" -> CardDetails.Dining(json.decodeFromJsonElement(DiningDetails.serializer(), element))
            "visit_candidate" -> CardDetails.VisitCandidate(
                json.decodeFromJsonElement(VisitCandidateDetails.serializer(), element),
            )
            "etc" -> CardDetails.Etc(json.decodeFromJsonElement(EtcDetails.serializer(), element))
            else -> throw SerializationException("알 수 없는 카드 상세 category: $category")
        }
    }

    override fun serialize(encoder: kotlinx.serialization.encoding.Encoder, value: CardDetails) {
        val output = requireJsonEncoder(encoder)
        val json = output.json
        val element = when (value) {
            is CardDetails.Schedule -> json.encodeToJsonElement(ScheduleDetails.serializer(), value.value)
            is CardDetails.Transit -> json.encodeToJsonElement(TransitDetails.serializer(), value.value)
            is CardDetails.Lodging -> json.encodeToJsonElement(LodgingDetails.serializer(), value.value)
            is CardDetails.Dining -> json.encodeToJsonElement(DiningDetails.serializer(), value.value)
            is CardDetails.VisitCandidate -> json.encodeToJsonElement(VisitCandidateDetails.serializer(), value.value)
            is CardDetails.Etc -> json.encodeToJsonElement(EtcDetails.serializer(), value.value)
        }
        output.encodeJsonElement(element)
    }
}

/** presign 응답. 새 업로드 URL 또는 같은 해시로 이미 올라간 항목 둘 중 하나다. */
@Serializable(with = PresignUploadResponseSerializer::class)
sealed interface PresignUploadResponse {
    data class Upload(val upload: PresignedUpload) : PresignUploadResponse
    data class Existing(val media: MediaItem) : PresignUploadResponse
}

object PresignUploadResponseSerializer : KSerializer<PresignUploadResponse> {
    override val descriptor: SerialDescriptor = opaqueDescriptor("PresignUploadResponse")

    override fun deserialize(decoder: kotlinx.serialization.encoding.Decoder): PresignUploadResponse {
        val input = requireJsonDecoder(decoder)
        val element = input.obj()
        val json = input.json
        element["upload"]?.let {
            return PresignUploadResponse.Upload(json.decodeFromJsonElement(PresignedUpload.serializer(), it))
        }
        element["media"]?.let {
            return PresignUploadResponse.Existing(json.decodeFromJsonElement(MediaItem.serializer(), it))
        }
        throw SerializationException("presign 응답에 upload·media 가 없다")
    }

    override fun serialize(encoder: kotlinx.serialization.encoding.Encoder, value: PresignUploadResponse) {
        val output = requireJsonEncoder(encoder)
        val json = output.json
        val element = when (value) {
            is PresignUploadResponse.Upload ->
                JsonObject(mapOf("upload" to json.encodeToJsonElement(PresignedUpload.serializer(), value.upload)))
            is PresignUploadResponse.Existing ->
                JsonObject(mapOf("media" to json.encodeToJsonElement(MediaItem.serializer(), value.media)))
        }
        output.encodeJsonElement(element)
    }
}

/** `context.alert` 본문. 출발 임박 또는 지오펜스 진입 카드 하나를 담는다. */
@Serializable(with = ContextAlertDataSerializer::class)
sealed interface ContextAlertData {
    data class Departure(val departure: DepartureContext) : ContextAlertData
    data class Nearby(val nearbyCard: NearbyCard) : ContextAlertData
}

object ContextAlertDataSerializer : KSerializer<ContextAlertData> {
    override val descriptor: SerialDescriptor = opaqueDescriptor("ContextAlertData")

    override fun deserialize(decoder: kotlinx.serialization.encoding.Decoder): ContextAlertData {
        val input = requireJsonDecoder(decoder)
        val element = input.obj()
        val json = input.json
        element["departure"]?.let {
            return ContextAlertData.Departure(json.decodeFromJsonElement(DepartureContext.serializer(), it))
        }
        element["nearby_card"]?.let {
            return ContextAlertData.Nearby(json.decodeFromJsonElement(NearbyCard.serializer(), it))
        }
        throw SerializationException("context.alert 에 departure·nearby_card 가 없다")
    }

    override fun serialize(encoder: kotlinx.serialization.encoding.Encoder, value: ContextAlertData) {
        val output = requireJsonEncoder(encoder)
        val json = output.json
        val element = when (value) {
            is ContextAlertData.Departure ->
                JsonObject(mapOf("departure" to json.encodeToJsonElement(DepartureContext.serializer(), value.departure)))
            is ContextAlertData.Nearby ->
                JsonObject(mapOf("nearby_card" to json.encodeToJsonElement(NearbyCard.serializer(), value.nearbyCard)))
        }
        output.encodeJsonElement(element)
    }
}

/**
 * `media.updated` 본문. 생성된 MediaUpdatedData 는 필수이면서 null 을 허용하는
 * `card_id`·`burst_group_id` 를 null 불가로 만들기 때문에 이 형식을 따로 둔다.
 */
@Serializable
data class MediaUpdatedPayload(
    @SerialName("media_id") val mediaId: String,
    @SerialName("card_id") val cardId: String? = null,
    @SerialName("thumb_sm_url") val thumbSmUrl: String? = null,
    @SerialName("ai_status") val aiStatus: AIStatus,
    @SerialName("ai_tags") val aiTags: List<String> = emptyList(),
    @SerialName("burst_group_id") val burstGroupId: String? = null,
)

/** WebSocket 봉투. `type` 값으로 형식을 고른다. */
@Serializable(with = WsEnvelopeSerializer::class)
sealed interface WsEnvelope {
    val type: String
    val sentAt: String

    data class PresenceLocation(val data: LocationPresenceData, override val sentAt: String) : WsEnvelope {
        override val type = "presence.location"
    }

    data class PresencePartner(val data: PartnerPresenceData, override val sentAt: String) : WsEnvelope {
        override val type = "presence.partner"
    }

    data class CardChanged(val data: CardChangedData, override val sentAt: String) : WsEnvelope {
        override val type = "card.changed"
    }

    data class MediaUpdated(val data: MediaUpdatedPayload, override val sentAt: String) : WsEnvelope {
        override val type = "media.updated"
    }

    data class ContextAlert(val data: ContextAlertData, override val sentAt: String) : WsEnvelope {
        override val type = "context.alert"
    }
}

object WsEnvelopeSerializer : KSerializer<WsEnvelope> {
    override val descriptor: SerialDescriptor = opaqueDescriptor("WsEnvelope")

    override fun deserialize(decoder: kotlinx.serialization.encoding.Decoder): WsEnvelope {
        val input = requireJsonDecoder(decoder)
        val element = input.obj()
        val json = input.json
        val type = element["type"]?.jsonPrimitive?.content
        val sentAt = element["sentAt"]?.jsonPrimitive?.content
            ?: throw SerializationException("WebSocket 봉투에 sentAt 이 없다")
        val data = element["data"] ?: throw SerializationException("WebSocket 봉투에 data 가 없다")
        return when (type) {
            "presence.location" ->
                WsEnvelope.PresenceLocation(json.decodeFromJsonElement(LocationPresenceData.serializer(), data), sentAt)
            "presence.partner" ->
                WsEnvelope.PresencePartner(json.decodeFromJsonElement(PartnerPresenceData.serializer(), data), sentAt)
            "card.changed" ->
                WsEnvelope.CardChanged(json.decodeFromJsonElement(CardChangedData.serializer(), data), sentAt)
            "media.updated" ->
                WsEnvelope.MediaUpdated(json.decodeFromJsonElement(MediaUpdatedPayload.serializer(), data), sentAt)
            "context.alert" ->
                WsEnvelope.ContextAlert(json.decodeFromJsonElement(ContextAlertDataSerializer, data), sentAt)
            else -> throw SerializationException("알 수 없는 WebSocket 이벤트: $type")
        }
    }

    override fun serialize(encoder: kotlinx.serialization.encoding.Encoder, value: WsEnvelope) {
        val output = requireJsonEncoder(encoder)
        val json = output.json
        val data = when (value) {
            is WsEnvelope.PresenceLocation -> json.encodeToJsonElement(LocationPresenceData.serializer(), value.data)
            is WsEnvelope.PresencePartner -> json.encodeToJsonElement(PartnerPresenceData.serializer(), value.data)
            is WsEnvelope.CardChanged -> json.encodeToJsonElement(CardChangedData.serializer(), value.data)
            is WsEnvelope.MediaUpdated -> json.encodeToJsonElement(MediaUpdatedPayload.serializer(), value.data)
            is WsEnvelope.ContextAlert -> json.encodeToJsonElement(ContextAlertDataSerializer, value.data)
        }
        output.encodeJsonElement(
            JsonObject(
                mapOf(
                    "type" to kotlinx.serialization.json.JsonPrimitive(value.type),
                    "data" to data,
                    "sentAt" to kotlinx.serialization.json.JsonPrimitive(value.sentAt),
                ),
            ),
        )
    }
}

/**
 * 추천 이유의 코드와 문장에 넣을 값. 서버가 코드를 추가해도 응답 전체를 읽지 못하는 일이 없도록 [code]를 문자열로 둔다.
 * 화면은 문구가 없는 코드와 값이 빠진 이유를 표시하지 않는다.
 */
@Serializable
data class RecommendReason(val code: String, val params: Map<String, String> = emptyMap())
