package com.seonology.journey.core.sync

import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TransactionRow
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import javax.inject.Inject

/** 새 항목 종류를 추가할 때 이 파일을 본보기로 쓴다. */
class TransactionStore @Inject constructor(private val dao: TransactionDao) : EntityStore {
    override val entity = "transaction"

    override suspend fun get(id: String): JsonObject? = dao.find(id)?.let { parse(it.payload) }

    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        TransactionRow(
            id = id,
            type = payload.text("type") ?: "expense",
            status = payload.text("status") ?: "confirmed",
            bookedOn = payload.text("booked_on").orEmpty(),
            baseMinorJpy = payload["base_minor_jpy"]?.jsonPrimitive?.longOrNull ?: 0,
            merchant = payload.text("merchant_text"),
            categoryId = payload["splits"]?.jsonArray?.firstOrNull()?.jsonObject?.text("category_id"),
            tripId = payload.text("trip_id"),
            private = payload.text("visibility") == "private",
            payload = payload.toString(),
        ),
    )

    override suspend fun delete(id: String) = dao.delete(id)
}
