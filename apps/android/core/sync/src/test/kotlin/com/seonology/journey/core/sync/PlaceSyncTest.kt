package com.seonology.journey.core.sync

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.PrivateZone
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitDish
import com.seonology.journey.api.model.WishPlace
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.VisitBatchRow
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.net.UnknownHostException

/** 실제 Room과 실제 HTTP 요청으로 장소, 방문, 찜의 저장, 충돌, 삭제를 확인한다. 좌표와 이름은 모두 지어낸 값이다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PlaceSyncTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val journey = FakeJourneyServer()
    private val server = MockWebServer()
    private var airplane = false
    private lateinit var engine: SyncEngine
    private lateinit var places: PlaceStore

    private val tokens = object : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    @Before
    fun start() {
        server.dispatcher = journey
        server.start()
        places = PlaceStore(db.places())
        engine = engine(
            setOf(
                TripStore(db.trips()), TripDayStore(db.tripDays()), PlanCardStore(db.planCards()), UserSettingsStore(db.userSettings()), places,
                PlaceProfileStore(db.placeProfiles()), VisitStore(db.visits(), db.places(), db.userSettings()), VisitDishStore(db.visitDishes(), db.userSettings()),
                WishPlaceStore(db.wishPlaces(), db.userSettings()), PrivateZoneStore(db.privateZones()),
            ),
        )
        journey.store(Entities.USER_SETTINGS, "me", json("""{"locale":"ko"}"""))
    }

    private fun engine(stores: Set<EntityStore>): SyncEngine {
        val base = ApiBase(server.url("/api/v1/").toString())
        val client: OkHttpClient = NetworkModule.client(tokens, base).newBuilder()
            .addInterceptor { if (airplane) throw UnknownHostException("airplane mode") else it.proceed(it.request()) }.build()
        return SyncModule.engine(
            Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), db.uploads(), db.receiptUploads(), db.visitBatches(),
            db.albums(), db.trackPoints(), db.trackBatches(), db.scanItems(),
            SyncModule.api(client, base, stores), stores,
        )
    }

    @After
    fun stop() {
        server.close()
        db.close()
    }

    private fun json(text: String): JsonObject = parse(text)
    private suspend fun problems() = db.outbox().observeProblems().first()
    private suspend fun profile(id: String = PLACE) = parse(db.placeProfiles().find(id)?.payload)
    private suspend fun visit(id: String = VISIT) = parse(db.visits().find(id)!!.payload)
    private suspend fun wish(id: String = WISH) = parse(db.wishPlaces().find(id)!!.payload)
    private suspend fun dish(id: String = DISH) = parse(db.visitDishes().find(id)!!.payload)
    private fun JsonObject.people(key: String) = (this[key] as JsonArray).map { (it as JsonPrimitive).contentOrNull }

    private suspend fun sync() {
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(emptyList<OutboxEntry>(), problems())
    }

    /** 거절된 것으로 바꾼 뒤 버린다. */
    private suspend fun discard(id: String) {
        val entry = db.outbox().forEntity(id).last()
        db.outbox().save(entry.copy(state = OutboxEntry.REJECTED))
        engine.discard(entry.opId, id)
    }

    private fun storePlace(id: String = PLACE, name: String = "시험 식당") = journey.store(
        Entities.PLACE, id,
        json("""{"source":"overture","name":{"original":"$name","ko":null,"ja":"テスト食堂"},"category":"restaurant","country_code":"JP","area_code":"01000","geom":{"lat":10.5,"lng":20.5},
            "alias":null,"memo":null,"tags":[],"hidden":false,"visit_count":1,"again_by":[],"wished":false}"""),
    )

    /** 장소 하나와 메모, 방문, 메뉴, 찜을 모두 받은 상태로 시작한다. */
    private suspend fun seed(profile: Boolean = true) {
        storePlace()
        if (profile) journey.store(Entities.PLACE_PROFILE, PLACE, json("""{"place_id":"$PLACE","alias":"단골","memo":null,"tags":["점심"],"cuisine":null,"cover_media_id":"m1","hidden":false}"""))
        journey.store(
            Entities.VISIT, VISIT,
            json("""{"place_id":"$PLACE","place_name":"시험 식당","state":"suggested","source":"photo","arrived_at":"2027-01-05T12:00:00+09:00","timezone":"Asia/Tokyo","visited_on":"2027-01-05",
                "area_code":"01000","visitors":["me"],"candidates":[],"ratings":[{"user_sub":"partner","stars":4,"again":1}],"dishes":[],"media_count":3,"note":null,"spent_minor_jpy":null}"""),
        )
        journey.store(Entities.VISIT_DISH, DISH, json("""{"visit_id":"$VISIT","name":"미소 라멘","price":{"minor":950,"currency":"JPY"},"liked_by":["partner"],"disliked_by":[]}"""))
        journey.store(
            Entities.WISH_PLACE, WISH,
            json("""{"place_id":"$PLACE","trip_id":null,"added_by":"partner","liked_by":["partner"],"reason":null,"tags":[],"notify_nearby":true,"archived_at":null,"created_at":"2027-01-01T00:00:00Z"}"""),
        )
        sync()
        journey.log.clear()
    }

    @Test
    fun `여섯 종류를 받아 열에 나누어 저장한다`() = runBlocking {
        seed()
        journey.store(Entities.PRIVATE_ZONE, ZONE, json("""{"label":"집","geom":{"lat":1.5,"lng":2.5},"radius_m":300}"""))
        sync()
        val place = db.places().observe(PLACE).first()!!
        assertEquals(listOf("시험 식당", "テスト食堂", "restaurant", "01000", 10.5), place.place.run { listOf(name, nameJa, category, areaCode, lat) })
        assertEquals("단골" to WISH, place.alias to place.wishId)
        assertEquals(listOf("suggested", "2027-01-05", PLACE, null), db.visits().find(VISIT)!!.run { listOf(state, visitedOn, placeId, spentMinorJpy) })
        assertEquals(950L to "JPY", db.visitDishes().find(DISH)!!.let { it.priceMinor to it.currency })
        assertEquals(300, db.privateZones().all().single().radiusM)

        journey.rows -= Entities.VISIT to VISIT
        journey.edit(Entities.PLACE, PLACE, json("{}"))
        db.sync().saveState(db.sync().state()!!.copy(entities = "trip")) // 앱을 올린 직후처럼 처음부터 받는다
        sync()
        assertNull(db.visits().find(VISIT))
        assertNull(db.visitDishes().find(DISH)) // 방문과 함께 지워진다
    }

    // F1
    @Test
    fun `장소와 메모의 번호가 같아도 보내지 않은 메모가 장소에 섞이지 않는다`() = runBlocking {
        seed()
        airplane = true
        engine.save(PlaceEdits.updateProfile(PLACE, json("""{"alias":"비 오는 날","memo":"창가"}""")))
        // 보내기에 실패해 대기하는 동안 장소만 새로 온다.
        val waiting = db.outbox().forEntity(PLACE).single()
        db.outbox().save(waiting.copy(nextAttemptAt = Long.MAX_VALUE))
        airplane = false
        repeat(4) { journey.edit(Entities.PLACE, PLACE, json("""{"phone":"$it"}""")) }
        engine.run()

        val place = parse(db.places().find(PLACE)!!.payload)
        assertEquals(listOf("3", null, null), listOf(place.text("phone"), place.text("alias"), place.text("memo")))
        val entry = db.outbox().forEntity(PLACE).single()
        assertEquals(1, entry.baseVersion) // 장소의 버전 5로 바뀌지 않는다
        assertEquals("비 오는 날", db.placeProfiles().find(PLACE)?.alias)

        db.outbox().save(entry.copy(nextAttemptAt = 0))
        sync()
        assertEquals("비 오는 날" to "창가", journey.row(Entities.PLACE_PROFILE, PLACE).let { it.text("alias") to it.text("memo") })
    }

    @Test
    fun `메모가 대기 중이어도 처음부터 다시 받을 때 없어진 장소를 지운다`() = runBlocking {
        seed()
        airplane = true
        engine.save(PlaceEdits.updateProfile(PLACE, json("""{"memo":"창가"}""")))
        db.outbox().save(db.outbox().forEntity(PLACE).single().copy(nextAttemptAt = Long.MAX_VALUE))
        airplane = false
        journey.rows -= Entities.PLACE to PLACE
        db.sync().saveState(db.sync().state()!!.copy(entities = "trip"))
        engine.run()
        assertNull(db.places().find(PLACE))
        assertEquals("창가", db.placeProfiles().find(PLACE)?.memo) // 내가 적은 것은 남는다
    }

    // F2, F3, F4
    @Test
    fun `처음 적는 메모도 오프라인에서 저장되고 다음 수정에는 메모의 버전을 보낸다`() = runBlocking {
        seed(profile = false)
        assertNull(db.placeProfiles().find(PLACE))
        airplane = true
        engine.save(PlaceEdits.updateProfile(PLACE, json("""{"memo":"콘센트 있음"}""")))
        assertEquals("콘센트 있음", db.placeProfiles().find(PLACE)?.memo)
        airplane = false
        repeat(3) { journey.edit(Entities.PLACE, PLACE, json("""{"phone":"$it"}""")) }
        sync()
        assertEquals(1, profile().version()) // 응답에 든 장소의 버전 4가 아니다
        assertFalse("geom" in profile())

        engine.save(PlaceEdits.updateProfile(PLACE, json("""{"tags":["카페"]}""")))
        journey.log.clear()
        sync()
        assertEquals(listOf("PATCH places/$PLACE", "GET sync/changes"), journey.log)
        val bodies = generateSequence { server.takeRequest(0, java.util.concurrent.TimeUnit.SECONDS) }.filter { it.method == "PATCH" }.map { it.body?.utf8() }.toList()
        assertEquals(listOf("""{"memo":"콘센트 있음"}""", """{"tags":["카페"],"profile_version":1}"""), bodies)
        assertEquals("콘센트 있음", profile().text("memo"))
    }

    @Test
    fun `메모의 충돌은 장소의 상세에서 최신 값을 읽어 합치고 같은 칸이면 고르게 한다`() = runBlocking {
        seed()
        engine.save(PlaceEdits.updateProfile(PLACE, json("""{"memo":"창가"}""")))
        journey.edit(Entities.PLACE_PROFILE, PLACE, json("""{"alias":"라멘집"}"""))
        sync()
        assertTrue("GET places/$PLACE" in journey.log)
        assertEquals(listOf("라멘집", "창가", "m1"), profile().let { listOf(it.text("alias"), it.text("memo"), it.text("cover_media_id")) })

        engine.save(PlaceEdits.updateProfile(PLACE, json("""{"memo":"문 앞"}""")))
        journey.edit(Entities.PLACE_PROFILE, PLACE, json("""{"memo":"2층"}"""))
        engine.run()
        val conflict = problems().single()
        assertEquals("문 앞" to "2층", parse(conflict.body).text("memo") to parse(conflict.theirs).text("memo"))
        engine.choose(conflict.opId, PLACE, keepMine = true)
        sync()
        assertEquals("문 앞", journey.row(Entities.PLACE_PROFILE, PLACE).text("memo"))
    }

    // F5
    @Test
    fun `찜에 내 이름을 더하고 보관하면 바로 보이고 버리면 되돌아온다`() = runBlocking {
        seed()
        airplane = true
        engine.save(PlaceEdits.likeWish(WISH, true))
        assertEquals(listOf("partner", "me"), wish().people("liked_by"))
        assertFalse("liked" in wish())
        engine.save(PlaceEdits.archiveWish(WISH))
        assertTrue(db.wishPlaces().find(WISH)!!.archived)
        assertTrue(ApiJson.decodeFromString<WishPlace>(wish().toString()).archivedAt != null)
        assertTrue(db.wishPlaces().observeActive().first().isEmpty())
        assertEquals(setOf("liked", "archived"), parse(db.outbox().forEntity(WISH).single().body).keys)

        discard(WISH)
        assertEquals(listOf("partner"), wish().people("liked_by"))
        assertFalse(db.wishPlaces().find(WISH)!!.archived)
        assertNull(wish().text("archived_at"))

        airplane = false
        engine.save(PlaceEdits.likeWish(WISH, true))
        sync()
        assertEquals(listOf<String?>("partner", "me"), journey.row(Entities.WISH_PLACE, WISH).people("liked_by"))
        engine.save(PlaceEdits.likeWish(WISH, false))
        sync()
        assertEquals(listOf("partner"), wish().people("liked_by"))
    }

    @Test
    fun `둘이 함께 찜을 눌러도 충돌로 보지 않고 상대가 보관한 찜도 찾는다`() = runBlocking {
        seed()
        engine.save(PlaceEdits.likeWish(WISH, true))
        journey.edit(Entities.WISH_PLACE, WISH, json("""{"liked_by":[],"reason":"야경"}"""))
        sync()
        assertEquals(listOf("me"), wish().people("liked_by"))

        engine.save(PlaceEdits.updateWish(WISH, json("""{"reason":"단풍"}""")))
        journey.edit(Entities.WISH_PLACE, WISH, json("""{"archived_at":"2027-01-06T00:00:00Z"}"""))
        sync()
        assertEquals(true to "단풍", db.wishPlaces().find(WISH)!!.archived to wish().text("reason"))

        engine.save(PlaceEdits.archiveWish(WISH, archived = false)) // 상대가 먼저 꺼냈으면 결과가 같다
        journey.edit(Entities.WISH_PLACE, WISH, json("""{"archived_at":null}"""))
        sync()
        assertFalse(db.wishPlaces().find(WISH)!!.archived)
    }

    @Test
    fun `메뉴의 평가는 내 것만 바뀌고 좋음에서 아쉬움으로 옮겨진다`() = runBlocking {
        seed()
        airplane = true
        engine.save(PlaceEdits.rateDish(DISH, true))
        assertEquals(listOf("partner", "me"), dish().people("liked_by"))
        engine.save(PlaceEdits.rateDish(DISH, false))
        assertEquals(listOf("partner") to listOf("me"), dish().people("liked_by") to dish().people("disliked_by"))
        assertEquals("""{"verdict":-1}""", db.outbox().forEntity(DISH).single().body)
        discard(DISH)
        assertEquals(listOf("partner") to emptyList<String>(), dish().people("liked_by") to dish().people("disliked_by"))

        airplane = false
        engine.save(PlaceEdits.rateDish(DISH, null))
        assertEquals("""{"verdict":null}""", db.outbox().forEntity(DISH).single().body)
        sync()
    }

    // F6
    @Test
    fun `단건 조회가 없는 방문과 메뉴의 충돌은 그 날짜의 목록에서 찾는다`() = runBlocking {
        seed()
        engine.save(PlaceEdits.confirmVisit(VISIT))
        engine.save(PlaceEdits.updateDish(DISH, json("""{"comment":"국물"}""")))
        journey.edit(Entities.VISIT, VISIT, json("""{"note":"둘이 감"}"""))
        journey.edit(Entities.VISIT_DISH, DISH, json("""{"name_ko":"된장 라멘"}"""))
        sync()
        assertEquals("confirmed" to "둘이 감", visit().let { it.text("state") to it.text("note") })
        assertEquals("국물" to "된장 라멘", dish().let { it.text("comment") to it.text("name_ko") })
        val urls = generateSequence { server.takeRequest(0, java.util.concurrent.TimeUnit.SECONDS) }.filter { it.method == "GET" && it.url.encodedPath.endsWith("/visits") }.map { it.url.query }.toList()
        assertEquals(List(2) { "from=2027-01-05&to=2027-01-05&limit=100" }, urls)
    }

    @Test
    fun `시각을 고친 방문은 서버에 있던 날짜로 찾고 상대가 날짜를 바꿨으면 장소로 찾는다`() = runBlocking {
        seed()
        engine.save(PlaceEdits.updateVisit(VISIT, json("""{"arrived_at":"2027-01-03T23:30:00Z"}""")))
        assertEquals("2027-01-04", db.visits().find(VISIT)?.visitedOn) // 현지 날짜
        journey.edit(Entities.VISIT, VISIT, json("""{"note":"메모"}"""))
        sync()
        assertEquals("메모" to "2027-01-03T23:30:00Z", journey.row(Entities.VISIT, VISIT).let { it.text("note") to it.text("arrived_at") })

        engine.save(PlaceEdits.confirmVisit(VISIT))
        journey.edit(Entities.VISIT, VISIT, json("""{"visited_on":"2026-12-01","arrived_at":"2026-12-01T12:00:00+09:00"}"""))
        sync()
        assertEquals("confirmed" to "2026-12-01", db.visits().find(VISIT)!!.let { it.state to it.visitedOn })

        engine.save(PlaceEdits.confirmVisit(VISIT))
        journey.rows -= Entities.VISIT to VISIT // 상대가 지움
        engine.run()
        assertEquals("missing", problems().single().lastError)
    }

    @Test
    fun `별점은 버전 없이 PUT으로 보내고 바로 보이며 이어지는 수정도 전송된다`() = runBlocking {
        seed()
        airplane = true
        engine.save(PlaceEdits.rateVisit(VISIT, 5, 1, "또 가자"))
        assertEquals(mapOf("partner" to 4, "me" to 5), visit().children("ratings").associate { it.text("user_sub") to it.int("stars") })
        assertEquals(1, ApiJson.decodeFromString<Visit>(visit().toString()).ratings.last().again)
        discard(VISIT)
        assertEquals(listOf("partner"), visit().children("ratings").map { it.text("user_sub") })

        engine.save(PlaceEdits.rateVisit(VISIT, 3, null))
        engine.save(PlaceEdits.confirmVisit(VISIT))
        airplane = false
        sync()
        assertEquals(mapOf("partner" to 4, "me" to 3), visit().children("ratings").associate { it.text("user_sub") to it.int("stars") })
        assertEquals("confirmed", visit().text("state"))
        // 별점이 방문의 버전을 올려 확정이 한 번 충돌하지만 합쳐서 다시 보낸다.
        assertEquals(listOf("PUT visits/$VISIT/rating", "PATCH visits/$VISIT", "GET visits", "PATCH visits/$VISIT", "GET sync/changes"), journey.log)
    }

    @Test
    fun `장소를 바꾸면 이름도 따라 바뀌고 버리면 되돌아온다`() = runBlocking {
        seed()
        storePlace(OTHER, "다른 식당")
        sync()
        airplane = true
        engine.save(PlaceEdits.confirmVisit(VISIT, OTHER))
        assertEquals("다른 식당" to OTHER, db.visits().find(VISIT)!!.let { it.placeName to it.placeId })
        discard(VISIT)
        assertEquals("시험 식당" to PLACE, db.visits().find(VISIT)!!.let { it.placeName to it.placeId })
        airplane = false
        engine.save(PlaceEdits.confirmVisit(VISIT, OTHER))
        journey.edit(Entities.VISIT, VISIT, json("""{"note":"메모"}""")) // 내 수정을 얹은 뒤에도 새 장소의 이름이어야 한다
        db.outbox().save(db.outbox().forEntity(VISIT).single().copy(nextAttemptAt = Long.MAX_VALUE))
        engine.run()
        assertEquals("다른 식당" to "메모", visit().let { it.text("place_name") to it.text("note") })
    }

    @Test
    fun `인터넷 없이 만든 장소, 방문, 메뉴, 찜을 API 모델로 읽고 순서대로 보낸다`() = runBlocking {
        seed()
        airplane = true
        val place = PlaceEdits.createPlace(json("""{"name":"새 카페","category":"cafe","geom":{"lat":11,"lng":21},"country_code":"JP"}"""))
        engine.save(place)
        engine.save(PlaceEdits.updateProfile(place.id, json("""{"alias":"비밀 카페"}""")))
        val visit = PlaceEdits.createVisit(json("""{"source":"manual","state":"confirmed","place_id":"${place.id}","arrived_at":"2027-01-07T08:00:00+09:00","timezone":"Asia/Tokyo"}"""))
        engine.save(visit)
        val dish = PlaceEdits.addDish(visit.id, json("""{"name":"라테","price":{"minor":600,"currency":"JPY"}}"""))
        engine.save(dish)
        engine.save(PlaceEdits.rateDish(dish.id, true))
        val wish = PlaceEdits.createWish(place.id, "me", json("""{"reason":"조용함"}"""))
        engine.save(wish)
        engine.save(PlaceEdits.updateWish(wish.id, json("""{"notify_nearby":false}""")))
        val zone = PlaceEdits.createZone("회사", 3.0, 4.0)
        engine.save(zone)

        assertEquals("새 카페", ApiJson.decodeFromString<SavedPlace>(db.places().find(place.id)!!.payload).name.original)
        assertEquals("2027-01-07" to "새 카페", ApiJson.decodeFromString<Visit>(visit(visit.id).toString()).let { it.visitedOn to it.placeName })
        assertEquals(listOf("me"), ApiJson.decodeFromString<VisitDish>(dish(dish.id).toString()).likedBy)
        assertEquals("me", ApiJson.decodeFromString<WishPlace>(wish(wish.id).toString()).addedBy)
        assertEquals(200, ApiJson.decodeFromString<PrivateZone>(db.privateZones().find(zone.id)!!.payload).radiusM)
        assertEquals("비밀 카페" to 1, db.places().observe(place.id).first()!!.let { it.alias to it.visitCount })

        airplane = false
        sync()
        // 만들기의 본문에 없는 칸은 만든 뒤에 따로 보낸다.
        assertEquals(
            listOf(
                "POST places", "PATCH places/${place.id}", "POST visits", "POST visits/${visit.id}/dishes", "PATCH dishes/${dish.id}", "POST wishes", "PATCH wishes/${wish.id}",
                "POST private-zones", "GET sync/changes",
            ),
            journey.log,
        )
        assertEquals("비밀 카페", journey.row(Entities.PLACE_PROFILE, place.id).text("alias"))
        assertEquals(listOf<String?>("me"), journey.row(Entities.VISIT_DISH, dish.id).people("liked_by"))
        assertFalse(db.wishPlaces().find(wish.id)!!.notifyNearby)
    }

    @Test
    fun `보내기 전에 지우거나 버리면 뒤따르던 평가와 메모도 대기열에 남지 않는다`() = runBlocking {
        seed()
        airplane = true
        suspend fun record(placeId: String): String {
            val visit = PlaceEdits.createVisit(json("""{"source":"manual","place_id":"$placeId","arrived_at":"2027-01-07T08:00:00+09:00","timezone":"Asia/Tokyo"}"""))
            engine.save(visit)
            val dish = PlaceEdits.addDish(visit.id, json("""{"name":"라테"}"""))
            engine.save(dish)
            engine.save(PlaceEdits.rateDish(dish.id, true))
            engine.save(PlaceEdits.rateVisit(visit.id, 4, 1))
            return visit.id
        }
        engine.save(PlaceEdits.deleteVisit(record(PLACE)))
        assertEquals(0, db.outbox().observeWaiting().first())

        val place = PlaceEdits.createPlace(json("""{"name":"새 카페","category":"cafe","geom":{"lat":11,"lng":21},"country_code":"JP"}"""))
        engine.save(place)
        engine.save(PlaceEdits.updateProfile(place.id, json("""{"memo":"창가"}""")))
        val visit = record(place.id)
        engine.discard(db.outbox().forEntity(place.id).first().opId, place.id)
        assertEquals(0, db.outbox().observeWaiting().first())
        assertNull(db.places().find(place.id))
        assertNull(db.placeProfiles().find(place.id))
        assertNull(db.visits().find(visit))
        assertEquals(listOf(DISH), db.visitDishes().ofVisit(VISIT).map { it.id })
    }

    @Test
    fun `서버가 다른 번호를 쓰면 메모, 방문, 찜, 메뉴가 그 번호로 옮겨진다`() = runBlocking {
        seed()
        storePlace(OTHER, "카탈로그 식당")
        airplane = true
        val place = PlaceEdits.createPlace(json("""{"name":"카탈로그 식당","category":"restaurant","geom":{"lat":10,"lng":20},"country_code":"JP","catalog_id":"$OTHER"}"""))
        engine.save(place)
        engine.save(PlaceEdits.updateProfile(place.id, json("""{"memo":"예약 필수"}""")))
        val visit = PlaceEdits.createVisit(json("""{"source":"manual","place_id":"${place.id}","arrived_at":"2027-01-05T12:30:00+09:00","timezone":"Asia/Tokyo"}"""))
        engine.save(visit)
        val dish = PlaceEdits.addDish(visit.id, json("""{"name":"교자"}"""))
        engine.save(dish)
        journey.mergedVisit = VISIT // 60분 안의 같은 방문과 합쳐진다
        airplane = false
        sync()

        assertNull(db.places().find(place.id))
        assertNull(db.placeProfiles().find(place.id))
        assertEquals("예약 필수", db.placeProfiles().find(OTHER)?.memo)
        assertNull(db.visits().find(visit.id))
        assertEquals(OTHER, db.visits().find(VISIT)?.placeId)
        assertEquals(setOf(DISH, dish.id), db.visitDishes().ofVisit(VISIT).map { it.id }.toSet())
    }

    @Test
    fun `추천에서 받은 장소는 더 오래된 값으로 덮어쓰지 않는다`() = runBlocking {
        places.remember(JsonObject(storePlace(OTHER, "추천 식당") + ("distance_m" to JsonPrimitive(120))))
        assertEquals("추천 식당", db.places().find(OTHER)?.name)
        assertFalse("distance_m" in db.places().find(OTHER)!!.payload)
        places.remember(json("""{"id":"$OTHER","name":{"original":"옛 이름"},"version":0}"""))
        assertEquals("추천 식당", db.places().find(OTHER)?.name)
    }

    @Test
    fun `일정 카드에 좌표의 출처를 저장하고 coord_source가 오면 그 값을 쓴다`() = runBlocking {
        journey.store(Entities.PLAN_CARD, "a", json("""{"trip_id":"t","category":"dining","title":"가","external_provider":"google_places"}"""))
        journey.store(Entities.PLAN_CARD, "b", json("""{"trip_id":"t","category":"dining","title":"나","external_provider":"google_places","coord_source":"overture"}"""))
        journey.store(Entities.PLAN_CARD, "c", json("""{"trip_id":"t","category":"dining","title":"다","external_provider":null}"""))
        sync()
        assertEquals(mapOf("a" to "google_places", "b" to "overture", "c" to null), db.planCards().observe("t").first().associate { it.id to it.externalProvider })
    }

    @Test
    fun `새 여행을 보내면 기다리던 지난 방문도 서버의 여행 번호로 바뀐다`() = runBlocking {
        val trip = Edits.createTrip(json("""{"title":"오사카","start_date":"2027-02-01","end_date":"2027-02-03"}"""))
        engine.save(trip)
        db.visitBatches().add(listOf(VisitBatchRow("b", """{"visits":[{"trip_id":"${trip.id}"}]}""", 1, createdAt = 1)))
        assertNull(db.visitBatches().next(10))
        engine.run()
        assertEquals("""{"visits":[{"trip_id":"${journey.all(Entities.TRIP).single().text("id")}"}]}""", db.visitBatches().next(10)?.body)
    }

    @Test
    fun `장소를 모르는 1_17_0은 새 종류를 건너뛰고 올린 뒤에는 처음부터 받는다`() = runBlocking {
        storePlace()
        journey.store(Entities.TRIP, "trip", json("""{"title":"교토","start_date":"2027-01-10","end_date":"2027-01-12"}"""))
        val old = engine(setOf(TripStore(db.trips()), TripDayStore(db.tripDays()), UserSettingsStore(db.userSettings())))
        assertEquals(SyncOutcome.Done, old.run())
        assertEquals("교토", db.trips().find("trip")?.title)
        assertNull(db.places().find(PLACE))
        sync()
        assertEquals("시험 식당", db.places().find(PLACE)?.name)
    }

    private companion object {
        val PLACE = Uuid7.next()
        val OTHER = Uuid7.next()
        val VISIT = Uuid7.next()
        val DISH = Uuid7.next()
        val WISH = Uuid7.next()
        val ZONE = Uuid7.next()
    }
}
