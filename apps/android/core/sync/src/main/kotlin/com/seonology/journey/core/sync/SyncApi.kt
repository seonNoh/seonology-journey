package com.seonology.journey.core.sync

import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.network.PAGE_LIMIT
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.HttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException

sealed interface SendResult {
    /** [related]는 같은 응답에 함께 온 다른 항목이다. 여행의 응답에는 일차가 들어 있다. */
    data class Ok(val body: JsonObject?, val related: List<Change> = emptyList()) : SendResult
    data class Conflict(val current: JsonObject, val related: List<Change> = emptyList()) : SendResult
    data class Rejected(val reason: String) : SendResult

    /** [offline]이면 연결 자체가 안 된 것이라 다음 항목도 보내지 않는다. */
    data class Retry(val reason: String, val offline: Boolean = false) : SendResult
    data object SignedOut : SendResult
}

data class Change(val entity: String, val id: String, val payload: JsonObject?)

sealed interface ChangesResult {
    data class Page(val changes: List<Change>, val nextCursor: String, val hasMore: Boolean) : ChangesResult
    data object Expired : ChangesResult
    data object Failed : ChangesResult
    data object SignedOut : ChangesResult
}

interface SyncApi {
    suspend fun send(entry: OutboxEntry): SendResult
    suspend fun changes(cursor: String?): ChangesResult
}

/**
 * [client]에는 토큰을 붙이고 401일 때 한 번 갱신하는 처리가 들어 있다.
 * [tripOf]는 항목이 속한 여행의 번호를 돌려준다. 충돌한 카드, 준비물, 사진을 목록에서 찾을 때 쓴다.
 */
class HttpSyncApi(
    private val client: OkHttpClient,
    private val base: HttpUrl,
    private val tripOf: suspend (entity: String, id: String) -> String? = { _, _ -> null },
) : SyncApi {
    private class Reply(val code: Int, val text: String) {
        val json: JsonObject get() = Json.parseToJsonElement(text).jsonObject
    }

    override suspend fun send(entry: OutboxEntry): SendResult = withContext(Dispatchers.IO) {
        val body = entry.body?.let { Json.parseToJsonElement(it).jsonObject } ?: JsonObject(emptyMap())
        val sent = entry.baseVersion?.let { JsonObject(body + ("version" to JsonPrimitive(it))) } ?: body
        val request = Request.Builder().url(url(entry.path)).header("Idempotency-Key", entry.opId)
            .method(entry.method, if (entry.method == "DELETE") null else sent.toString().toRequestBody(JSON))
            .build()
        try {
            val reply = call(request)
            when (reply.code) {
                in 200..299 -> if (reply.text.isBlank()) SendResult.Ok(null) else unwrap(entry.entity, reply.json).let { (item, related) -> SendResult.Ok(item, related) }
                404 -> if (entry.method == "DELETE") SendResult.Ok(null) else SendResult.Rejected("missing")
                409 -> if (entry.resource == null) SendResult.Rejected("conflict") else current(entry, entry.resource!!)
                else -> failure(reply)
            }
        } catch (e: IOException) {
            SendResult.Retry(e.javaClass.simpleName, offline = true)
        } catch (e: IllegalArgumentException) {
            // 호텔 와이파이의 안내 화면처럼 서버가 아닌 곳에서 온 응답. 같은 키로 다시 보낸다.
            SendResult.Retry("malformed", offline = true)
        }
    }

    /** 다시 보내도 결과가 같은 오류는 그 항목만 멈춘다. 501은 서버에 아직 없는 기능이다. */
    private fun failure(reply: Reply): SendResult = when (reply.code) {
        401 -> SendResult.SignedOut
        404 -> SendResult.Rejected("missing")
        501 -> SendResult.Rejected("http_501")
        429, in 500..599 -> SendResult.Retry("http_${reply.code}")
        else -> SendResult.Rejected(reply.text.take(2_000))
    }

    /**
     * 충돌한 항목의 최신 값. 카드, 준비물, 사진은 한 건을 읽는 주소가 서버에 없어(405, 501) 여행의 목록에서 찾는다.
     * 계정, 분류, 가게, 분류 규칙도 전체 목록에서 찾는다.
     */
    private suspend fun current(entry: OutboxEntry, resource: String): SendResult {
        val list = when (entry.entity) {
            Entities.PLAN_CARD -> "cards"
            Entities.CHECKLIST -> "checklists"
            Entities.MEDIA -> {
                val trip = tripOf(entry.entity, entry.entityId)
                return find(entry.entityId, url("media").newBuilder().apply { trip?.let { addQueryParameter("tripId", it) } }.build())
            }
            // 닫은 계정도 고칠 수 있다.
            Entities.ACCOUNT -> return find(entry.entityId, url("ledger/accounts").newBuilder().addQueryParameter("include_closed", "true").build())
            Entities.CATEGORY -> return find(entry.entityId, url("ledger/categories"))
            Entities.MERCHANT -> return find(entry.entityId, url("ledger/merchants"))
            Entities.CATEGORY_RULE -> return find(entry.entityId, url("ledger/rules"))
            else -> {
                val reply = call(Request.Builder().url(url(resource)).build())
                if (reply.code != 200) return failure(reply)
                return unwrap(entry.entity, reply.json).let { (item, related) -> SendResult.Conflict(item, related) }
            }
        }
        val trip = tripOf(entry.entity, entry.entityId) ?: return SendResult.Rejected("missing")
        return find(entry.entityId, url("trips/$trip/$list"))
    }

    private fun find(id: String, list: HttpUrl): SendResult {
        var cursor: String? = null
        do {
            val page = list.newBuilder().addQueryParameter("limit", "$PAGE_LIMIT").apply { cursor?.let { addQueryParameter("cursor", it) } }.build()
            val reply = call(Request.Builder().url(page).build())
            if (reply.code != 200) return failure(reply)
            val json = reply.json
            json["items"]?.jsonArray?.map { it.jsonObject }?.find { it.text("id") == id }?.let { return SendResult.Conflict(it) }
            val next = json.text("nextCursor")
            if (next == cursor) break
            cursor = next
        } while (cursor != null)
        return SendResult.Rejected("missing")
    }

    /** 여행의 만들기, 단건 조회, 되돌리기는 `{trip, days}`로 응답한다. */
    private fun unwrap(entity: String, json: JsonObject): Pair<JsonObject, List<Change>> {
        val trip = json["trip"]?.takeIf { entity == Entities.TRIP } ?: return json to emptyList()
        val days = json["days"]?.takeUnless { it is JsonNull }?.jsonArray.orEmpty().map { it.jsonObject }
        return trip.jsonObject to days.mapNotNull { day -> day.text("id")?.let { Change(Entities.TRIP_DAY, it, day) } }
    }

    override suspend fun changes(cursor: String?): ChangesResult = withContext(Dispatchers.IO) {
        val target = url("sync/changes").newBuilder().apply { cursor?.let { addQueryParameter("cursor", it) } }.build()
        try {
            val reply = call(Request.Builder().url(target).build())
            when (reply.code) {
                200 -> page(reply.json)
                401 -> ChangesResult.SignedOut
                // 읽을 수 없는 커서도 만료와 같이 처음부터 받는다. 커서 없이 받은 400은 다시 받아도 같다.
                400, 410 -> if (cursor == null) ChangesResult.Failed else ChangesResult.Expired
                else -> ChangesResult.Failed
            }
        } catch (_: IOException) {
            ChangesResult.Failed
        } catch (_: IllegalArgumentException) {
            ChangesResult.Failed
        } catch (_: NoSuchElementException) {
            ChangesResult.Failed
        }
    }

    private fun page(json: JsonObject) = ChangesResult.Page(
        changes = json.getValue("changes").jsonArray.map { it.jsonObject }.map { item ->
            Change(
                entity = item.getValue("entity").jsonPrimitive.content,
                id = item.getValue("id").jsonPrimitive.content,
                payload = item["data"]?.takeUnless { it is JsonNull || item["op"]?.jsonPrimitive?.contentOrNull == "delete" }?.jsonObject,
            )
        },
        nextCursor = json.getValue("nextCursor").jsonPrimitive.content,
        hasMore = json.getValue("hasMore").jsonPrimitive.boolean,
    )

    private fun call(request: Request): Reply = client.newCall(request).execute().use { Reply(it.code, it.body.string()) }

    /** `visits:batch`처럼 콜론이 든 주소가 스킴으로 읽히지 않도록 `./`를 붙인다. */
    private fun url(path: String): HttpUrl = checkNotNull(base.resolve("./" + path.trimStart('/'))) { path }

    private companion object {
        val JSON = "application/json".toMediaType()
    }
}
