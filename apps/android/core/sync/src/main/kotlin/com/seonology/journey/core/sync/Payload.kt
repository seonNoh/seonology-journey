package com.seonology.journey.core.sync

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import java.time.OffsetDateTime

/* 서버가 보낸 JSON에서 열로 꺼낼 값을 읽는다. 칸이 없거나 null이면 null이다. */

internal fun parse(text: String?): JsonObject = text?.let { Json.parseToJsonElement(it).jsonObject } ?: JsonObject(emptyMap())

private fun JsonObject.value(key: String) = this[key]?.takeUnless { it is JsonNull }?.jsonPrimitive

internal fun JsonObject.text(key: String): String? = value(key)?.contentOrNull
internal fun JsonObject.int(key: String): Int? = value(key)?.intOrNull
internal fun JsonObject.long(key: String): Long? = value(key)?.longOrNull
internal fun JsonObject.double(key: String): Double? = value(key)?.doubleOrNull
internal fun JsonObject.flag(key: String): Boolean = value(key)?.booleanOrNull ?: false
internal fun JsonObject.child(key: String): JsonObject? = this[key] as? JsonObject
internal fun JsonObject.children(key: String): List<JsonObject> = (this[key] as? JsonArray)?.filterIsInstance<JsonObject>().orEmpty()
internal fun JsonObject.millis(key: String): Long? = text(key)?.let { runCatching { OffsetDateTime.parse(it).toInstant().toEpochMilli() }.getOrNull() }
internal fun JsonObject.version(): Int? = int("version")
