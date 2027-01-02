package com.seonology.journey.core.sync

import com.seonology.journey.core.model.Uuid7
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.RecordedRequest

/**
 * 운영 서버의 계약 가운데 동기화에 필요한 부분만 메모리로 흉내 낸다.
 * 만들 때 새 ID를 발급하고(요청의 `id`는 무시), 카드·준비물의 단건 조회는 405, 사진의 단건 조회는 501, `limit`이 100을 넘으면 400이다.
 * 가계부는 요청의 `id`를 그대로 쓰고, 거래와 영수증만 단건을 조회할 수 있다. 거래의 응답에는 `account_id`, `category_id`가 없다.
 * 앨범은 요청의 `id`를 그대로 쓰고 단건을 조회할 수 없다(405).
 * 장소는 [places]가 맡는다. 방문, 메뉴, 찜은 단건을 조회할 수 없고(405), 계약에 없는 칸을 보내면 400이다.
 */
class FakeJourneyServer : Dispatcher() {
    /** 종류와 번호로 찾는 현재 값 */
    val rows = linkedMapOf<Pair<String, String>, JsonObject>()
    val log = mutableListOf<String>()
    private val changed = mutableListOf<Pair<String, String>>() // 순번은 위치 + 1
    private val replies = mutableMapOf<String, MockResponse>()

    fun row(entity: String, id: String): JsonObject = rows.getValue(entity to id)
    fun all(entity: String): List<JsonObject> = rows.filterKeys { it.first == entity }.values.toList()

    /** 상대가 웹에서 고친 것처럼 값을 바꾼다. */
    fun edit(entity: String, id: String, fields: JsonObject) = store(entity, id, JsonObject(rows[entity to id].orEmpty() + fields))

    /** 상대가 지운 것처럼 없앤다. */
    fun remove(entity: String, id: String) {
        rows -= entity to id
        changed += entity to id
    }

    fun store(entity: String, id: String, value: JsonObject): JsonObject {
        val version = (rows[entity to id]?.version() ?: 0) + 1
        val hasId = entity != Entities.USER_SETTINGS && entity != Entities.HOUSEHOLD_SETTINGS && entity != Entities.PLACE_PROFILE // 설정과 메모의 JSON에는 번호가 없다
        val saved = JsonObject(value + mapOf("version" to JsonPrimitive(version)) + if (hasId) mapOf("id" to JsonPrimitive(id)) else emptyMap())
        rows[entity to id] = saved
        changed += entity to id
        return saved
    }

    @Synchronized
    override fun dispatch(request: RecordedRequest): MockResponse {
        val path = request.url.encodedPath.removePrefix("/api/v1/")
        log += "${request.method} $path"
        val key = request.headers["Idempotency-Key"]
        if (request.method != "GET") replies[key]?.let { return it }
        val reply = answer(request.method, path.split("/"), request)
        if (request.method != "GET" && reply.code < 400) replies[key!!] = reply
        return reply
    }

    private fun answer(method: String, path: List<String>, request: RecordedRequest): MockResponse {
        val body = request.body?.utf8()?.takeIf { it.isNotEmpty() }?.let(::parse) ?: JsonObject(emptyMap())
        return when {
            path == listOf("sync", "changes") -> changes(request)
            path == listOf("me", "settings") -> single(method, Entities.USER_SETTINGS, all(Entities.USER_SETTINGS).let { rows.keys.first { key -> key.first == Entities.USER_SETTINGS }.second }, body)
            path == listOf("media") -> list(Entities.MEDIA, request.url.queryParameter("tripId"), request)
            path == listOf("trips") && method == "POST" -> {
                val id = Uuid7.next()
                store(Entities.TRIP, id, JsonObject(mapOf("status" to JsonPrimitive("planning")) + (body - "id")))
                val day = Uuid7.next()
                store(Entities.TRIP_DAY, day, buildJsonObject { put("trip_id", id); put("day_number", 1); put("travel_date", body.text("start_date")) })
                json(201, detail(id))
            }
            path.size == 2 && path[0] == "trips" ->
                if (method == "GET" && Entities.TRIP to path[1] in rows) json(200, detail(path[1])) else single(method, Entities.TRIP, path[1], body)
            path.size == 4 && path[2] == "days" -> single(method, Entities.TRIP_DAY, path[3], body)
            path.size == 3 && path[0] == "trips" -> {
                val entity = if (path[2] == "cards") Entities.PLAN_CARD else Entities.CHECKLIST
                when {
                    Entities.TRIP to path[1] !in rows -> MockResponse(code = 404)
                    method == "GET" -> list(entity, path[1], request)
                    else -> json(201, store(entity, Uuid7.next(), JsonObject((body - "id") + ("trip_id" to JsonPrimitive(path[1])))))
                }
            }
            path[0] == "cards" -> if (method == "GET") MockResponse(code = 405) else single(method, Entities.PLAN_CARD, path[1], body)
            path[0] == "checklists" -> if (method == "GET") MockResponse(code = 405) else single(method, Entities.CHECKLIST, path[1], body)
            path[0] == "media" -> if (method == "GET") MockResponse(code = 501) else single(method, Entities.MEDIA, path[1], body)
            path == listOf("household", "settings") -> single(method, Entities.HOUSEHOLD_SETTINGS, "1", body)
            path[0] == "ledger" && path.size == 2 && path[1] in LEDGER -> {
                val entity = LEDGER.getValue(path[1])
                if (method == "GET") list(entity, null, request) else json(201, store(entity, body.text("id")!!, if (entity == Entities.TRANSACTION) ledger(JsonObject(emptyMap()), body) else body))
            }
            path[0] == "ledger" && path.size == 3 && path[1] in LEDGER -> {
                val entity = LEDGER.getValue(path[1])
                if (method == "GET" && entity != Entities.TRANSACTION) return MockResponse(code = 405)
                val fields = rows[entity to path[2]]?.takeIf { method == "PATCH" && entity == Entities.TRANSACTION }?.let { ledger(it, body) }
                single(method, entity, path[2], fields ?: body)
            }
            path[0] == "albums" -> albums(method, path, request, body)
            path[0] in PLACES -> places(method, path, request, body)
            path[0] == "receipts" && path.size == 2 -> single(method, Entities.RECEIPT, path[1], body)
            path[0] == "receipts" -> single(method, Entities.RECEIPT, path[1], JsonObject(mapOf("version" to body.getValue("version"), "review_state" to JsonPrimitive(path[2] + "ed"))))
            else -> MockResponse(code = 501)
        }
    }

    /** 앨범의 순서는 `media_ids`에 있다. 사진을 바꾸는 요청의 응답은 앨범 전체이다. 모르는 사진은 거절한다. */
    private fun albums(method: String, path: List<String>, request: RecordedRequest, body: JsonObject): MockResponse {
        fun ids(json: JsonObject, key: String) = (json[key] as? JsonArray).orEmpty().map { (it as JsonPrimitive).content }
        fun items(ids: List<String>) = mapOf("media_ids" to JsonArray(ids.map(::JsonPrimitive)), "item_count" to JsonPrimitive(ids.size))
        fun known(ids: List<String>) = ids.all { Entities.MEDIA to it in rows }
        val id = path.getOrNull(1)
        return when {
            id == null && method == "GET" -> list(Entities.ALBUM, request.url.queryParameter("trip"), request)
            id == null -> ids(body, "media_ids").let { ids ->
                if (!known(ids)) MockResponse(code = 400) else json(201, store(Entities.ALBUM, body.text("id")!!, JsonObject(body + items(ids) + ("created_by" to JsonPrimitive("me")))))
            }
            method == "GET" -> MockResponse(code = 405)
            path.size == 2 -> single(method, Entities.ALBUM, id, body)
            else -> {
                val saved = rows[Entities.ALBUM to id] ?: return MockResponse(code = 404)
                val add = ids(body, "add")
                if (method != "PUT" || !known(add)) return MockResponse(code = 400)
                if (body.version() != saved.version()) return MockResponse(code = 409)
                val order = ids(body, "order").withIndex().associate { it.value to it.index }
                val kept = (ids(saved, "media_ids").filter { it !in ids(body, "remove") } + add).distinct()
                json(200, edit(Entities.ALBUM, id, JsonObject(items(kept.sortedBy { order[it] ?: Int.MAX_VALUE }))))
            }
        }
    }

    /** 로그인한 사람 */
    val me get() = rows.keys.first { it.first == Entities.USER_SETTINGS }.second

    /** [id]로 만든 방문을 이미 있는 다른 방문과 합친다. */
    var mergedVisit: String? = null

    private fun places(method: String, path: List<String>, request: RecordedRequest, body: JsonObject): MockResponse {
        val id = path.getOrNull(1)
        fun query(name: String) = request.url.queryParameter(name)
        fun unknown(vararg known: String) = (body.keys - known.toSet()).isNotEmpty()
        val list = JsonArray(emptyList())
        return when {
            path[0] == "places" && id == null && method == "POST" -> {
                val saved = body.text("catalog_id") ?: body.text("id")!!
                val fields = rows[Entities.PLACE to saved]
                    ?: JsonObject(body - "memo" - "tags" + mapOf("name" to buildJsonObject { put("original", body.text("name")) }, "source" to JsonPrimitive("user")))
                store(Entities.PLACE, saved, fields)
                if ("memo" in body) store(Entities.PLACE_PROFILE, saved, buildJsonObject { put("place_id", saved); put("memo", body.text("memo")) })
                json(201, savedPlace(saved))
            }
            path[0] == "places" && id != null -> when {
                Entities.PLACE to id !in rows -> MockResponse(code = 404)
                method == "GET" -> json(200, buildJsonObject { put("place", savedPlace(id)); put("stats", JsonObject(emptyMap())); put("visits", list) })
                unknown("profile_version", "alias", "memo", "tags", "cuisine", "cover_media_id", "hidden") -> MockResponse(code = 400)
                body.int("profile_version") != rows[Entities.PLACE_PROFILE to id]?.version() -> MockResponse(code = 409)
                else -> {
                    edit(Entities.PLACE_PROFILE, id, JsonObject(body - "profile_version" + ("place_id" to JsonPrimitive(id))))
                    json(200, savedPlace(id))
                }
            }
            path[0] == "visits" && id == null && method == "GET" -> found(
                all(Entities.VISIT).filter { visit ->
                    (query("place") == null || visit.text("place_id") == query("place")) && (query("from") == null || visit.text("visited_on")!! in query("from")!!..query("to")!!)
                }.map(::visit),
            )
            path[0] == "visits" && id == null -> {
                val saved = mergedVisit ?: body.text("id")!!
                store(Entities.VISIT, saved, JsonObject(rows[Entities.VISIT to saved].orEmpty() + body + mapOf("visited_on" to JsonPrimitive(body.text("arrived_at")!!.take(10)))))
                json(201, visit(row(Entities.VISIT, saved)))
            }
            path[0] == "visits" && path.size == 3 && path[2] == "rating" -> {
                if (unknown("stars", "again", "comment")) return MockResponse(code = 400)
                val saved = rows[Entities.VISIT to id!!] ?: return MockResponse(code = 404)
                val mine = JsonObject(body + ("user_sub" to JsonPrimitive(me)))
                edit(Entities.VISIT, id, JsonObject(mapOf("ratings" to JsonArray(saved.children("ratings").filter { it.text("user_sub") != me } + mine))))
                json(200, visit(row(Entities.VISIT, id)))
            }
            path[0] == "visits" && path.size == 3 -> when {
                unknown("id", "name", "name_ko", "price", "receipt_item_id", "media_id") -> MockResponse(code = 400)
                Entities.VISIT to id!! !in rows -> MockResponse(code = 404)
                else -> json(201, store(Entities.VISIT_DISH, body.text("id")!!, JsonObject(body + mapOf("visit_id" to JsonPrimitive(id), "liked_by" to list, "disliked_by" to list))))
            }
            path[0] == "dishes" && method == "PATCH" && "verdict" in body -> {
                val verdict = JsonArray(listOf(JsonPrimitive(me)))
                val value = body.int("verdict")
                single(method, Entities.VISIT_DISH, id!!, JsonObject(body - "verdict" + mapOf("liked_by" to if (value == 1) verdict else list, "disliked_by" to if (value == -1) verdict else list)))
            }
            path[0] == "wishes" && id == null && method == "GET" ->
                found(all(Entities.WISH_PLACE).filter { (it.text("archived_at") != null) == (query("archived") == "true") })
            path[0] == "wishes" && id == null ->
                if (unknown("id", "place_id", "trip_id", "reason", "source_url", "tags")) MockResponse(code = 400)
                else json(201, store(Entities.WISH_PLACE, body.text("id")!!, JsonObject(body + mapOf("added_by" to JsonPrimitive(me), "liked_by" to JsonArray(listOf(JsonPrimitive(me))), "notify_nearby" to JsonPrimitive(true), "archived_at" to JsonNull))))
            path[0] == "wishes" && method == "PATCH" -> {
                val others = (rows[Entities.WISH_PLACE to id!!]?.get("liked_by") as? JsonArray).orEmpty().filter { it != JsonPrimitive(me) }
                single(
                    method, Entities.WISH_PLACE, id,
                    JsonObject(
                        body - "liked" - "archived" + buildMap {
                            if ("liked" in body) put("liked_by", JsonArray(if (body.flag("liked")) others + JsonPrimitive(me) else others))
                            if ("archived" in body) put("archived_at", if (body.flag("archived")) JsonPrimitive("2027-01-05T00:00:00Z") else JsonNull)
                        },
                    ),
                )
            }
            path[0] == "private-zones" && id == null -> json(201, store(Entities.PRIVATE_ZONE, body.text("id")!!, body))
            method == "GET" -> MockResponse(code = 405)
            else -> single(method, mapOf("visits" to Entities.VISIT, "dishes" to Entities.VISIT_DISH, "wishes" to Entities.WISH_PLACE, "private-zones" to Entities.PRIVATE_ZONE).getValue(path[0]), id!!, body)
        }
    }

    /** 장소의 응답에는 메모의 칸과 `profile_version`이 함께 들어 있다. */
    private fun savedPlace(id: String): JsonObject {
        val profile = rows[Entities.PLACE_PROFILE to id].orEmpty().filterKeys { it != "place_id" && it != "id" && it != "version" && it != "cover_media_id" }
        return JsonObject(row(Entities.PLACE, id) + profile + ("profile_version" to (rows[Entities.PLACE_PROFILE to id]?.get("version") ?: JsonNull)))
    }

    private fun visit(row: JsonObject) = JsonObject(row + ("dishes" to JsonArray(all(Entities.VISIT_DISH).filter { it.text("visit_id") == row.text("id") })))
    private fun found(items: List<JsonObject>) = json(200, buildJsonObject { put("items", JsonArray(items)); put("nextCursor", JsonNull) })

    /** 엔 거래의 계정별, 분류별 금액을 서버처럼 만든다. 고친 칸만 돌려준다. */
    private fun ledger(saved: JsonObject, body: JsonObject): JsonObject {
        val now = JsonObject(saved + body)
        val total = now.child("total")!!.long("minor")!!
        val sign = if (now.text("type") == "expense") 1 else -1
        fun row(key: String, id: String, minor: Long) = buildJsonObject {
            put("id", Uuid7.next())
            put(key, id)
            put("amount_minor", minor)
            put("base_minor_jpy", minor)
            if (key == "category_id") put("currency", "JPY") else put("amount_state", "final")
        }
        val account = body.text("account_id") ?: saved.children("entries").singleOrNull()?.text("account_id")
        val category = body.text("category_id") ?: saved.children("splits").singleOrNull()?.text("category_id")
        return JsonObject(
            body - "account_id" - "category_id" + buildMap {
                put("base_minor_jpy", JsonPrimitive(total))
                put("booked_on", JsonPrimitive(now.text("occurred_at")!!.take(10)))
                if (account != null) put("entries", JsonArray(listOf(row("account_id", account, -sign * total))))
                val split = body.children("splits")
                if (split.isNotEmpty()) put("splits", JsonArray(split.map { row("category_id", it.text("category_id")!!, it.long("amount_minor")!!) }))
                else if (category != null) put("splits", JsonArray(listOf(row("category_id", category, sign * total))))
            },
        )
    }

    private fun detail(trip: String) = buildJsonObject {
        put("trip", row(Entities.TRIP, trip))
        put("days", JsonArray(all(Entities.TRIP_DAY).filter { it.text("trip_id") == trip }))
    }

    private fun single(method: String, entity: String, id: String, body: JsonObject): MockResponse {
        val saved = rows[entity to id] ?: return MockResponse(code = 404)
        return when (method) {
            "GET" -> json(200, saved)
            "DELETE" -> {
                remove(entity, id)
                MockResponse(code = 204)
            }
            else -> if (body.version() != saved.version()) MockResponse(code = 409) else json(200, edit(entity, id, JsonObject(body - "version")))
        }
    }

    private fun list(entity: String, trip: String?, request: RecordedRequest): MockResponse {
        val limit = request.url.queryParameter("limit")?.toInt() ?: 50
        if (limit > 100) return MockResponse(code = 400)
        val from = request.url.queryParameter("cursor")?.toInt() ?: 0
        val found = all(entity).filter { trip == null || it.text("trip_id") == trip }
        return json(200, buildJsonObject {
            put("items", JsonArray(found.drop(from).take(limit)))
            put("nextCursor", if (from + limit < found.size) JsonPrimitive("${from + limit}") else JsonNull)
        })
    }

    private fun changes(request: RecordedRequest): MockResponse {
        val from = request.url.queryParameter("cursor")?.toInt()
        val keys = if (from == null) rows.keys.toList() else changed.drop(from).distinct()
        return json(200, buildJsonObject {
            put("changes", JsonArray(keys.map { key ->
                val row = rows[key]
                buildJsonObject {
                    put("entity", key.first)
                    put("id", key.second)
                    put("op", if (row == null) "delete" else "upsert")
                    put("data", row ?: JsonNull)
                }
            }))
            put("nextCursor", "${changed.size}")
            put("hasMore", false)
        })
    }

    private fun json(code: Int, body: JsonObject) = MockResponse(code = code, body = body.toString())

    private companion object {
        val PLACES = setOf("places", "visits", "dishes", "wishes", "private-zones")
        val LEDGER = mapOf(
            "transactions" to Entities.TRANSACTION, "accounts" to Entities.ACCOUNT, "categories" to Entities.CATEGORY,
            "merchants" to Entities.MERCHANT, "rules" to Entities.CATEGORY_RULE,
        )
    }
}
