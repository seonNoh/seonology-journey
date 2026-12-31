package com.seonology.journey.core.sync

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.Checklist
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.net.UnknownHostException

/** 실제 Room, 실제 HTTP 요청, 앱과 같은 연결 설정으로 저장부터 전송까지 확인한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class OfflineSyncTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val journey = FakeJourneyServer()
    private val server = MockWebServer()
    private var airplane = false
    private var signedIn = true
    private var clock = 1_000_000L
    private lateinit var engine: SyncEngine

    private val tokens = object : TokenSource {
        override suspend fun current() = "token".takeIf { signedIn }
        override suspend fun refresh(rejected: String?): String? = null
    }

    @Before
    fun start() {
        server.dispatcher = journey
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val client: OkHttpClient = NetworkModule.client(tokens, base).newBuilder()
            .addInterceptor { if (airplane) throw UnknownHostException("airplane mode") else it.proceed(it.request()) }.build()
        val stores = setOf(
            TripStore(db.trips()), TripDayStore(db.tripDays()), PlanCardStore(db.planCards()), ChecklistStore(db.checklists()),
            ChecklistTemplateStore(db.checklistTemplates()), MediaStore(db.media()), UserSettingsStore(db.userSettings()), NotificationStore(db.notifications()),
        )
        engine = SyncEngine(
            Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), SyncModule.api(client, base, stores), stores,
            onRenamed = { if (it.entity == Entities.TRIP) db.uploads().moveTrip(it.temporary, it.id) },
        ) { clock }
    }

    @After
    fun stop() {
        server.close()
        db.close()
    }

    private fun json(text: String): JsonObject = parse(text)

    /** 서버에 여행 하나와 카드를 만들고 휴대폰이 모두 받은 상태로 시작한다. */
    private suspend fun seed(cards: Int) {
        journey.store(Entities.TRIP, "trip", json("""{"title":"교토","status":"planning","start_date":"2027-01-10","end_date":"2027-01-12"}"""))
        repeat(cards) { journey.store(Entities.PLAN_CARD, "card$it", json("""{"trip_id":"trip","category":"dining","title":"식사 $it","notes":null,"sort_order":$it}""")) }
        assertEquals(SyncOutcome.Done, engine.run())
        journey.log.clear()
    }

    private suspend fun problems() = db.outbox().observeProblems().first()
    private suspend fun waiting() = db.outbox().observeWaiting().first()

    @Test
    fun `비행기 모드에서 고친 카드 10개를 연결된 뒤 모두 보낸다`() = runBlocking {
        seed(10)
        airplane = true
        repeat(10) { engine.save(Edits.updateCard("card$it", json("""{"title":"수정 $it"}"""))) }
        assertTrue(engine.run() is SyncOutcome.RetryIn)
        assertEquals(10, waiting())
        assertEquals(List(10) { "수정 $it" }, db.planCards().observe("trip").first().map { it.title }) // 화면에는 바로 보인다
        assertTrue(journey.log.isEmpty())

        airplane = false
        // 처음 시도했던 카드만 정해진 시각에 다시 보내고 나머지는 바로 보낸다.
        val wait = engine.run() as SyncOutcome.RetryIn
        clock += wait.millis
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(0, waiting())
        assertEquals(10, journey.log.count { it.startsWith("PATCH cards/") })
        assertEquals(List(10) { "수정 $it" }, journey.all(Entities.PLAN_CARD).map { it.text("title") })
        assertTrue(problems().isEmpty())
    }

    @Test
    fun `같은 칸을 함께 고치면 두 값을 모두 남기고 고른 값을 보낸다`() = runBlocking {
        seed(2)
        engine.save(Edits.updateCard("card0", json("""{"title":"내 제목"}""")))
        engine.save(Edits.updateCard("card1", json("""{"title":"다른 카드"}""")))
        journey.edit(Entities.PLAN_CARD, "card0", json("""{"title":"상대 제목"}"""))
        assertEquals(SyncOutcome.Done, engine.run())

        val conflict = problems().single()
        assertEquals(OutboxEntry.CONFLICT, conflict.state)
        assertEquals("내 제목", parse(conflict.body).text("title"))
        assertEquals("상대 제목", parse(conflict.theirs).text("title"))
        assertEquals("내 제목", db.planCards().find("card0")?.title)
        assertEquals("상대 제목", journey.row(Entities.PLAN_CARD, "card0").text("title"))
        assertEquals("다른 카드", journey.row(Entities.PLAN_CARD, "card1").text("title")) // 다른 카드는 막지 않는다

        engine.choose(conflict.opId, "card0", keepMine = true)
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("내 제목", journey.row(Entities.PLAN_CARD, "card0").text("title"))
        assertTrue(problems().isEmpty())
    }

    @Test
    fun `다른 칸을 고치면 두 번째 쪽에 있는 카드도 자동으로 합친다`() = runBlocking {
        seed(150)
        engine.save(Edits.updateCard("card120", json("""{"notes":"창가 자리"}""")))
        journey.edit(Entities.PLAN_CARD, "card120", json("""{"title":"저녁"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        val merged = journey.row(Entities.PLAN_CARD, "card120")
        assertEquals(listOf("저녁", "창가 자리", "3"), listOf(merged.text("title"), merged.text("notes"), merged.text("version")))
        assertEquals("저녁", db.planCards().find("card120")?.title)
        assertEquals(
            listOf("PATCH cards/card120", "GET trips/trip/cards", "GET trips/trip/cards", "PATCH cards/card120", "GET sync/changes"),
            journey.log,
        )
    }

    @Test
    fun `준비물, 사진, 여행, 일차, 설정의 충돌도 합친다`() = runBlocking {
        seed(0)
        journey.store(Entities.CHECKLIST, "check", json("""{"trip_id":"trip","group_name":"packing","title":"여권","is_checked":false}"""))
        journey.store(Entities.MEDIA, "photo", json("""{"trip_id":"trip","media_type":"photo","is_favorite":false,"card_id":null}"""))
        journey.store(Entities.TRIP_DAY, "day", json("""{"trip_id":"trip","day_number":1,"travel_date":"2027-01-10","region_label":null,"daily_note":null}"""))
        journey.store(Entities.USER_SETTINGS, SUB, json("""{"locale":"ko","theme":"system"}"""))
        engine.run()

        engine.save(Edits.updateChecklist("check", json("""{"is_checked":true}""")))
        engine.save(Edits.updateMedia("photo", json("""{"is_favorite":true}""")))
        engine.save(Edits.updateDay("trip", "day", json("""{"daily_note":"비 예보"}""")))
        engine.save(Edits.updateTrip("trip", json("""{"title":"교토 여행"}""")))
        engine.save(Edits.updateSettings(SUB, json("""{"theme":"dark"}""")))
        journey.edit(Entities.CHECKLIST, "check", json("""{"title":"여권 사본"}"""))
        journey.edit(Entities.MEDIA, "photo", json("""{"card_id":"c"}"""))
        journey.edit(Entities.TRIP_DAY, "day", json("""{"region_label":"기온"}"""))
        journey.edit(Entities.TRIP, "trip", json("""{"status":"ongoing"}"""))
        journey.edit(Entities.USER_SETTINGS, SUB, json("""{"locale":"ja"}"""))
        assertEquals(SyncOutcome.Done, engine.run())

        assertTrue(problems().isEmpty())
        assertEquals(0, waiting())
        fun values(entity: String, id: String, vararg keys: String) = keys.map { journey.row(entity, id).text(it) }
        assertEquals(listOf("true", "여권 사본"), values(Entities.CHECKLIST, "check", "is_checked", "title"))
        assertEquals(listOf("true", "c"), values(Entities.MEDIA, "photo", "is_favorite", "card_id"))
        assertEquals(listOf("비 예보", "기온"), values(Entities.TRIP_DAY, "day", "daily_note", "region_label"))
        assertEquals(listOf("교토 여행", "ongoing"), values(Entities.TRIP, "trip", "title", "status"))
        assertEquals(listOf("dark", "ja"), values(Entities.USER_SETTINGS, SUB, "theme", "locale"))
        assertEquals("교토 여행", db.trips().find("trip")?.title)
        assertFalse(journey.log.any { it == "GET cards/check" || it == "GET checklists/check" || it == "GET media/photo" })
    }

    @Test
    fun `서버에서 지워진 카드의 수정은 거절로 남고 반복하지 않는다`() = runBlocking {
        seed(1)
        engine.save(Edits.updateCard("card0", json("""{"title":"수정"}""")))
        journey.rows -= Entities.PLAN_CARD to "card0"
        engine.run()
        assertEquals(listOf(OutboxEntry.REJECTED to "missing"), problems().map { it.state to it.lastError })
        journey.log.clear()
        engine.run()
        assertEquals(listOf("GET sync/changes"), journey.log)
    }

    @Test
    fun `인터넷 없이 만든 여행과 카드는 서버의 번호로 바뀌고 이어지는 수정도 그 번호로 보낸다`() = runBlocking {
        airplane = true
        val trip = Edits.createTrip(json("""{"title":"오사카","start_date":"2027-02-01","end_date":"2027-02-03"}"""))
        val card = Edits.createCard(trip.id, json("""{"category":"dining","title":"점심","details":{"category":"dining"}}"""))
        val check = Edits.createChecklist(trip.id, json("""{"group_name":"packing","title":"충전기"}"""))
        listOf(trip, card, check).forEach { engine.save(it) }
        db.uploads().save(UploadItem("upload", "media", "original", "file:///a", "{}", 1, false, false, createdAt = 1, tripId = trip.id))
        engine.run()
        // 보내기 전의 자료도 API 모델로 읽을 수 있다.
        assertEquals("오사카", ApiJson.decodeFromString<Trip>(db.trips().find(trip.id)!!.payload).title)
        assertEquals(trip.id, ApiJson.decodeFromString<PlanCard>(db.planCards().find(card.id)!!.payload).tripId)
        assertEquals("충전기", ApiJson.decodeFromString<Checklist>(db.checklists().find(check.id)!!.payload).title)
        assertNull(db.uploads().next(wifi = true, charging = true)) // 여행을 보내기 전에는 사진을 올리지 않는다

        airplane = false
        clock += 60_000
        engine.save(Edits.updateCard(card.id, json("""{"notes":"예약함"}""")))
        assertEquals(SyncOutcome.Done, engine.run())

        val tripId = journey.all(Entities.TRIP).single().text("id")!!
        val cardId = journey.all(Entities.PLAN_CARD).single().text("id")!!
        assertNotEquals(trip.id, tripId)
        assertEquals(listOf("POST trips", "POST trips/$tripId/cards", "POST trips/$tripId/checklists", "GET sync/changes"), journey.log)
        assertEquals(listOf(tripId), db.trips().observeAll().first().map { it.id })
        assertEquals(listOf(cardId), db.planCards().observe(tripId).first().map { it.id })
        assertEquals("예약함", journey.row(Entities.PLAN_CARD, cardId).text("notes"))
        assertEquals(1, db.checklists().observe(tripId).first().size)
        assertEquals(listOf("2027-02-01"), db.tripDays().observe(tripId).first().map { it.travelDate })
        assertEquals(tripId, db.uploads().next(wifi = true, charging = true)?.tripId)
        assertEquals(mapOf(trip.id to tripId, card.id to cardId), engine.idAliases.first() - check.id)

        // 임시 번호로 열어 둔 화면에서 저장해도 서버의 번호로 보낸다.
        journey.log.clear()
        engine.save(Edits.updateCard(card.id, json("""{"title":"저녁"}""")))
        engine.save(Edits.createCard(trip.id, json("""{"category":"etc","title":"산책","details":{"category":"etc"}}""")))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("PATCH cards/$cardId", "POST trips/$tripId/cards", "GET sync/changes"), journey.log)
        assertEquals("저녁", db.planCards().find(cardId)?.title)
        assertEquals(2, db.planCards().observe(tripId).first().size)
        assertTrue(problems().isEmpty())
    }

    @Test
    fun `만들기의 응답을 받지 못해도 한 번만 만들어지고 그사이의 수정은 서버의 번호로 보낸다`() = runBlocking {
        seed(0)
        val card = Edits.createCard("trip", json("""{"category":"etc","title":"산책","details":{"category":"etc"}}"""))
        engine.save(card)
        val lost = db.outbox().forEntity(card.id).single()
        // 서버는 처리했지만 휴대폰은 응답을 받지 못한 상태를 만든다.
        SyncModule.api(NetworkModule.client(tokens, ApiBase(server.url("/api/v1/").toString())), ApiBase(server.url("/api/v1/").toString()), emptySet()).send(lost)
        airplane = true
        engine.run()
        engine.save(Edits.updateCard(card.id, json("""{"title":"긴 산책"}""")))
        airplane = false
        clock += 60_000
        assertEquals(SyncOutcome.Done, engine.run())
        val saved = journey.all(Entities.PLAN_CARD).single()
        assertEquals("긴 산책", saved.text("title"))
        assertEquals(listOf(saved.text("id")), db.planCards().observe("trip").first().map { it.id })
        assertEquals("PATCH cards/${saved.text("id")}", journey.log.last { it.startsWith("PATCH") })
    }

    @Test
    fun `서버가 보내는 여덟 종류를 모두 저장하고 삭제도 반영한다`() = runBlocking {
        seed(1)
        journey.store(Entities.TRIP_DAY, "day", json("""{"trip_id":"trip","day_number":1,"travel_date":"2027-01-10"}"""))
        journey.store(Entities.CHECKLIST, "check", json("""{"trip_id":"trip","group_name":"packing","title":"여권","is_checked":true}"""))
        journey.store(Entities.CHECKLIST_TEMPLATE, "template", json("""{"name":"겨울","items":[],"season":"winter"}"""))
        journey.store(Entities.MEDIA, "photo", json("""{"trip_id":"trip","media_type":"photo","taken_at":"2027-01-10T09:00:00+09:00","created_at":"2027-01-11T00:00:00Z","is_favorite":true}"""))
        journey.store(
            Entities.USER_SETTINGS, SUB,
            json("""{"locale":"ja","theme":"dark","hide_amounts":false,"ledger_lock":false,"notify":{},"capture_packages":[],"nearby_enabled":false,"track_mode":"off"}"""),
        )
        journey.store(Entities.NOTIFICATION, "notice", json("""{"kind":"trip.changed","params":{},"created_at":"2027-01-10T00:00:00Z","read_at":null}"""))
        journey.store("place", "later", json("""{"name":"다음 단계의 종류"}"""))
        assertEquals(SyncOutcome.Done, engine.run())

        assertEquals("교토", db.trips().find("trip")?.title)
        assertEquals("dining", db.planCards().find("card0")?.category)
        assertEquals(1, db.tripDays().find("day")?.dayNumber)
        assertEquals(true, db.checklists().find("check")?.isChecked)
        assertEquals("winter", db.checklistTemplates().find("template")?.season)
        assertEquals(1_799_539_200_000, db.media().find("photo")?.takenAtMs)
        assertEquals("trip.changed", db.notifications().find("notice")?.kind)
        val settings = db.userSettings().observe().first()!!
        assertEquals(listOf(SUB, "ja", "dark"), listOf(settings.id, settings.locale, settings.theme))
        assertEquals(UserSettings.Theme.DARK, ApiJson.decodeFromString<UserSettings>(settings.payload).theme)

        engine.save(Edits.updateSettings(SUB, json("""{"theme":"light"}""")))
        journey.rows -= Entities.MEDIA to "photo"
        journey.edit(Entities.TRIP, "trip", json("""{"title":"교토 2"}"""))
        engine.run()
        assertEquals("light", journey.row(Entities.USER_SETTINGS, SUB).text("theme"))
        assertEquals("light", db.userSettings().observe().first()?.theme)
        assertEquals("교토 2", db.trips().find("trip")?.title)
    }

    @Test
    fun `로그인이 풀려도 자료와 대기열을 지우지 않고 다시 로그인하면 이어서 보낸다`() = runBlocking {
        seed(3)
        engine.save(Edits.updateCard("card0", json("""{"title":"수정"}""")))
        signedIn = false
        server.dispatcher = object : mockwebserver3.Dispatcher() {
            override fun dispatch(request: mockwebserver3.RecordedRequest) =
                if (request.headers["Authorization"] == null) mockwebserver3.MockResponse(code = 401) else journey.dispatch(request)
        }
        assertEquals(SyncOutcome.SignedOut, engine.run())
        assertEquals(1, waiting())
        assertEquals(listOf("수정", "식사 1", "식사 2"), db.planCards().observe("trip").first().map { it.title })

        signedIn = true
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("수정", journey.row(Entities.PLAN_CARD, "card0").text("title"))
    }

    private companion object {
        /** Keycloak이 외부 계정에 주는 UUID가 아닌 식별자 */
        const val SUB = "f:journey:someone"
    }
}
