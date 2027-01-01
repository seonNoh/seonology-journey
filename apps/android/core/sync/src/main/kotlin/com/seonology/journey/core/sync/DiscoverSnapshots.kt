package com.seonology.journey.core.sync

import com.seonology.journey.core.database.DiscoverSnapshotDao
import com.seonology.journey.core.database.DiscoverSnapshotRow
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import javax.inject.Inject

/** 마지막으로 받은 추천과 받은 시각(UTC 밀리초) */
data class Snapshot<T>(val value: T, val fetchedAt: Long)

/**
 * 인터넷이 없을 때 보여 줄 추천을 저장한다. 저장은 이 클래스로만 한다.
 * Google의 이름, 평점, 좌표는 약관에 따라 저장할 수 없고 Hot Pepper의 값은 24시간만 쓸 수 있어 둘 다 지우고 저장한다.
 */
class DiscoverSnapshots @Inject constructor(private val dao: DiscoverSnapshotDao) {
    suspend fun <T> save(kind: String, key: String, serializer: KSerializer<T>, value: T, now: Long = System.currentTimeMillis()) {
        val payload = ApiJson.encodeToJsonElement(serializer, value).jsonObject
        dao.save(DiscoverSnapshotRow(kind, key, withoutDisplayOnly(payload).toString(), now))
    }

    /** 저장된 것이 없거나 앱이 바뀌어 읽을 수 없으면 null이다. */
    fun <T> observe(kind: String, key: String, serializer: KSerializer<T>): Flow<Snapshot<T>?> = dao.observe(kind, key).map { row ->
        row?.let { runCatching { Snapshot(ApiJson.decodeFromString(serializer, it.payload), it.fetchedAt) }.getOrNull() }
    }

    private fun withoutDisplayOnly(payload: JsonObject) = JsonObject(
        payload.filterKeys { it !in DISPLAY_ONLY } + payload.filter { (key, value) -> key in DISPLAY_ONLY && value is JsonArray }.mapValues { JsonArray(emptyList()) },
    )

    private companion object {
        /** 화면에만 표시하는 칸. 목록은 필수 칸이라 빈 목록으로 남긴다. */
        val DISPLAY_ONLY = setOf("google", "hotpepper")
    }
}
