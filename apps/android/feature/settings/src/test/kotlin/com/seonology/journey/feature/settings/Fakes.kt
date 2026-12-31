package com.seonology.journey.feature.settings

import android.content.Context
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.sync.Change
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.PlanCardStore
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.TripStore
import com.seonology.journey.core.sync.UserSettingsStore
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.robolectric.RuntimeEnvironment

internal fun json(text: String): JsonObject = Json.parseToJsonElement(text).jsonObject

/** 서버 대신 정해 둔 답을 돌려준다. 받은 요청은 [sent]에 남는다. */
internal class FakeServer : SyncApi {
    val sent = mutableListOf<OutboxEntry>()
    var answer: (OutboxEntry) -> SendResult = { SendResult.Ok(null) }
    var changes: ChangesResult = ChangesResult.Page(emptyList(), "c-1", false)

    override suspend fun send(entry: OutboxEntry): SendResult {
        sent += entry
        return answer(entry)
    }

    override suspend fun changes(cursor: String?): ChangesResult = changes
}

/** 실제 Room과 실제 동기화 엔진 */
internal class Fixtures {
    val context: Context = RuntimeEnvironment.getApplication()
    val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    val server = FakeServer()
    val transactor = Transactor { block -> db.withWriteTransaction { block() } }
    val trips = TripStore(db.trips())
    val engine = SyncEngine(transactor, db.outbox(), db.sync(), server, setOf(trips, PlanCardStore(db.planCards()), UserSettingsStore(db.userSettings())))
    var syncs = 0

    suspend fun trip(id: String, title: String = id) =
        trips.put(id, json("""{"title":"$title","start_date":"2027-01-10","end_date":"2027-01-12","status":"planning","version":3}"""))

    companion object {
        fun settings(theme: String = "system", notify: String = "{}", version: Int = 1) = json(
            """{"locale":"ko","theme":"$theme","hide_amounts":false,"ledger_lock":false,"notify":$notify,"capture_packages":[],"nearby_enabled":false,
            "track_mode":"off","version":$version,"quiet_from":null,"quiet_to":null}""",
        )

        fun changed(vararg changes: Change) = ChangesResult.Page(changes.toList(), "c-2", false)
    }
}

/** 다른 스레드의 흐름이 값을 바꿀 때까지 기다린다. */
internal suspend fun waitUntil(what: String, condition: suspend () -> Boolean) = try {
    withTimeout(10_000) { while (!condition()) delay(10) }
} catch (e: Exception) {
    throw AssertionError("기다린 조건이 오지 않음: $what", e)
}
