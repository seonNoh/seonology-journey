package com.seonology.journey.core.sync

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.Account
import com.seonology.journey.api.model.CategoryRule
import com.seonology.journey.api.model.LedgerCategory
import com.seonology.journey.api.model.SyncEntity
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.database.Transactor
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
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.net.UnknownHostException

/** 실제 Room과 실제 HTTP 요청으로 가계부의 저장, 충돌, 삭제를 확인한다. 엔진은 앱과 같은 `SyncModule`로 만든다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LedgerSyncTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val journey = FakeJourneyServer()
    private val server = MockWebServer()
    private var airplane = false
    private lateinit var stores: Set<EntityStore>
    private lateinit var engine: SyncEngine

    private val tokens = object : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    @Before
    fun start() {
        server.dispatcher = journey
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val client: OkHttpClient = NetworkModule.client(tokens, base).newBuilder()
            .addInterceptor { if (airplane) throw UnknownHostException("airplane mode") else it.proceed(it.request()) }.build()
        stores = setOf(
            TransactionStore(db.transactions(), db.accounts(), JpyConverter(db.fxRates())), TripStore(db.trips()), TripDayStore(db.tripDays()),
            PlanCardStore(db.planCards()), ChecklistStore(db.checklists()), ChecklistTemplateStore(db.checklistTemplates()), MediaStore(db.media()),
            UserSettingsStore(db.userSettings()), NotificationStore(db.notifications()), HouseholdSettingsStore(db.householdSettings()),
            LedgerAccountStore(db.accounts()), CategoryStore(db.categories()), MerchantStore(db.merchants()), CategoryRuleStore(db.categoryRules()),
            BudgetStore(db.budgets()), ReceiptScanStore(db.receiptScans()), ReceiptStore(db.receipts()),
            PlaceStore(db.places()), PlaceProfileStore(db.placeProfiles()), VisitStore(db.visits(), db.places(), db.userSettings()),
            VisitDishStore(db.visitDishes(), db.userSettings()), WishPlaceStore(db.wishPlaces(), db.userSettings()), PrivateZoneStore(db.privateZones()),
            AlbumStore(db.albums()), TrackStore(db.tracks()),
        )
        engine = SyncModule.engine(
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
    private suspend fun totals() = db.transactions().observeCategoryTotals("2027-01-01", "2027-01-31").first().associate { it.categoryId to it.spentMinorJpy }
    private suspend fun saved(id: String = "tx") = parse(db.transactions().find(id)!!.payload)
    private fun category(id: String) = journey.row(Entities.TRANSACTION, id).children("splits").map { it.text("category_id") }

    /** 서버가 보내는 형식의 거래. 맨 위에 `account_id`와 `category_id`가 없다. */
    private fun transaction(minor: Long, category: String = "food") = json(
        """{"type":"expense","status":"posted","review_state":"confirmed","occurred_at":"2027-01-10T12:00:00+09:00","occurred_tz":"Asia/Tokyo","booked_on":"2027-01-10",
            "total":{"minor":$minor,"currency":"JPY"},"base_minor_jpy":$minor,"merchant_name":"시험 상점","note":null,"trip_id":null,"scope":"shared","visibility":"shared","one_off":false,"tags":[],
            "entries":[{"id":"e","account_id":"card","amount_minor":-$minor,"base_minor_jpy":-$minor,"amount_state":"final"}],
            "splits":[{"id":"s","category_id":"$category","amount_minor":$minor,"currency":"JPY","base_minor_jpy":$minor,"memo":"점심"}],
            "shares":[{"user_sub":"a","share_bps":5000,"owed_minor_jpy":${minor / 2}},{"user_sub":"b","share_bps":5000,"owed_minor_jpy":${minor - minor / 2}}],
            "receipt_ids":[],"media_ids":[],"capture_ids":[],"created_by":"a","created_at":"2027-01-10T03:00:00Z","updated_at":"2027-01-10T03:00:00Z"}""",
    )

    private suspend fun seed(minor: Long = 1_000) {
        journey.store(Entities.TRANSACTION, "tx", transaction(minor))
        assertEquals(SyncOutcome.Done, engine.run())
        journey.log.clear()
    }

    @Test
    fun `받은 거래의 가게 이름, 상태, 계정별과 분류별 금액을 저장한다`() = runBlocking {
        seed(3_482)
        val row = db.transactions().find("tx")!!
        assertEquals(listOf("시험 상점", "posted", "food", "JPY", 3_482L, "confirmed"), listOf(row.merchant, row.status, row.categoryId, row.currency, row.totalMinor, row.reviewState))
        assertEquals(listOf(-3_482L), db.transactions().entries("tx").map { it.baseMinorJpy })
        assertEquals(mapOf("food" to 3_482L), totals())
        // 고친 곳이 없는 값은 서버가 준 그대로이다.
        assertEquals(journey.row(Entities.TRANSACTION, "tx"), JsonObject(saved() - "account_id" - "category_id" - TransactionAmounts.COMPUTED))
        journey.store(Entities.TRANSACTION, "bare", json("""{"type":"expense","base_minor_jpy":5}"""))
        engine.run()
        assertEquals("posted", db.transactions().find("bare")?.status)
    }

    @Test
    fun `두 사람이 분류만 다르게 고치면 충돌로 남기고 고른 분류를 보낸다`() = runBlocking {
        seed()
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"category_id":"living"}""")))
        journey.edit(Entities.TRANSACTION, "tx", JsonObject(transaction(1_000, "alcohol").filterKeys { it == "splits" }))
        assertEquals(SyncOutcome.Done, engine.run())

        val conflict = problems().single()
        assertEquals(OutboxEntry.CONFLICT, conflict.state)
        assertEquals("living" to "alcohol", parse(conflict.body).text("category_id") to parse(conflict.theirs).text("category_id"))
        assertEquals(mapOf("living" to 1_000L), totals()) // 고르기 전에는 내 화면에 내 값
        assertEquals(listOf<String?>("alcohol"), category("tx")) // 상대의 수정을 덮어쓰지 않는다

        engine.choose(conflict.opId, "tx", keepMine = true)
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf<String?>("living"), category("tx"))
        assertTrue(problems().isEmpty())
    }

    @Test
    fun `상대의 분류를 고르면 합계도 상대의 분류로 돌아간다`() = runBlocking {
        seed()
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"account_id":"cash","category_id":"living"}""")))
        journey.edit(Entities.TRANSACTION, "tx", JsonObject(transaction(1_000, "alcohol").filterKeys { it == "splits" }))
        engine.run()
        engine.choose(problems().single().opId, "tx", keepMine = false)
        engine.run()
        assertEquals(mapOf("alcohol" to 1_000L), totals())
        assertEquals(listOf("card"), db.transactions().entries("tx").map { it.accountId })
        assertTrue(problems().isEmpty())
    }

    @Test
    fun `상대가 메모를 고쳤으면 내가 고친 분류와 합친다`() = runBlocking {
        seed()
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"category_id":"living"}""")))
        journey.edit(Entities.TRANSACTION, "tx", json("""{"note":"둘이 먹음"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertTrue(problems().isEmpty())
        assertEquals("둘이 먹음" to "living", saved().let { it.text("note") to it.text("category_id") })
        assertEquals(listOf<String?>("living"), category("tx"))
        assertEquals(listOf("PATCH ledger/transactions/tx", "GET ledger/transactions/tx", "PATCH ledger/transactions/tx", "GET sync/changes"), journey.log)
    }

    @Test
    fun `오프라인에서 금액, 분류, 계정을 고치면 합계가 바로 바뀌고 버리면 되돌아온다`() = runBlocking {
        seed()
        val before = saved()
        airplane = true
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"total":{"minor":1501,"currency":"JPY"}}""")))
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"category_id":"living","account_id":"cash"}""")))
        assertEquals(mapOf("living" to 1_501L), totals())
        assertEquals(1_501L, db.transactions().observeSpent("2027-01-01", "2027-01-31").first())
        assertEquals(listOf("cash" to -1_501L), db.transactions().entries("tx").map { it.accountId to it.baseMinorJpy })
        assertEquals(1_501L, saved().children("shares").sumOf { it.long("owed_minor_jpy")!! })
        assertEquals("점심", db.transactions().splits("tx").single().memo)
        assertEquals(1_501L, ApiJson.decodeFromString<Transaction>(saved().toString()).baseMinorJpy)

        val entry = db.outbox().forEntity("tx").single()
        assertEquals(setOf("total", "category_id", "account_id"), parse(entry.body).keys) // 화면에서만 계산한 칸은 보내지 않는다
        db.outbox().save(entry.copy(state = OutboxEntry.REJECTED))
        engine.discard(entry.opId, "tx")
        assertEquals(before, saved())
        assertEquals(mapOf("food" to 1_000L), totals())
    }

    @Test
    fun `분류를 나눴다가 하나로 바꾸면 마지막에 고른 형식만 보낸다`() = runBlocking {
        seed()
        airplane = true
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"category_id":"living"}""")))
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"splits":[{"category_id":"food","amount_minor":700},{"category_id":"home","amount_minor":300}]}""")))
        assertEquals(mapOf("food" to 700L, "home" to 300L), totals())
        assertEquals(setOf("splits"), parse(db.outbox().forEntity("tx").single().body).keys)
        assertNull(saved().text("category_id"))

        airplane = false
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf<String?>("food", "home"), category("tx"))
        assertEquals(mapOf("food" to 700L, "home" to 300L), totals())

        engine.save(LedgerEdits.updateTransaction("tx", json("""{"splits":[{"category_id":"food","amount_minor":600},{"category_id":"home","amount_minor":400}]}""")))
        engine.save(LedgerEdits.updateTransaction("tx", json("""{"category_id":"home"}""")))
        assertEquals(setOf("category_id"), parse(db.outbox().forEntity("tx").single().body).keys)
        assertEquals(mapOf("home" to 1_000L), totals())
        assertTrue(runCatching { LedgerEdits.updateTransaction("tx", json("""{"category_id":"a","splits":[]}""")) }.isFailure)
    }

    @Test
    fun `지워졌거나 상대가 개인으로 바꾼 거래는 계정별과 분류별 금액까지 사라진다`() = runBlocking {
        seed()
        journey.store(Entities.TRANSACTION, "other", transaction(200))
        engine.run()
        assertEquals(1_200L, totals().values.sum())
        journey.edit(Entities.TRANSACTION, "tx", json("{}"))
        journey.rows -= Entities.TRANSACTION to "tx" // 서버는 두 경우 모두 delete를 보낸다
        engine.run()
        assertNull(db.transactions().find("tx"))
        assertTrue(db.transactions().entries("tx").isEmpty() && db.transactions().splits("tx").isEmpty())
        assertEquals(mapOf("food" to 200L), totals())

        engine.save(LedgerEdits.deleteTransaction("other"))
        assertTrue(totals().isEmpty() && db.transactions().entries("other").isEmpty() && db.transactions().splits("other").isEmpty())
        engine.run()
        assertTrue(Entities.TRANSACTION to "other" !in journey.rows)
    }

    @Test
    fun `인터넷 없이 만든 지출은 바로 합계에 들어가고 같은 번호로 전송된다`() = runBlocking {
        airplane = true
        val change = LedgerEdits.createTransaction(
            json("""{"type":"expense","occurred_at":"2027-01-31T23:30:00+09:00","occurred_tz":"Asia/Tokyo","total":{"minor":980,"currency":"JPY"},"account_id":"cash","category_id":"food","merchant_name":"새 상점"}"""),
        )
        engine.save(change)
        assertEquals(mapOf("food" to 980L), totals())
        val shown = ApiJson.decodeFromString<Transaction>(saved(change.id).toString())
        assertEquals(listOf("2027-01-31", 980L, -980L), listOf(shown.bookedOn, shown.baseMinorJpy, shown.propertyEntries.single().baseMinorJpy))
        assertEquals("새 상점", db.transactions().find(change.id)?.merchant)
        engine.save(LedgerEdits.updateTransaction(change.id, json("""{"total":{"minor":1080,"currency":"JPY"}}""")))
        assertEquals(mapOf("food" to 1_080L), totals())

        airplane = false
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("POST ledger/transactions", "GET sync/changes"), journey.log)
        assertEquals(1_080L, journey.row(Entities.TRANSACTION, change.id).child("total")?.long("minor"))
        assertEquals(mapOf("food" to 1_080L), totals())
        assertTrue(engine.idAliases.first().isEmpty())
    }

    @Test
    fun `단건 조회가 없는 계정, 분류, 가게, 규칙의 충돌은 목록에서 최신 값을 찾는다`() = runBlocking {
        journey.store(Entities.ACCOUNT, "account", json("""{"name":"카드","kind":"credit_card","currency":"JPY","visibility":"shared","sort_order":1}"""))
        journey.store(Entities.CATEGORY, "category", json("""{"code":"food","name_ko":"식비","name_ja":"食費","flow":"expense","cost_type":"variable","icon":"x","sort_order":1,"archived_at":null}"""))
        journey.store(Entities.MERCHANT, "merchant", json("""{"name":"세이코","aliases":[]}"""))
        journey.store(Entities.CATEGORY_RULE, "rule", json("""{"field":"merchant","operator":"equals","value":"가","category_id":"c","priority":100,"source":"user","hits":0,"enabled":true}"""))
        engine.run()
        engine.save(LedgerEdits.updateAccount("account", json("""{"name":"새 카드"}""")))
        engine.save(LedgerEdits.updateCategory("category", json("""{"name_ko":"먹는 것"}""")))
        engine.save(LedgerEdits.updateMerchant("merchant", json("""{"name_ko":"세이코마트"}""")))
        engine.save(LedgerEdits.updateRule("rule", json("""{"enabled":false}""")))
        journey.edit(Entities.ACCOUNT, "account", json("""{"sort_order":2}"""))
        journey.edit(Entities.CATEGORY, "category", json("""{"icon":"y"}"""))
        journey.edit(Entities.MERCHANT, "merchant", json("""{"name":"세이코 본점"}"""))
        journey.edit(Entities.CATEGORY_RULE, "rule", json("""{"value":"나"}"""))
        journey.log.clear()
        assertEquals(SyncOutcome.Done, engine.run())

        assertTrue(problems().isEmpty())
        assertEquals(
            listOf("ledger/accounts", "ledger/categories", "ledger/merchants", "ledger/rules"),
            journey.log.filter { it.startsWith("GET ledger/") }.map { it.removePrefix("GET ") },
        )
        assertEquals("새 카드" to "2", journey.row(Entities.ACCOUNT, "account").let { it.text("name") to it.text("sort_order") })
        assertEquals("먹는 것" to "y", db.categories().find("category")?.let { it.nameKo to it.icon })
        assertEquals("세이코본점\n세이코마트", db.merchants().find("merchant")?.searchText)
        assertEquals(false to "나", db.categoryRules().find("rule")?.let { it.enabled to it.value })
        // 닫은 계정도 찾도록 요청한다.
        val urls = generateSequence { server.takeRequest(0, java.util.concurrent.TimeUnit.SECONDS) }.map { it.url }.filter { it.encodedPath.endsWith("/ledger/accounts") }
        assertEquals(listOf("true"), urls.map { it.queryParameter("include_closed") }.toList())
    }

    @Test
    fun `가구 설정은 변경 목록의 번호로 저장하고 고친다`() = runBlocking {
        journey.store(Entities.HOUSEHOLD_SETTINGS, "1", json("""{"base_currency":"JPY","month_start_day":25,"share_mode":"equal","share_bps":{},"income_gross":false}"""))
        engine.run()
        val row = db.householdSettings().observe().first()!!
        assertEquals("1" to 25, row.id to row.monthStartDay)
        engine.save(LedgerEdits.updateHousehold(row.id, json("""{"month_start_day":1}""")))
        journey.edit(Entities.HOUSEHOLD_SETTINGS, "1", json("""{"share_mode":"custom"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertTrue(problems().isEmpty())
        assertEquals(1 to "custom", db.householdSettings().observe().first()?.let { it.monthStartDay to it.shareMode })
    }

    @Test
    fun `영수증과 예산을 저장하고 확정은 바로 화면에 반영한다`() = runBlocking {
        journey.store(Entities.RECEIPT_SCAN, "scan", json("""{"source":"camera","state":"failed","visibility":"private","failure_code":"unreadable","created_at":"2027-01-10T00:00:00Z"}"""))
        journey.store(Entities.RECEIPT, "receipt", json("""{"scan_id":"scan","seq":1,"kind":"sale","review_state":"needs_review","merchant_name":"시험","total_minor":3482,"currency":"JPY","visibility":"shared","created_at":"2027-01-10T00:00:00Z"}"""))
        journey.store(Entities.BUDGET, "budget", json("""{"kind":"monthly","month":"2027-01-01","category_id":null,"amount":{"minor":300000,"currency":"JPY"},"rollover":"surplus","carried_minor":-10}"""))
        engine.run()
        assertEquals(true to "unreadable", db.receiptScans().observeOpen().first().single().let { it.private to it.failureCode })
        assertEquals(300_000L to -10L, db.budgets().observeMonth("2027-01-01").first().single().let { it.amountMinor to it.carriedMinor })
        assertEquals(listOf("receipt" to 3_482L), db.receipts().observeNeedsReview().first().map { it.id to it.totalMinor })

        engine.save(LedgerEdits.confirmReceipt("receipt", json("""{"category_id":"food"}""")))
        assertTrue(db.receipts().observeNeedsReview().first().isEmpty())
        engine.run()
        assertTrue(problems().isEmpty())
        assertEquals("confirmed", db.receipts().find("receipt")?.reviewState)
        assertEquals(1, journey.log.count { it == "POST receipts/receipt/confirm" })
    }

    @Test
    fun `새 여행을 보내면 기다리던 영수증도 서버의 여행 번호로 바뀐다`() = runBlocking {
        val trip = Edits.createTrip(json("""{"title":"오사카","start_date":"2027-02-01","end_date":"2027-02-03"}"""))
        engine.save(trip)
        db.receiptUploads().save(ReceiptUploadRow("r", """{"id":"r","trip_id":"${trip.id}"}""", "k1", "k2", tripId = trip.id, createdAt = 1))
        assertNull(db.receiptUploads().next(10))
        engine.run()
        val id = journey.all(Entities.TRIP).single().text("id")!!
        assertEquals(id to """{"id":"r","trip_id":"$id"}""", db.receiptUploads().next(10)?.let { it.tripId to it.request })
    }

    @Test
    fun `보내기 전의 계정, 분류, 규칙도 API 모델로 읽는다`() = runBlocking {
        airplane = true
        val account = LedgerEdits.createAccount(json("""{"name":"지갑","kind":"cash","currency":"KRW","opening_minor":50000}"""))
        val category = LedgerEdits.createCategory(json("""{"code":"pet","name_ko":"반려동물","name_ja":"ペット","flow":"expense","icon":"paw"}"""))
        val rule = LedgerEdits.createRule(json("""{"field":"merchant","operator":"contains","value":"동물","category_id":"${category.id}"}"""))
        listOf(account, category, rule).forEach { engine.save(it) }
        assertEquals(50_000L, ApiJson.decodeFromString<Account>(db.accounts().find(account.id)!!.payload).balanceMinor)
        assertEquals("pet", ApiJson.decodeFromString<LedgerCategory>(db.categories().find(category.id)!!.payload).code)
        assertTrue(ApiJson.decodeFromString<CategoryRule>(db.categoryRules().find(rule.id)!!.payload).enabled)
        assertEquals(account.id, parse(db.outbox().forEntity(account.id).single().body).text("id"))
        // 새 분류를 쓰는 규칙은 분류를 보낸 뒤에 보낸다.
        assertEquals(category.id, db.outbox().forEntity(rule.id).single().parentId)
    }

    @Test
    fun `저장소 25종의 이름이 openapi와 같고 순서가 서버와 같으며 모두 Hilt에 등록되어 있다`() {
        val names = stores.map { it.entity }
        assertEquals(25, names.toSet().size)
        assertEquals(emptyList<String>(), names - SyncEntity.entries.map { it.value }.toSet())
        val constants = Entities::class.java.declaredFields.filter { it.type == String::class.java }.map { it.get(null) as String }
        assertEquals(constants.toSet(), names.toSet())
        // `syncer.go`의 `entities`. 서버는 처음 받기를 이 순서로 보내고 새 종류는 끝에만 추가한다.
        assertEquals(
            listOf(
                "trip", "trip_day", "plan_card", "checklist", "checklist_template", "media", "user_settings", "notification",
                "household_settings", "account", "category", "merchant", "category_rule", "budget", "transaction", "receipt_scan", "receipt",
                "place", "place_profile", "visit", "visit_dish", "wish_place", "private_zone", "album", "track",
            ),
            constants,
        )
        val bound = SyncModule::class.java.declaredMethods.filter { it.returnType == EntityStore::class.java }.map { it.parameterTypes.single() }
        assertEquals(stores.map { it.javaClass }.toSet(), bound.toSet())
    }

    @Test
    fun `나눈 거래의 합계는 분류마다 따로 더한다`() = runBlocking {
        journey.store(
            Entities.TRANSACTION, "tx",
            JsonObject(
                transaction(1_000) + json("""{"splits":[{"id":"1","category_id":"food","amount_minor":600,"currency":"JPY","base_minor_jpy":600},{"id":"2","category_id":"home","amount_minor":400,"currency":"JPY","base_minor_jpy":400}]}"""),
            ),
        )
        engine.run()
        assertEquals(listOf(CategoryTotal("food", 600, 1), CategoryTotal("home", 400, 1)), db.transactions().observeCategoryTotals("2027-01-01", "2027-01-31").first())
        assertNull(saved().text("category_id"))
    }
}
