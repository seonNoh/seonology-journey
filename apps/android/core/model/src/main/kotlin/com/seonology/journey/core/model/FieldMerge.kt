package com.seonology.journey.core.model

import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject

/** 두 사람이 같은 항목을 고쳤을 때 칸 단위로 합친다. */
object FieldMerge {
    /** [body]는 다시 보낼 칸, [conflicts]는 둘 다 다르게 고쳐서 사람이 골라야 하는 칸이다. */
    data class Result(val body: JsonObject, val conflicts: Set<String>)

    fun merge(base: JsonObject, mine: JsonObject, theirs: JsonObject): Result {
        val conflicts = mine.keys.filterTo(linkedSetOf()) { key ->
            val now = theirs[key] ?: JsonNull
            now != (base[key] ?: JsonNull) && now != mine[key]
        }
        return Result(JsonObject(mine.filter { (key, value) -> theirs[key] != value }), conflicts)
    }

    fun overlay(server: JsonObject, mine: JsonObject): JsonObject = JsonObject(server + mine)

    fun pick(source: JsonObject, keys: Set<String>): JsonObject = JsonObject(keys.associateWith { source[it] ?: JsonNull })
}
