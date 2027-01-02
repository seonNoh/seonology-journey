package com.seonology.journey.core.sync

import com.seonology.journey.core.database.AlbumDao
import com.seonology.journey.core.database.AlbumRow
import com.seonology.journey.core.database.TrackDao
import com.seonology.journey.core.database.TrackRow
import com.seonology.journey.core.model.Uuid7
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.put
import javax.inject.Inject

/* 5단계의 항목. 사진은 `TripStores.kt`의 [MediaStore]가 맡는다. */

/** 앨범. 사진의 순서(`media_ids`)는 `album_item`에도 나눠 저장한다. 서버가 순서를 보내지 않으면 저장된 순서를 유지한다. */
class AlbumStore @Inject constructor(private val dao: AlbumDao) : EntityStore {
    override val entity = Entities.ALBUM
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)

    override suspend fun put(id: String, payload: JsonObject) {
        val mediaIds = payload.ids(MEDIA_IDS)
        dao.save(
            AlbumRow(
                id = id,
                title = payload.text("title").orEmpty(),
                tripId = payload.text("trip_id"),
                coverMediaId = payload.text("cover_media_id"),
                itemCount = payload.int(ITEM_COUNT) ?: mediaIds?.size ?: 0,
                updatedAtMs = payload.millis("updated_at") ?: 0,
                payload = payload.toString(),
            ),
            mediaIds,
        )
    }

    /** 앨범을 만드는 요청에는 표지가 없다. */
    override fun fitsCreate(fields: Set<String>) = "cover_media_id" !in fields

    /** `PUT albums/{id}/items`는 앨범 전체를 돌려준다. */
    override val answersWithItem get() = true

    override fun replay(payload: JsonObject, body: JsonObject): JsonObject =
        JsonObject(payload + shown(changed(payload.ids(MEDIA_IDS).orEmpty(), body.ids("add").orEmpty(), body.ids("remove").orEmpty(), body.ids("order"))))

    internal companion object {
        const val MEDIA_IDS = "media_ids"
        const val ITEM_COUNT = "item_count"

        /** 빼고, 뒤에 더하고, [order]의 순서로 놓는다. [order]에 없는 사진은 뒤에 남는다. */
        fun changed(current: List<String>, add: List<String>, remove: List<String>, order: List<String>?): List<String> {
            val kept = (current - remove.toSet() + add).distinct()
            if (order == null) return kept
            val known = kept.toSet()
            return (order.filter { it in known } + kept).distinct()
        }

        fun shown(mediaIds: List<String>) = JsonObject(mapOf(MEDIA_IDS to ids(mediaIds), ITEM_COUNT to JsonPrimitive(mediaIds.size)))

        fun ids(values: List<String>) = JsonArray(values.map(::JsonPrimitive))

        private fun JsonObject.ids(key: String): List<String>? = (this[key] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
    }
}

/** 이동 경로. 서버에서 받기만 한다. 이 휴대폰의 기록은 `track_batch`로 보낸다. */
class TrackStore @Inject constructor(private val dao: TrackDao) : EntityStore {
    override val entity = Entities.TRACK
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        TrackRow(
            id = id,
            tripId = payload.text("trip_id").orEmpty(),
            dayId = payload.text("day_id"),
            userSub = payload.text("user_sub").orEmpty(),
            mode = payload.text("mode") ?: "unknown",
            startedAtMs = payload.millis("started_at") ?: 0,
            endedAtMs = payload.millis("ended_at") ?: 0,
            distanceM = payload.int("distance_m") ?: 0,
            payload = payload.toString(),
        ),
    )
}

/**
 * 앨범의 저장 요청. `SyncEngine.save`에 넘긴다.
 * 서버에 있는 사진만 넣을 수 있다. 아직 올리는 중인 사진은 서버가 모르는 번호라서 요청이 거절된다.
 */
object AlbumEdits {
    fun create(title: String, tripId: String? = null, mediaIds: List<String> = emptyList(), id: String = Uuid7.next()) = LedgerEdits.create(
        Entities.ALBUM, id, "albums",
        buildJsonObject {
            put("title", title)
            tripId?.let { put("trip_id", it) }
            put(AlbumStore.MEDIA_IDS, AlbumStore.ids(mediaIds.distinct()))
        },
    ) { put(AlbumStore.ITEM_COUNT, mediaIds.distinct().size) }

    fun rename(id: String, title: String) = update(id, buildJsonObject { put("title", title) })

    /** [mediaId]가 null이면 첫 사진을 표지로 쓴다. */
    fun setCover(id: String, mediaId: String?) = update(id, JsonObject(mapOf("cover_media_id" to (mediaId?.let(::JsonPrimitive) ?: JsonNull))))

    /** 앨범만 지우고 사진은 남긴다. */
    fun delete(id: String) = LocalChange.Delete(Entities.ALBUM, id, "albums/$id")

    /**
     * 사진을 더하거나 빼거나 순서를 바꾼다. [current]는 `AlbumDao.mediaIds`로 읽은 지금의 순서, [order]는 바뀐 순서 전체이다.
     * 상대가 먼저 고쳤으면 합치지 않고 멈춘다(`SyncEngine.CHANGED`). 최신 순서를 보여 주고 다시 누르게 한다.
     */
    fun changeItems(
        id: String,
        current: List<String>,
        add: List<String> = emptyList(),
        remove: List<String> = emptyList(),
        order: List<String>? = null,
    ): LocalChange.Action {
        val body = buildJsonObject {
            if (add.isNotEmpty()) put("add", AlbumStore.ids(add.distinct()))
            if (remove.isNotEmpty()) put("remove", AlbumStore.ids(remove.distinct()))
            order?.let { put("order", AlbumStore.ids(it.distinct())) }
        }
        return LocalChange.Action(Entities.ALBUM, id, "albums/$id", "items", body, AlbumStore.shown(AlbumStore.changed(current, add, remove, order)), method = "PUT")
    }

    private fun update(id: String, fields: JsonObject) = LocalChange.Update(Entities.ALBUM, id, "albums/$id", fields)
}
